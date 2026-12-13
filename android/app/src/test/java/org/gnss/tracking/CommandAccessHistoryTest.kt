package org.gnss.tracking

import android.os.Looper
import android.view.ViewGroup
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import kotlinx.coroutines.*
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

/** A verified response saved for an earlier Command binding stays readable, marked historical. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
class CommandAccessHistoryTest {
    private suspend fun settle() {
        repeat(15) {
            shadowOf(Looper.getMainLooper()).idle()
            delay(15)
        }
    }

    @Test
    fun previousBindingResponseIsHistoricalUntilTheCurrentBindingVerifies(): Unit = runBlocking {
        val app = ApplicationProvider.getApplicationContext<TrackingApp>()
        val verifiedAt = 1_700_000_000_000L
        try {
            app.repository.settings("Alpha", "Alpha", "http://192.168.1.10:8080", 10)
            val generation = app.repository.state().endpointGeneration + 1
            app.repository.edit {
                it.copy(
                    endpointGeneration = generation,
                    controlLastSuccess = verifiedAt,
                    controlLastGeneration = generation - 1,
                )
            }
            val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
            val activity = controller.get()
            val root = activity.findViewById<ViewGroup>(android.R.id.content)
            fun shown() =
                nativeViews(root).filterIsInstance<TextView>().filter { it.isShown }.map { it.text.toString() }
            openNativeScreen(activity, "Command access")
            settle()
            assertTrue(shown().toString(), "None for this binding" in shown())
            assertTrue("Previous binding: ${utc(verifiedAt)} · historical only" in shown())

            // The new binding verifies: the earlier response is no longer shown as history.
            app.repository.edit { it.copy(controlLastGeneration = generation) }
            settle()
            assertTrue(utc(verifiedAt) in shown())
            assertTrue(shown().none { it.startsWith("Previous binding:") })
            controller.pause().stop().destroy()
        } finally {
            app.finishForTests()
        }
    }

    /** #90: Evidence & rejection reasons rows; every previous fact stays on the page. */
    @Test
    fun evidenceDisclosureGroupsRejectionReasonsAndKeepsEveryTrustFact(): Unit = runBlocking {
        val app = ApplicationProvider.getApplicationContext<TrackingApp>()
        val authority = "c7a1e2d4-5b6f-4a01-8e3c-0d4b2a9f9f20"
        val enrollment = "5e0d7c11-2b9a-4f63-a8d4-91c3e6b0f7a2"
        val endpoint = "http://command-relay-north-sector.field-operations.example.internal:18081"
        val at = 1_762_683_630_000L // 2025-11-09T10:20:30Z
        fun nb(s: String) = s.replace(' ', '\u00A0')
        try {
            app.repository.settings("Alpha", "Alpha", endpoint, 10)
            val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
            val activity = controller.get()
            val root = activity.findViewById<ViewGroup>(android.R.id.content)
            fun shown() = nativeViews(root).filterIsInstance<TextView>().filter { it.isShown }.map { it.text.toString() }
            fun entry() = nativeViews(root).single {
                it.isShown && it.isClickable && it.contentDescription?.startsWith("Evidence & rejection reasons. ") == true
            }
            openNativeScreen(activity, "Command access")
            settle()
            // Empty: collapsed by default with a plain summary; expanded rows say None.
            assertEquals("Evidence & rejection reasons. No security rejections", entry().contentDescription)
            assertEquals("Collapsed", entry().stateDescription)
            assertFalse("Last authenticated instruction or result" in shown())
            entry().performClick()
            assertEquals("Expanded", entry().stateDescription)
            val rows = shown()
            assertTrue(rows.toString(), "Last authenticated instruction or result" in rows && "Security rejections" in rows)
            assertTrue(rows.any { it.startsWith("Empty authenticated polls update response evidence") })
            // Facts the old text block repeated keep their own rows on this page.
            assertTrue("Not enrolled" in rows && endpoint in rows && "None for this binding" in rows)

            val phone = app.repository.state().deviceId
            for ((i, r) in listOf("invalid_signature" to 0L, "command_storage_pressure" to 5L, "invalid_signature" to 9L, "invalid_signature" to 30L).withIndex())
                app.repository.dao.insertCommand(CommandRecord("9f3b2c71-4e0a-4d8b-b6a2-7c1e5d0f3a0$i", authority, phone, enrollment, "security_denied", 0,
                    at - r.second * 60_000, trusted = false, state = "rejected", reason = r.first))
            app.repository.dao.insertCommand(CommandRecord("00000000-0000-4000-8000-0000000000c1", authority, phone, enrollment, "reporting", 1,
                at - 3_600_000, state = "applied", confirmed = true, confirmedAt = at - 3_000_000))
            app.repository.edit { it.copy(controlAuthority = authority, controlEnrollment = enrollment) }
            settle()
            assertEquals("Disclosure state survives a data refresh", "Expanded", entry().stateDescription)
            assertEquals("Evidence & rejection reasons. 4 security rejections · latest ${nb(shortCommandTime(at))}", entry().contentDescription)
            val enrolled = shown()
            assertTrue(shortCommandTime(at - 3_000_000) in enrolled)
            assertFalse("Security rejections" in enrolled)
            // One row per canonical reason, newest first, with the code, count and latest time.
            val reasons = nativeViews(root).filter { it.isShown && it.contentDescription?.endsWith(". Open") == true && "rejection" in it.contentDescription!! }
            assertEquals(
                listOf(
                    "Signature not verified. invalid_signature · 3 rejections · latest ${nb(shortCommandTime(at))}. Open",
                    "Too many unresolved instructions. command_storage_pressure · 1 rejection · latest ${nb(shortCommandTime(at - 300_000))}. Open",
                ),
                reasons.map { it.contentDescription.toString() },
            )
            assertTrue(reasons.all { it.height == 0 || it.height >= (48 * activity.resources.displayMetrics.density).toInt() })
            // Identity, address, state and last verified response remain on the page.
            assertTrue(enrolled.toString(), authority in enrolled && endpoint in enrolled && "None for this binding" in enrolled)
            assertTrue(commandContactLabel(app.repository.state(), app.commandControl.contact, SystemClock.elapsedMillis()) in enrolled)
            // A reason opens the latest record in the existing Activity detail sheet.
            reasons.first().performClick()
            settle()
            val sheet = org.robolectric.shadows.ShadowAlertDialog.getLatestAlertDialog()
            assertTrue(sheet.isShowing)
            val detail = nativeViews(sheet.window!!.decorView).filterIsInstance<TextView>().map { it.text.toString() }
            assertTrue(detail.toString(), "9f3b2c71-4e0a-4d8b-b6a2-7c1e5d0f3a00" in detail && "invalid_signature" in detail && "Copy security event ID" in detail)
            assertTrue(detail.any { it.startsWith("Verification failed.") })
            sheet.dismiss()
            settle()
            entry().performClick()
            assertFalse("Signature not verified" in shown())
            controller.pause().stop().destroy()
        } finally {
            app.finishForTests()
        }
    }
}
