package org.gnss.tracking

import android.app.AlertDialog
import android.graphics.Rect
import android.os.Looper
import android.view.View
import android.widget.Button
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import kotlinx.coroutines.*
import org.junit.After
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.android.controller.ActivityController
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowAlertDialog

/**
 * Issue #125: SOS banner follows the exact operator acknowledgement, Sync now keeps its
 * place, and Command alerts are opened from a cue instead of an inline block. Real Room
 * and the production Activity; fixtures are synthetic rows, never mocked UI state.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
class ProductionPolishTest {
    private val app get() = ApplicationProvider.getApplicationContext<TrackingApp>()
    private val hour = 3_600_000L

    private suspend fun until(check: () -> Boolean) = withTimeout(15000) {
        while (!check()) {
            shadowOf(Looper.getMainLooper()).idleFor(java.time.Duration.ofMillis(50))
            delay(10)
        }
    }

    private suspend fun settle() = repeat(12) {
        shadowOf(Looper.getMainLooper()).idleFor(java.time.Duration.ofMillis(50))
        delay(10)
    }

    private fun shown(a: MainActivity) =
        nativeViews(a.findViewById(android.R.id.content)).filter { it.isShown }

    private fun texts(a: MainActivity) =
        shown(a).filterIsInstance<TextView>().map { it.text.toString() }

    @After fun finish() = runBlocking { app.finishForTests() }

    private suspend fun saveSos(delivered: Boolean, ageMillis: Long = 0): Outbound =
        withContext(Dispatchers.IO) {
            val at = System.currentTimeMillis() - ageMillis
            val row = app.repository.saveSos(Protocol.newId(), at, at, null, Health()).row
            if (delivered) app.repository.dao.updateRow(row.copy(deliveredAt = utc(at + 1000)))
            app.repository.dao.row(row.sequence)!!
        }

    private suspend fun enroll() =
        withContext(Dispatchers.IO) {
            app.repository.edit {
                it.copy(controlAuthority = Protocol.newId(), controlEnrollment = Protocol.newId())
            }
        }

    private suspend fun applyNotice(event: String, at: String = "2026-10-06T12:01:00.000Z") =
        withContext(Dispatchers.IO) {
            val state = app.repository.state()
            app.repository.dao.insertCommand(
                CommandRecord(
                    Protocol.newId(),
                    state.controlAuthority!!,
                    state.deviceId,
                    state.controlEnrollment!!,
                    SosAcknowledgement.OPERATION,
                    1,
                    System.currentTimeMillis(),
                    state = "applied",
                    attempted = true,
                    reason = "Operator acknowledgement recorded on this phone",
                    effective = "Operator acknowledged at $at",
                    requested = "event_id=$event; acknowledged_at=$at",
                )
            )
        }

    private suspend fun alert(
        message: String,
        state: String = "output_attempted",
        mode: String = "normal",
        id: String = Protocol.newId(),
        received: Long = System.currentTimeMillis(),
    ): String =
        withContext(Dispatchers.IO) {
            val device = app.repository.state().deviceId
            val timing = if (mode == "urgent") "\"duration_s\":60,\"repeat_s\":10" else "\"duration_s\":5,\"repeat_s\":5"
            app.repository.dao.insertCommand(
                CommandRecord(
                    id, "authority", device, "enrollment", "alert", received, received,
                    state = state,
                    attempted = state != "alert_blocked",
                    requested = """{"mode":"$mode","message":"$message",$timing}""",
                )
            )
            id
        }

    private suspend fun launch(): ActivityController<MainActivity> {
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        until { shown(controller.get()).filterIsInstance<Button>().any { it.text == "Start Tracking" } }
        return controller
    }

    private fun open(block: suspend (MainActivity) -> Unit) = runBlocking {
        val controller = launch()
        try {
            block(controller.get())
        } finally {
            controller.pause().stop().destroy()
        }
    }

    private fun banner(a: MainActivity) = texts(a).contains("SOS active")

    // ---- A1: SOS banner ---------------------------------------------------------------

    @Test
    fun bannerOutlivesReceiptAndClearsOnlyOnTheMatchingOperatorAcknowledgement() = runBlocking {
        enroll()
        var controller = launch()
        try {
            var a = controller.get()
            // Saved, not received.
            val pending = saveSos(delivered = false, ageMillis = 2 * hour)
            until { banner(a) && texts(a).contains("Waiting until Command receives the SOS") }
            // Received by Command long ago: transport receipt and age never clear the banner.
            withContext(Dispatchers.IO) {
                app.repository.dao.updateRow(pending.copy(deliveredAt = utc(pending.capturedMillis + 1000)))
            }
            until { texts(a).contains("Not yet — Command has not reported an operator acknowledgement") }
            assertTrue("Delivered, unacknowledged SOS keeps its banner after 30 minutes", banner(a))
            // Relaunch keeps the unresolved incident.
            controller.pause().stop().destroy()
            controller = launch()
            a = controller.get()
            until { banner(a) }
            // Unrelated notice: no effect.
            applyNotice(Protocol.newId())
            settle()
            assertTrue(banner(a))
            // Matching, durably applied notice clears it; the dock and history keep the proof.
            applyNotice(pending.messageId)
            until { !banner(a) }
            until { texts(a).contains("SOS acknowledged by an operator") }
            // Duplicate / replayed notice and relaunch stay cleared.
            applyNotice(pending.messageId, "2026-10-06T12:05:00.000Z")
            settle()
            assertFalse(banner(a))
            controller.pause().stop().destroy()
            controller = launch()
            a = controller.get()
            settle()
            assertFalse("Relaunch does not resurrect an acknowledged incident", banner(a))
            withContext(Dispatchers.IO) {
                assertEquals("SOS history is retained", 1, app.repository.dao.sosHistory().size)
                assertEquals(
                    "The earliest acknowledgement remains the durable record",
                    "2026-10-06T12:01:00.000Z",
                    SosAcknowledgement.byEvent(app.repository.dao.commandHistory())[pending.messageId],
                )
            }
        } finally {
            controller.pause().stop().destroy()
        }
    }

    @Test
    fun delayedAcknowledgementOfAnOlderSosNeverClearsANewerUnresolvedOne() = open { a ->
        enroll()
        val older = saveSos(delivered = true, ageMillis = 3 * hour)
        val newer = saveSos(delivered = true, ageMillis = hour)
        until { banner(a) }
        val newerRaised = "Raised ${shortCommandTime(newer.capturedMillis)} on this phone"
        until { texts(a).contains(newerRaised) }
        applyNotice(older.messageId)
        settle()
        assertTrue("Newer incident stays", banner(a) && texts(a).contains(newerRaised))
        assertTrue(texts(a).contains("SOS received · awaiting operator ACK"))
        assertFalse(texts(a).contains("SOS acknowledged by an operator"))
        applyNotice(newer.messageId, "2026-10-06T12:02:00.000Z")
        until { !banner(a) }
    }

    @Test
    fun acknowledgingTheNewerSosLeavesAnOlderUnresolvedOneVisible() = open { a ->
        enroll()
        val older = saveSos(delivered = true, ageMillis = 3 * hour)
        val newer = saveSos(delivered = true, ageMillis = hour)
        until { banner(a) }
        applyNotice(newer.messageId)
        val olderRaised = "Raised ${shortCommandTime(older.capturedMillis)} on this phone"
        until { texts(a).contains(olderRaised) }
        assertTrue(banner(a))
        assertFalse(texts(a).contains("SOS acknowledged by an operator"))
    }

    @Test
    fun unresolvedSelectionIsExactPerEvent() {
        fun row(n: Long, delivered: Boolean, at: Long) =
            Outbound(n, "event-$n", "sos", at, "{}", if (delivered) "2026-10-06T12:00:00.000Z" else null)
        // The phone clock moved backwards before event 3. Room orders by sequence.
        val rows = listOf(row(3, false, 500), row(2, true, 2000), row(1, true, 1000))
        fun pick(vararg ids: String) =
            SosAcknowledgement.unresolved(rows, ids.associateWith { "t" })?.messageId
        assertEquals("event-3", pick())
        assertEquals("event-2", pick("event-3"))
        assertEquals("event-2", pick("event-3", "event-1"))
        assertEquals("event-1", pick("event-3", "event-2"))
        assertNull(pick("event-1", "event-2", "event-3"))
        assertEquals("Unrelated ids are ignored", "event-3", pick("other"))
    }

    @Test
    fun unenrolledPhoneKeepsReceivedSosUntilItCanLearnTheAcknowledgement() = open { a ->
        val sos = saveSos(delivered = true, ageMillis = hour)
        until { banner(a) && texts(a).contains("SOS received · ACK not shown on phone") }
        enroll()
        until { banner(a) && texts(a).contains("SOS received · awaiting operator ACK") }
        applyNotice(sos.messageId)
        until { !banner(a) && texts(a).contains("SOS acknowledged by an operator") }
    }

    // ---- A2: Sync now -----------------------------------------------------------------

    private fun bounds(a: MainActivity, v: View) =
        Rect(0, 0, v.width, v.height).also {
            (a.findViewById<View>(android.R.id.content) as android.view.ViewGroup).offsetDescendantRectToMyCoords(v, it)
        }

    @Test
    fun syncNowStaysMountedWithStableGeometryAcrossStates() = open { verifySyncGeometry(it) }

    private suspend fun verifySyncGeometry(a: MainActivity) {
        fun sync() = shown(a).filterIsInstance<Button>().single {
            it.text.toString() in listOf("Sync now", "Syncing…", "Waiting for Command")
        }
        withContext(Dispatchers.IO) { app.repository.edit { it.copy(endpoint = "http://127.0.0.1:9") } }
        settle()
        val button = sync()
        val idle = bounds(a, button)
        assertEquals("Sync now", button.text.toString())
        assertFalse("Nothing to send: mounted but disabled", button.isEnabled)
        assertTrue(idle.width() > 0 && idle.height() > 0)

        val session = app.repository.beginTracking()
        val at = System.currentTimeMillis() - 86_400_000L
        val row = app.repository.saveObservation(
            CapturedObservation(
                Protocol.newId(), at, Fix(utc(at), 0, 28.0, 77.0, 1.0, null, null, null, null),
                Health(gnss_status = "fix"), null, 1000000000L, CompletableDeferred(session),
            )
        )
        app.repository.endTracking()
        until { sync().isEnabled }
        assertSame("Same view instance", button, sync())
        assertEquals("Sync now", button.text.toString())
        assertEquals("Pending work does not move the button", idle, bounds(a, button))

        withContext(Dispatchers.IO) {
            app.repository.edit { it.copy(deliveryPaused = true) }
        }
        until { !sync().isEnabled }
        assertEquals(idle, bounds(a, button))
        withContext(Dispatchers.IO) {
            app.repository.dao.updateRow(row.copy(quarantined = true))
            app.repository.edit { it.copy(deliveryPaused = false) }
        }
        settle()
        assertFalse("Quarantine requires recovery", sync().isEnabled)
        withContext(Dispatchers.IO) { app.repository.dao.updateRow(row) }
        until { sync().isEnabled }
        button.performClick()
        until { !sync().isEnabled }
        assertSame(button, sync())
        assertTrue("Working state is truthful", button.text.toString() in listOf("Syncing…", "Waiting for Command"))
        assertEquals("Working state keeps geometry", idle, bounds(a, button))
        assertTrue(app.sender.aggressive || app.operational.value.drainStarting)
        // Repeated taps while working never start a second drain or change the state.
        repeat(5) { button.performClick() }
        settle()
        assertFalse(sync().isEnabled)
        assertTrue(app.sender.aggressive)
        assertEquals(idle, bounds(a, button))
        assertEquals(RetainedTransferService::class.java.name, shadowOf(app).nextStartedService.component!!.className)
        assertNull("Repeated taps do not restart background transfer", shadowOf(app).nextStartedService)
        openNativeScreen(a, "Saved data & sync")
        until { texts(a).contains("Continue in background") }
        shown(a).filterIsInstance<Button>().single { it.text == "Continue in background" }.performClick()
        assertEquals(RetainedTransferService::class.java.name, shadowOf(app).nextStartedService.component!!.className)
        openNativeScreen(a, "Tracking")

        // Internal pause (lifecycle/recovery): the button offers the valid resume.
        app.pauseHistory()
        until { sync().isEnabled }
        assertEquals("Sync now", button.text.toString())
        assertEquals(idle, bounds(a, button))

        // Durable Command ACK drains the queue: back to idle, still mounted.
        withContext(Dispatchers.IO) {
            app.repository.dao.updateRow(app.repository.dao.row(row.sequence)!!.copy(deliveredAt = utc(System.currentTimeMillis())))
        }
        app.operational.value = app.operational.value.copy(historyPaused = false)
        until { !sync().isEnabled && sync().text.toString() == "Sync now" }
        assertSame(button, sync())
        assertEquals(idle, bounds(a, button))
    }

    @Test
    @Config(qualifiers = "w360dp-h800dp-xhdpi")
    @Suppress("DEPRECATION")
    fun largeTextKeepsDeliveryAndSafetyActionsLegible() {
        val resources = app.resources
        val original = android.content.res.Configuration(resources.configuration)
        val large = android.content.res.Configuration(original).apply { fontScale = 2f }
        resources.updateConfiguration(large, resources.displayMetrics)
        try {
            open { a ->
                verifySyncGeometry(a)
                enroll()
                val event = saveSos(delivered = true)
                applyNotice(event.messageId)
                val status = "SOS acknowledged by an operator"
                until { texts(a).contains(status) }
                settle()
                val labels = shown(a).filterIsInstance<TextView>()
                val dock = labels.single { it.text == status }
                assertEquals(status.length, dock.layout.getLineEnd(dock.lineCount - 1))
                assertEquals(1, labels.single { it.text == "Diagnostics" }.lineCount)
            }
        } finally {
            resources.updateConfiguration(original, resources.displayMetrics)
        }
    }

    // ---- A3: Command alerts -----------------------------------------------------------

    private fun cue(a: MainActivity) =
        shown(a).firstOrNull {
            it.isClickable && it.contentDescription?.let { d ->
                d.startsWith("Command alert") || d.startsWith("Urgent alert")
            } == true
        }

    @Test
    fun commandAlertArrivesAsACueOpensReadsAndReopensAfterRelaunch() = runBlocking {
        var controller = launch()
        try {
            var a = controller.get()
            assertNull("No cue without an unread alert", cue(a))
            val id = alert("Regroup at the north gate")
            until { cue(a) != null }
            assertTrue(texts(a).contains("Regroup at the north gate"))
            assertFalse(
                "The inline alert block is gone from Tracking",
                shown(a).filterIsInstance<Button>().any { it.text == "Acknowledge / Stop Alert" },
            )
            // Duplicate delivery of the same instruction: one durable record, one cue.
            assertTrue(runCatching { alert("Regroup at the north gate", id = id) }.isFailure)
            settle()
            assertEquals(1, shown(a).count { it.contentDescription?.startsWith("Command alert") == true })
            // Open and close without acknowledging. The read marker is local.
            cue(a)!!.performClick()
            settle()
            var dialog = ShadowAlertDialog.getLatestAlertDialog()
            assertTrue(shadowOf(dialog).message.toString().startsWith("Regroup at the north gate"))
            dialog.getButton(AlertDialog.BUTTON_NEGATIVE).performClick()
            settle()
            assertNotNull(cue(a))
            assertTrue(texts(a).contains("Read"))
            assertNotEquals(
                "Closing is not acknowledging",
                "recipient_acknowledged",
                withContext(Dispatchers.IO) { app.repository.dao.command(id)!!.state },
            )
            // Relaunch: the read alert still offers its recipient action.
            controller.pause().stop().destroy()
            controller = launch()
            a = controller.get()
            until { cue(a) != null && texts(a).contains("Read") }
            cue(a)!!.performClick()
            settle()
            dialog = ShadowAlertDialog.getLatestAlertDialog()
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).performClick()
            until { cue(a) == null }
            assertEquals("recipient_acknowledged", withContext(Dispatchers.IO) { app.repository.dao.command(id)!!.state })
            // Read alerts are retained and reopen after another relaunch.
            controller.pause().stop().destroy()
            controller = launch()
            a = controller.get()
            settle()
            assertNull(cue(a))
            openNativeScreen(a, "Phone Alerts")
            until { texts(a).contains("Regroup at the north gate") }
            assertTrue(texts(a).contains("Acknowledged"))
        } finally {
            controller.pause().stop().destroy()
        }
    }

    @Test
    fun cueCoversBlockedNotificationsMultipleLongAndEmptyMessages() = open { a ->
        // Android blocked the notification output: in-app access does not depend on it.
        val blocked = alert("", state = "alert_blocked", received = System.currentTimeMillis() - 5000)
        until { texts(a).any { it.startsWith("Command alert · Output ") } }
        assertTrue("Empty message is stated, not blank", texts(a).contains("No message text"))
        assertTrue(texts(a).contains("Open"))
        val long = "Proceed to checkpoint seven via the eastern ridge trail and report water and battery status on arrival ".padEnd(160, 'x')
        alert(long, mode = "urgent")
        until { texts(a).contains(long) }
        assertTrue(texts(a).any { it.startsWith("Urgent alert") })
        assertTrue("Unread count is shown", texts(a).contains("2 new"))
        val row = cue(a)!!
        val root = a.findViewById<View>(android.R.id.content)
        val r = bounds(a, row)
        assertTrue("Long message stays inside the screen", r.left >= 0 && r.right <= root.width)
        assertNotEquals(
            "The blocked alert is retained unread",
            "recipient_acknowledged",
            withContext(Dispatchers.IO) { app.repository.dao.command(blocked)!!.state },
        )
    }

    @Test
    fun newerNormalMessageCannotHideAnUnreadUrgentAlert() = open { a ->
        val urgent = alert("Regroup now", mode = "urgent", received = System.currentTimeMillis() - 5000)
        alert("New schedule", state = "alert_blocked")
        until { texts(a).contains("2 new") }
        assertTrue(texts(a).contains("Regroup now"))
        cue(a)!!.performClick()
        val dialog = ShadowAlertDialog.getLatestAlertDialog()
        assertTrue(shadowOf(dialog).message.toString().startsWith("Regroup now"))
        dialog.getButton(AlertDialog.BUTTON_NEGATIVE).performClick()
        until { texts(a).contains("New schedule") }
        assertNotEquals(
            "recipient_acknowledged",
            withContext(Dispatchers.IO) { app.repository.dao.command(urgent)!!.state },
        )
        cue(a)!!.performClick()
        val normal = ShadowAlertDialog.getLatestAlertDialog()
        assertTrue(shadowOf(normal).message.toString().startsWith("New schedule"))
        normal.getButton(AlertDialog.BUTTON_NEGATIVE).performClick()
        until { texts(a).contains("Read") && texts(a).contains("Regroup now") }
    }

    @Test
    fun alertCueNeverReplacesTheSosBanner() = open { a ->
        saveSos(delivered = false)
        alert("Hold position")
        until { banner(a) && cue(a) != null }
        val sosTop = bounds(a, shown(a).filterIsInstance<TextView>().first { it.text.toString() == "SOS active" }).top
        assertTrue("SOS stays above the alert cue", sosTop < bounds(a, cue(a)!!).top)
    }
}
