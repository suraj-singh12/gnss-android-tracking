package org.gnss.tracking

import android.os.Looper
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
import org.robolectric.annotation.Config

/** #87: the SOS card and dock never claim an operator acknowledgement without proof. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
class SosAcknowledgementUiTest {
    private val app get() = ApplicationProvider.getApplicationContext<TrackingApp>()

    private suspend fun until(check: () -> Boolean) = withTimeout(15000) {
        while (!check()) {
            shadowOf(Looper.getMainLooper()).idleFor(java.time.Duration.ofMillis(50))
            delay(10)
        }
    }

    private fun texts(a: MainActivity) =
        nativeViews(a.findViewById(android.R.id.content))
            .filter { it.isShown }
            .filterIsInstance<TextView>()
            .map { it.text.toString() }

    @After fun finish() = runBlocking { app.finishForTests() }

    private suspend fun saveSos(delivered: Boolean): Outbound =
        withContext(Dispatchers.IO) {
            val now = System.currentTimeMillis()
            val row = app.repository.saveSos(Protocol.newId(), now, now, null, Health()).row
            if (delivered)
                app.repository.dao.updateRow(row.copy(deliveredAt = utc(now + 1000)))
            app.repository.dao.row(row.sequence)!!
        }

    private suspend fun enroll() =
        withContext(Dispatchers.IO) {
            app.repository.edit {
                it.copy(controlAuthority = Protocol.newId(), controlEnrollment = Protocol.newId())
            }
        }

    private suspend fun applyNotice(event: String, at: String) =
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

    private fun open(block: suspend (MainActivity) -> Unit) = runBlocking {
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        try {
            val a = controller.get()
            until {
                nativeViews(a.findViewById(android.R.id.content)).filterIsInstance<Button>().any {
                    it.isShown && it.text == "Start Tracking"
                }
            }
            block(a)
        } finally {
            controller.pause().stop().destroy()
        }
    }

    @Test
    fun savedSosWaitsForCommandReceiptBeforeAnyAcknowledgement() = open { a ->
        saveSos(delivered = false)
        until { texts(a).contains("Waiting until Command receives the SOS") }
        assertTrue(texts(a).contains("Saved on phone"))
        assertTrue(texts(a).contains("Received by Command"))
        assertFalse(texts(a).any { it.contains("acknowledged by an operator") })
    }

    @Test
    fun receivedSosOnEnrolledPhoneIsNotShownAsAcknowledged() = open { a ->
        enroll()
        saveSos(delivered = true)
        until {
            texts(a).contains("Not yet — Command has not reported an operator acknowledgement")
        }
        assertTrue(texts(a).contains("SOS received · awaiting operator ACK"))
        assertFalse(texts(a).any { it.contains("Operator ACK at Command") })
        assertFalse(texts(a).contains("SOS acknowledged by an operator"))
    }

    @Test
    fun appliedCommandNoticeShowsTheOperatorAcknowledgement() = open { a ->
        enroll()
        val sos = saveSos(delivered = true)
        until { texts(a).contains("SOS received · awaiting operator ACK") }
        applyNotice(sos.messageId, "2026-10-06T12:01:00.000Z")
        // #125: the matching notice resolves the incident, so its banner clears; the dock
        // and the retained SOS record keep the acknowledgement.
        until { texts(a).contains("SOS acknowledged by an operator") }
        until { !texts(a).contains("SOS active") }
        assertEquals(
            "2026-10-06T12:01:00.000Z",
            withContext(Dispatchers.IO) {
                SosAcknowledgement.byEvent(app.repository.dao.commandHistory())[sos.messageId]
            },
        )
        // A notice for another event never acknowledges this one.
        assertFalse(texts(a).contains("Not yet — Command has not reported an operator acknowledgement"))
    }

    @Test
    fun noticeForAnotherEventDoesNotAcknowledgeThisSos() = open { a ->
        enroll()
        saveSos(delivered = true)
        applyNotice(Protocol.newId(), "2026-10-06T12:01:00.000Z")
        until {
            texts(a).contains("Not yet — Command has not reported an operator acknowledgement")
        }
        assertFalse(texts(a).contains("SOS acknowledged by an operator"))
    }

    @Test
    fun unenrolledPhoneSaysAcknowledgementCannotBeShown() = open { a ->
        saveSos(delivered = true)
        until {
            texts(a)
                .contains("Not shown on this phone — enroll this phone in Command access to receive it")
        }
        assertTrue(texts(a).contains("SOS received · ACK not shown on phone"))
    }
}
