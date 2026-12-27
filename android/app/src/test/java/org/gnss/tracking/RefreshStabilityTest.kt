package org.gnss.tracking

import android.Manifest
import android.content.pm.PackageManager
import android.graphics.Rect
import android.location.LocationManager
import android.net.ConnectivityManager
import android.os.Looper
import android.provider.Settings
import android.text.Editable
import android.text.TextWatcher
import android.view.View
import android.view.ViewGroup
import android.view.accessibility.AccessibilityManager
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.Button
import android.widget.ScrollView
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import java.time.Duration
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeout
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.util.ReflectionHelpers
import org.robolectric.util.ReflectionHelpers.ClassParameter

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
class RefreshStabilityTest {
    private val app get() = ApplicationProvider.getApplicationContext<TrackingApp>()

    private fun shown(activity: MainActivity) =
        nativeViews(activity.findViewById(android.R.id.content)).filter { it.isShown }

    private fun button(activity: MainActivity, label: String) = shown(activity).filterIsInstance<Button>()
        .single { it.text.toString() == label || it.contentDescription?.toString() == label }

    private fun owner(activity: MainActivity, name: String) =
        MainActivity::class.java.getDeclaredField(name).apply { isAccessible = true }.get(activity) as TextView

    private fun writes(view: TextView): List<String> {
        val values = mutableListOf<String>()
        view.addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence, start: Int, count: Int, after: Int) = Unit
            override fun onTextChanged(s: CharSequence, start: Int, before: Int, count: Int) {
                values += s.toString()
            }
            override fun afterTextChanged(s: Editable) = Unit
        })
        return values
    }

    private suspend fun settle(ticks: Int = 8) = repeat(ticks) {
        shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(20))
        delay(20)
    }

    private suspend fun until(check: () -> Boolean) = withTimeout(10_000) {
        while (!check()) settle(1)
    }

    private fun layout(activity: MainActivity) {
        val content = activity.findViewById<ViewGroup>(android.R.id.content)
        content.measure(View.MeasureSpec.makeMeasureSpec(720, View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec(640, View.MeasureSpec.EXACTLY))
        content.layout(0, 0, 720, 640)
    }

    @Test
    @Config(qualifiers = "w360dp-h800dp-port-xhdpi")
    fun trackingExposesStorageFaultAndJumpsToExistingRecoveryControls() = runBlocking {
        withContext(Dispatchers.IO) {
            app.repository.settings("A-07", "Alpha Patrol", "http://192.168.0.10:8080", 10, false)
        }
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        try {
            val a = controller.get()
            until { owner(a, "startButton").isEnabled }
            val problem = "Storage needs attention"
            app.operational.value = Operational(tracking = true, error = problem)
            until { owner(a, "trackingError").text.toString() == problem }
            settle()
            val content = a.findViewById<ViewGroup>(android.R.id.content)
            fun frame() {
                content.measure(View.MeasureSpec.makeMeasureSpec(720, View.MeasureSpec.EXACTLY),
                    View.MeasureSpec.makeMeasureSpec(1600, View.MeasureSpec.EXACTLY))
                content.layout(0, 0, 720, 1600)
                content.viewTreeObserver.dispatchOnGlobalLayout()
            }
            fun top(view: View) = Rect().also { content.offsetDescendantRectToMyCoords(view, it) }.top
            frame()
            val fault = owner(a, "trackingError")
            val start = owner(a, "startButton")
            assertTrue(fault.isShown && top(fault) >= 0 && top(fault) + fault.height <= top(start))
            val shortcut = owner(a, "commandSummary").parent as View
            assertTrue(shortcut.contentDescription.contains("Saved data & sync"))
            assertTrue(shortcut.performClick())
            frame()
            settle()
            frame()
            val retry = button(a, "Retry saved messages")
            val hold = button(a, "Hold to activate SOS")
            assertTrue("Recovery action must be above SOS", top(retry) >= 0 && top(retry) + retry.height <= top(hold))
            assertTrue(button(a, "Health").isSelected)
        } finally {
            controller.pause().stop().destroy()
            app.finishForTests()
        }
    }

    @Test
    fun readinessKeepsMountedActionsThroughTicksAndMovesOnlyTheChangedRequirement() = runBlocking {
        withContext(Dispatchers.IO) {
            app.repository.settings("A-07", "Alpha Patrol", "http://192.168.0.10:8080", 10, false)
        }
        shadowOf(app).grantPermissions(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.POST_NOTIFICATIONS)
        RuntimeEnvironment.setQualifiers("w360dp-h360dp-port-xhdpi")
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup().windowFocusChanged(true)
        try {
            val activity = controller.get()
            // Deliver the foreground visibility signal that the test window manager omits.
            // Android clears accessibility focus on every traversal of a hidden window.
            val viewRoot = ReflectionHelpers.callInstanceMethod<Any>(activity.window.decorView, "getViewRootImpl")
            ReflectionHelpers.callInstanceMethod<Unit>(viewRoot, "dispatchAppVisibility", ClassParameter.from(Boolean::class.javaPrimitiveType, true))
            val gps = shadowOf(activity.getSystemService(LocationManager::class.java))
            gps.setProviderEnabled(LocationManager.GPS_PROVIDER, true)
            until { owner(activity, "startButton").isEnabled }
            openNativeScreen(activity, "Field readiness")
            settle()
            layout(activity)
            val background = button(activity, "Open battery settings · Background activity")
            var detaches = 0
            var attaches = 0
            background.addOnAttachStateChangeListener(object : View.OnAttachStateChangeListener {
                override fun onViewAttachedToWindow(v: View) { attaches++ }
                override fun onViewDetachedFromWindow(v: View) { detaches++ }
            })
            val accessibility = shadowOf(activity.getSystemService(AccessibilityManager::class.java))
            accessibility.setEnabled(true)
            accessibility.setTouchExplorationEnabled(true)
            val accessibilityFocus = AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS
            background.isFocusableInTouchMode = true
            assertTrue("Fix accepts keyboard focus", background.requestFocus())
            val scroll = shown(activity).filterIsInstance<ScrollView>().single()
            // The compact footer can now expose the entire button at scrollY=0.
            // Exercise a real nonzero offset regardless of whether Android has to reveal it.
            scroll.scrollBy(0, background.height / 4)
            background.requestRectangleOnScreen(Rect(0, 0, background.width, background.height), true)
            settle()
            val scrollBefore = scroll.scrollY
            assertTrue("Compact fixture must exercise scroll retention", scrollBefore > 0)
            assertTrue("Fix accepts Android accessibility focus", background.performAccessibilityAction(accessibilityFocus, null))
            assertEquals(View.VISIBLE, background.windowVisibility)
            assertTrue("Fix is visible in the window", background.getGlobalVisibleRect(Rect()))
            assertTrue("Android reports the initial focus", background.createAccessibilityNodeInfo().isAccessibilityFocused)
            assertEquals(0, detaches)
            val fixAge = owner(activity, "fixAge")
            repeat(6) { tick ->
                val seconds = tick + 1
                app.operational.value = Operational(tracking = true, gnss = "fix", accuracy = 3.0, ageMillis = seconds * 1000L)
                until { fixAge.text.toString() == "$seconds s ago" }
                assertSame(background, button(activity, "Open battery settings · Background activity"))
                assertEquals(scrollBefore, scroll.scrollY)
                assertTrue(background.hasFocus())
                assertTrue("Fix is still visible after tick $seconds", background.getGlobalVisibleRect(Rect()))
                assertTrue("Accessibility focus after tick $seconds", background.createAccessibilityNodeInfo().isAccessibilityFocused)
            }
            assertTrue(button(activity, "Recheck").performClick())
            assertEquals(0, attaches)
            assertEquals(0, detaches)

            // Move GPS and precise location independently. Unchanged siblings stay attached.
            gps.setProviderEnabled(LocationManager.GPS_PROVIDER, false)
            assertTrue(button(activity, "Recheck").performClick())
            val enableGps = button(activity, "Open Location settings · Location (GPS)")
            assertTrue(enableGps.performClick())
            assertEquals(Settings.ACTION_LOCATION_SOURCE_SETTINGS, shadowOf(activity).nextStartedActivity.action)
            shadowOf(app).denyPermissions(Manifest.permission.ACCESS_FINE_LOCATION)
            assertTrue(button(activity, "Recheck").performClick())
            val precise = button(activity, "Allow precise location · Precise location")
            val group = (precise.parent as View).parent as ViewGroup
            assertSame(group, (enableGps.parent as View).parent)
            assertTrue(group.indexOfChild(precise.parent as View) < group.indexOfChild(enableGps.parent as View))
            assertEquals(0, detaches)
            assertTrue(background.hasFocus())
            assertTrue(background.createAccessibilityNodeInfo().isAccessibilityFocused)

            precise.isFocusableInTouchMode = true
            assertTrue(precise.requestFocus())
            assertTrue(precise.performAccessibilityAction(accessibilityFocus, null))
            shadowOf(app).grantPermissions(Manifest.permission.ACCESS_FINE_LOCATION)
            activity.onRequestPermissionsResult(1, arrayOf(Manifest.permission.ACCESS_FINE_LOCATION), intArrayOf(PackageManager.PERMISSION_GRANTED))
            assertFalse(precise.isShown)
            assertFalse(precise.hasFocus())
            assertFalse(precise.createAccessibilityNodeInfo().isAccessibilityFocused)
            assertSame(enableGps, button(activity, "Open Location settings · Location (GPS)"))
            assertEquals(0, detaches)

            gps.setProviderEnabled(LocationManager.GPS_PROVIDER, true)
            assertTrue(button(activity, "Recheck").performClick())
            assertFalse(enableGps.isShown)
            activity.onBackPressed()
            openNativeScreen(activity, "Field readiness")
            assertSame(background, button(activity, "Open battery settings · Background activity"))
        } finally {
            controller.pause().stop().destroy()
            app.finishForTests()
        }
    }

    @Test
    fun trackingOnlyAssignsCanonicalStatusTextWhenItsValueChanges() = runBlocking {
        shadowOf(app.getSystemService(ConnectivityManager::class.java)).clearAllNetworks()
        val now = System.currentTimeMillis()
        val ack = utc(now)
        val observation = withContext(Dispatchers.IO) {
            app.repository.settings("A-07", "Alpha Patrol", "http://192.168.0.10:8080", 10, false)
            app.repository.snapshot(now, Fix(ack, 0, 28.6, 77.2, 3.0, null, null, null, null), Health(gnss_status = "fix"))
        }
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        try {
            val activity = controller.get()
            // This is a presentation fixture. Drive Room and reachability explicitly.
            app.activityVisible = false
            val hero = owner(activity, "trackingSummary")
            val service = owner(activity, "serviceReadiness")
            val fix = owner(activity, "gnssSummary")
            val accuracy = owner(activity, "fixAccuracy")
            val age = owner(activity, "fixAge")
            val command = owner(activity, "commandSummary")
            val pending = owner(activity, "pendingMetric")
            val delivered = owner(activity, "deliveredMetric")
            fun hasText(value: String) = shown(activity).filterIsInstance<TextView>().any { it.text.toString() == value }
            val reachability = Sender::class.java.getDeclaredField("commandReachable").apply { isAccessible = true }
            until { owner(activity, "startButton").isEnabled && pending.text.toString() == "1" }
            settle()
            reachability.set(app.sender, null)
            app.operational.value = Operational(health = Health(battery_percent = 100))
            until { command.text.toString() == "Not checked yet" }
            assertEquals("Not tracking", hero.text.toString())
            val heroWrites = writes(hero)
            val serviceWrites = writes(service)
            val fixWrites = writes(fix)
            val accuracyWrites = writes(accuracy)
            val ageWrites = writes(age)
            val commandWrites = writes(command)
            val pendingWrites = writes(pending)
            val deliveredWrites = writes(delivered)
            settle()
            assertTrue(heroWrites.isEmpty())
            assertTrue(serviceWrites.isEmpty())

            app.operational.value = Operational(starting = true)
            until { hero.text.toString() == "Starting tracking" }
            app.operational.value = Operational(tracking = true)
            until { hero.text.toString() == "Tracking" && fix.text.toString() == "Unavailable" }
            assertEquals("Foreground tracking active", service.text.toString())
            val fresh = Operational(tracking = true, gnss = "fix", accuracy = 3.0)
            repeat(6) { tick ->
                val seconds = tick + 1
                app.operational.value = fresh.copy(ageMillis = seconds * 1000L)
                until { age.text.toString() == "$seconds s ago" }
            }
            settle()
            assertEquals(listOf("Starting tracking", "Tracking"), heroWrites)
            assertEquals(listOf("Foreground tracking active"), serviceWrites)
            assertEquals(listOf("Unavailable", "Fresh"), fixWrites)
            assertEquals(listOf("±3.0 m"), accuracyWrites)
            assertEquals((1..6).map { "$it s ago" }, ageWrites)
            assertTrue(commandWrites.isEmpty())
            assertTrue(pendingWrites.isEmpty())
            assertTrue(deliveredWrites.isEmpty())

            reachability.set(app.sender, false)
            app.operational.value = fresh.copy(accuracy = 8.0, ageMillis = 42_000)
            until { command.text.toString() == "Unreachable" && fix.text.toString() == "Stale" }
            assertEquals("±8.0 m", accuracy.text.toString())
            assertEquals("42 s ago", age.text.toString())
            assertTrue(hasText("Sends automatically when reachable"))
            reachability.set(app.sender, true)
            withContext(Dispatchers.IO) {
                app.repository.dao.updateRow(observation.copy(deliveredAt = ack))
                app.repository.edit { it.copy(lastAck = ack) }
            }
            until { command.text.toString() == "Reachable" && delivered.text.toString() == "1" && hasText("Last ACK ${shortUtcTime(ack)}") }
            assertEquals(listOf("Unreachable", "Reachable"), commandWrites)
            assertEquals(listOf("0"), pendingWrites)
            assertEquals(listOf("1"), deliveredWrites)

            app.operational.value = fresh.copy(stopping = true)
            until { hero.text.toString() == "Stopping tracking" }
            app.operational.value = Operational()
            until { hero.text.toString() == "Not tracking" }
            assertEquals(listOf("Starting tracking", "Tracking", "Stopping tracking", "Not tracking"), heroWrites)
            assertEquals(listOf("Foreground tracking active", "Start from the app · Android limits apply"), serviceWrites)

            val sos = withContext(Dispatchers.IO) { app.repository.saveSos(Protocol.newId(), now, now, null, Health()).row }
            until { hasText("Waiting for Command receipt · retries automatically") }
            val waiting = shown(activity).filterIsInstance<TextView>()
                .single { it.text.toString() == "Waiting for Command receipt · retries automatically" }
            val receiptWrites = writes(waiting)
            app.operational.value = Operational(health = Health(battery_percent = 80))
            settle()
            assertTrue(receiptWrites.isEmpty())
            withContext(Dispatchers.IO) { app.repository.dao.updateRow(sos.copy(deliveredAt = ack)) }
            until { waiting.text.toString() == shortUtcTime(ack) }
            settle()
            assertEquals(listOf(shortUtcTime(ack)), receiptWrites)
            assertTrue(shown(activity).filterIsInstance<TextView>().any { it.text.startsWith("Not shown on this phone") })
        } finally {
            controller.pause().stop().destroy()
            app.finishForTests()
        }
    }
}
