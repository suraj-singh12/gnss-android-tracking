package org.gnss.tracking

import android.Manifest
import android.location.LocationManager
import android.os.Looper
import android.os.SystemClock
import android.os.VibrationAttributes
import android.os.VibratorManager
import android.provider.Settings
import android.view.HapticFeedbackConstants
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.View
import android.widget.Button
import android.widget.EditText
import android.widget.Switch
import androidx.test.core.app.ApplicationProvider
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.android.controller.ActivityController
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowAlertDialog
import org.robolectric.shadows.ShadowToast
import org.robolectric.shadows.ShadowVibrator

/**
 * #91: both SOS triggers share one success haptic and return to Tracking home, only after a
 * new SOS is durably saved on the phone. Robolectric evidence only; it records which haptic
 * path ran and cannot prove a physical vibration.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
class SosTriggerParityTest {
    private lateinit var app: TrackingApp
    private lateinit var controller: ActivityController<MainActivity>
    private val activity
        get() = controller.get()

    private val feedback = mutableListOf<View>()

    @Before
    fun setup() {
        ShadowVibrator.reset()
        app = ApplicationProvider.getApplicationContext()
        shadowOf(app).grantPermissions(Manifest.permission.ACCESS_FINE_LOCATION)
        shadowOf(app.getSystemService(LocationManager::class.java))
            .setProviderEnabled(LocationManager.GPS_PROVIDER, true)
        SosSuccessFeedback.performedForTests = { feedback += it }
        controller = Robolectric.buildActivity(MainActivity::class.java).setup()
    }

    @After
    fun tearDown(): Unit = runBlocking {
        SosSuccessFeedback.performedForTests = null
        runCatching { controller.pause().stop().destroy() }
        app.finishForTests()
        Unit
    }

    private fun views() = nativeViews(activity.window.decorView)

    private fun idle(ms: Long = 0) =
        shadowOf(Looper.getMainLooper()).idleFor(java.time.Duration.ofMillis(ms))

    private suspend fun await(what: String, condition: suspend () -> Boolean) {
        withTimeout(10000) {
            while (!condition()) {
                idle(10)
                delay(10)
            }
        }
        assertTrue(what, condition())
    }

    /** Lets any (incorrect) late success callback arrive before asserting its absence. */
    private suspend fun settle() =
        repeat(30) {
            idle(10)
            delay(10)
        }

    private fun route(): String =
        MainActivity::class.java.getDeclaredField("route").apply { isAccessible = true }
            .get(activity) as String

    private fun tab(name: String) = views().filterIsInstance<Button>().single { it.text == name }

    private fun sosButton(): Button =
        views().filterIsInstance<Button>().single {
            it.text.startsWith("Hold") || it.text.startsWith("SOS activat")
        }

    private fun enableShortcut(on: Boolean = true) {
        openNativeScreen(activity, "Emergency controls")
        views().filterIsInstance<Switch>().single { it.text == "Volume-up SOS shortcut" }.isChecked = on
    }

    private var keyTime = 0L

    private fun tripleVolumeUp() {
        keyTime += 5000
        repeat(3) { press ->
            val at = keyTime + press * 100L
            activity.dispatchKeyEvent(KeyEvent(at, at, KeyEvent.ACTION_DOWN, KeyEvent.KEYCODE_VOLUME_UP, 0))
            activity.dispatchKeyEvent(KeyEvent(at, at + 1, KeyEvent.ACTION_UP, KeyEvent.KEYCODE_VOLUME_UP, 0))
        }
    }

    private fun touch(button: Button, action: Int) {
        button.layout(0, 0, 240, 64)
        val e = MotionEvent.obtain(0, SystemClock.uptimeMillis(), action, 120f, 32f, 0)
        button.dispatchTouchEvent(e)
        e.recycle()
    }

    private suspend fun sosCount() = app.repository.dao.sosHistory().size

    private fun vibrator() =
        shadowOf(app.getSystemService(VibratorManager::class.java).defaultVibrator)

    /** The dedicated SOS vibration really ran on the system Vibrator, as an alarm-usage waveform. */
    private fun assertSosVibration() {
        val v = vibrator()
        assertTrue("system Vibrator started", v.isVibrating)
        assertArrayEquals(SosSuccessFeedback.PATTERN_MS, v.pattern)
        assertEquals(-1, v.repeat)
        assertEquals(
            VibrationAttributes.USAGE_ALARM,
            (v.vibrationAttributesFromLastVibration as VibrationAttributes).usage,
        )
    }

    private suspend fun assertTrackingHomeWithSos() {
        assertEquals("Tracking", route())
        assertTrue(tab("Tracking").isSelected)
        assertFalse(tab("Settings").isSelected)
        val status =
            MainActivity::class.java.getDeclaredField("sosStatus").apply { isAccessible = true }
                .get(activity) as android.widget.TextView
        assertTrue("SOS state visible on Tracking", status.isShown)
        // Room's observer renders the saved SOS just after the save callback.
        await("saved SOS shown") { status.text.startsWith("SOS pending") }
    }

    @Test
    fun volumeShortcutFromSettingsGivesOneSharedSuccessAndReturnsHomeButCoalescedRepeatDoesNot() =
        runBlocking {
            enableShortcut()
            tab("Settings").performClick()
            assertEquals("Settings", route())
            tripleVolumeUp()
            await("one success feedback") { feedback.size == 1 }
            assertSame(activity.window.decorView, feedback.single())
            assertSosVibration()
            assertEquals(1, sosCount())
            assertTrackingHomeWithSos()

            // A repeat inside the 3 s window is coalesced: no second SOS, success or navigation.
            tab("Settings").performClick()
            ShadowVibrator.reset()
            tripleVolumeUp()
            await("coalesced") { app.sosNotice.value?.startsWith("Repeated trigger ignored") == true }
            settle()
            assertEquals(1, feedback.size)
            assertFalse("coalesced repeat does not vibrate again", vibrator().isVibrating)
            assertEquals(1, sosCount())
            assertEquals("Settings", route())
        }

    @Test
    fun completedHoldFromSettingsUsesSameSuccessAfterSaveAndKeepsStartTickSeparate() =
        runBlocking {
            tab("Settings").performClick()
            ShadowToast.reset()
            val button = sosButton()
            touch(button, MotionEvent.ACTION_DOWN)
            // Hold-progress tick on the button, not the success feel.
            assertEquals(
                HapticFeedbackConstants.VIRTUAL_KEY,
                shadowOf(button).lastHapticFeedbackPerformed(),
            )
            assertTrue(feedback.isEmpty())
            idle(SosHoldGesture.HOLD_MS)
            await("one success feedback") { feedback.size == 1 }
            assertSame(activity.window.decorView, feedback.single())
            assertSosVibration()
            assertEquals(1, sosCount())
            assertTrackingHomeWithSos()
            // Lifting the finger after the return home is not an ordinary tap.
            touch(button, MotionEvent.ACTION_UP)
            idle()
            assertNull(ShadowToast.getTextOfLatestToast())
            assertEquals(1, feedback.size)
        }

    @Test
    fun alreadyHomeHoldStaysWithoutRenavigatingAndEarlyReleaseGivesNothing() = runBlocking {
        assertEquals("Tracking", route())
        val button = sosButton()
        touch(button, MotionEvent.ACTION_DOWN)
        idle(600)
        touch(button, MotionEvent.ACTION_UP)
        settle()
        assertTrue("cancelled hold", feedback.isEmpty())
        assertFalse("cancelled hold does not vibrate", vibrator().isVibrating)
        assertEquals(0, sosCount())

        touch(button, MotionEvent.ACTION_DOWN)
        idle(SosHoldGesture.HOLD_MS)
        await("one success feedback") { feedback.size == 1 }
        // Not re-navigated: navigation would reset the still-held button.
        assertEquals("SOS activated · saving locally", button.text.toString())
        assertTrackingHomeWithSos()
        touch(button, MotionEvent.ACTION_UP)
        assertEquals(1, feedback.size)
        assertEquals(1, sosCount())
    }

    @Test
    fun volumeFromNestedPageWithKeyboardDraftReturnsHomeAndKeepsDraft() = runBlocking {
        enableShortcut()
        openNativeScreen(activity, "Party & Command")
        assertEquals("Party & Command", route())
        val field =
            MainActivity::class.java.getDeclaredField("partyName").apply { isAccessible = true }
                .get(activity) as EditText
        await("Party name editable") { field.isShown && field.isEnabled }
        field.requestFocus()
        field.setText("Unsaved draft 91")
        tripleVolumeUp()
        await("one success feedback") { feedback.size == 1 }
        assertTrackingHomeWithSos()
        assertFalse(field.hasFocus())
        openNativeScreen(activity, "Party & Command")
        assertEquals("Unsaved draft 91", field.text.toString())
    }

    @Test
    fun volumeWithRecordSheetOpenDismissesItAndReturnsHome() = runBlocking {
        val old = System.currentTimeMillis() - 60_000
        app.repository.saveSos(Protocol.newId(), old, old, null, Health())
        enableShortcut()
        openNativeScreen(activity, "SOS details")
        idle()
        val sheet = ShadowAlertDialog.getLatestAlertDialog()
        assertTrue("record sheet open", sheet.isShowing)
        tripleVolumeUp()
        await("one success feedback") { feedback.size == 1 }
        idle()
        assertFalse("dialog dismissed", sheet.isShowing)
        assertEquals(2, sosCount())
        assertTrackingHomeWithSos()
    }

    @Test
    fun failedSaveDisabledShortcutAndDiagnosticTestGiveNoSuccessOrNavigation() = runBlocking {
        // Disabled shortcut: ordinary volume handling only.
        enableShortcut(false)
        tab("Settings").performClick()
        tripleVolumeUp()
        settle()
        assertTrue(feedback.isEmpty())
        assertEquals(0, sosCount())
        assertEquals("Settings", route())

        // Physical-button diagnostic test keeps the shortcut suppressed.
        enableShortcut()
        openNativeScreen(activity, "Diagnostic tools")
        views().filterIsInstance<Button>().single { it.text == "Start Test" }.performClick()
        tripleVolumeUp()
        settle()
        assertTrue(app.physicalButtonTest.listening)
        assertTrue(feedback.isEmpty())
        assertEquals(0, sosCount())
        views().filterIsInstance<Button>().single { it.isShown && it.text == "Stop Test" }.performClick()

        // Failed durable save keeps the existing failure notice and gives no success signal.
        app.repository.db.openHelper.writableDatabase.execSQL(
            "CREATE TRIGGER full BEFORE INSERT ON outbox BEGIN SELECT RAISE(ABORT,'full'); END"
        )
        tab("Settings").performClick()
        tripleVolumeUp()
        await("failure notice") { app.sosNotice.value?.startsWith("SOS NOT SAVED") == true }
        settle()
        assertTrue(feedback.isEmpty())
        assertEquals("Settings", route())
        app.sosNotice.value = null
        val button = sosButton()
        touch(button, MotionEvent.ACTION_DOWN)
        idle(SosHoldGesture.HOLD_MS)
        touch(button, MotionEvent.ACTION_UP)
        await("failure notice") { app.sosNotice.value?.startsWith("SOS NOT SAVED") == true }
        settle()
        assertTrue(feedback.isEmpty())
        assertEquals("Settings", route())
        assertEquals(0, sosCount())
        assertFalse("no SOS vibration without a new durable SOS", vibrator().isVibrating)
    }

    @Test
    fun bothTriggersGiveTheSameDedicatedVibrationWithSystemTouchFeedbackOff() = runBlocking {
        // Android's touch-feedback setting must not silence the SOS success vibration.
        Settings.System.putInt(app.contentResolver, Settings.System.HAPTIC_FEEDBACK_ENABLED, 0)
        tab("Settings").performClick()
        val button = sosButton()
        touch(button, MotionEvent.ACTION_DOWN)
        idle(SosHoldGesture.HOLD_MS)
        await("hold success") { feedback.size == 1 }
        assertSosVibration()
        val holdPattern = vibrator().pattern.copyOf()
        val holdUsage = (vibrator().vibrationAttributesFromLastVibration as VibrationAttributes).usage
        touch(button, MotionEvent.ACTION_UP)
        idle()

        ShadowVibrator.reset()
        enableShortcut()
        tab("Settings").performClick()
        // Past the 3 s coalescing window, so this is a new, separately stored SOS.
        idle(3500)
        delay(3500)
        tripleVolumeUp()
        await("volume success") { feedback.size == 2 }
        assertSosVibration()
        assertArrayEquals(holdPattern, vibrator().pattern)
        assertEquals(holdUsage, (vibrator().vibrationAttributesFromLastVibration as VibrationAttributes).usage)
        assertEquals(2, sosCount())
        assertTrackingHomeWithSos()
    }

    /** Blocks Room writers (so the SOS save waits) until the returned latch is released. */
    private fun holdWriteLock(): java.util.concurrent.CountDownLatch {
        val release = java.util.concurrent.CountDownLatch(1)
        val held = java.util.concurrent.CountDownLatch(1)
        Thread {
            val db = app.repository.db.openHelper.writableDatabase
            db.beginTransaction()
            held.countDown()
            release.await()
            db.setTransactionSuccessful()
            db.endTransaction()
        }.start()
        held.await()
        return release
    }

    @Test
    fun successSavedWhileScreenIsRecreatedIsDeliveredOnceToTheNewScreen() = runBlocking {
        enableShortcut()
        tab("Settings").performClick()
        val release = holdWriteLock()
        tripleVolumeUp()
        settle()
        assertTrue("not saved yet", feedback.isEmpty())
        // Screen recreation (e.g. rotation) while the save is still pending.
        controller.pause().stop().destroy()
        release.countDown()
        await("saved") { sosCount() == 1 }
        settle()
        assertTrue("no resumed screen: feedback waits", feedback.isEmpty())
        assertFalse(vibrator().isVibrating)

        controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        await("delivered to the new screen") { feedback.size == 1 }
        assertSame(activity.window.decorView, feedback.single())
        assertSosVibration()
        assertTrackingHomeWithSos()

        // Pausing and resuming again (or another recreation) never replays it.
        ShadowVibrator.reset()
        controller.pause().resume()
        settle()
        controller.recreate()
        settle()
        assertEquals(1, feedback.size)
        assertFalse(vibrator().isVibrating)
        assertEquals(1, sosCount())
    }

    @Test
    fun successNotPickedUpWithinTheWindowIsDroppedNotReplayedLater() = runBlocking {
        tab("Settings").performClick()
        idle()
        val release = holdWriteLock()
        try {
            val button = sosButton()
            touch(button, MotionEvent.ACTION_DOWN)
            idle(SosHoldGesture.HOLD_MS)
            // Finish the real hold before stopping the Activity. The writer
            // still owns the DB lock, so the SOS cannot have been saved yet.
            await("SOS hold reached activation before stopping") {
                app.sosNotice.value?.startsWith("SOS trigger detected") == true
            }
            controller.pause().stop()
        } finally {
            release.countDown()
        }
        await("saved") { sosCount() == 1 }
        settle()
        // The user comes back much later: old SOS feedback must not fire now.
        idle(SOS_SUCCESS_WINDOW_MS + 1000)
        controller.start().resume()
        settle()
        assertTrue(feedback.isEmpty())
        assertFalse(vibrator().isVibrating)
        assertEquals("Settings", route())
    }
}
