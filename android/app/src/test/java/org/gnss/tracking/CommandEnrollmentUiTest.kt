package org.gnss.tracking

import android.app.AlertDialog
import android.graphics.Bitmap
import android.graphics.Canvas
import android.os.Looper
import android.view.View
import android.view.ViewGroup
import android.widget.Button
import android.widget.EditText
import android.widget.TextView
import androidx.test.core.app.ApplicationProvider
import java.io.File
import kotlinx.coroutines.*
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowAlertDialog

/**
 * Real Room/native views; contact fixtures are presentation evidence, not authenticated traffic.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], application = TrackingApp::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class CommandEnrollmentUiTest {
    @Test
    fun olderCommandDoesNotFallBackToManualProvisioning() = runBlocking {
        val requests = mutableListOf<String>()
        val client = PairingClient { _, path, body ->
            requests += path
            assertNull(body)
            Response(404, "", null, false)
        }
        try {
            client.begin(Installation(endpoint = "http://192.168.1.10:8080"), "RK7M4H2Q") {
                fail("An unsupported Command cannot reach approval")
            }
            fail("An unsupported Command cannot begin pairing")
        } catch (error: PairingProblem) {
            assertEquals("This Command version does not support pairing codes.", error.message)
        }
        assertEquals(listOf("/api/v1/pair"), requests)
    }

    private suspend fun settle() {
        repeat(15) {
            shadowOf(Looper.getMainLooper()).idle()
            delay(15)
        }
    }

    private fun capture(
        root: ViewGroup,
        activity: MainActivity,
        width: Int,
        height: Int,
        label: String,
    ) {
        val density = activity.resources.displayMetrics.density
        root.measure(
            View.MeasureSpec.makeMeasureSpec((width * density).toInt(), View.MeasureSpec.EXACTLY),
            View.MeasureSpec.makeMeasureSpec((height * density).toInt(), View.MeasureSpec.EXACTLY),
        )
        root.layout(0, 0, root.measuredWidth, root.measuredHeight)
        nativeViews(root)
            .filterIsInstance<TextView>()
            .filter { it.isShown && it.width > 0 }
            .forEach {
                assertTrue(
                    "Text fits: ${it.text}",
                    it.layout == null || it.layout.height <= it.height,
                )
            }
        System.getenv("GNSS_SCREENSHOT_DIR")?.let {
            val file = File(it, "enrollment-$label.png")
            file.parentFile!!.mkdirs()
            val image = Bitmap.createBitmap(root.width, root.height, Bitmap.Config.ARGB_8888)
            root.draw(Canvas(image))
            file.outputStream().use { stream ->
                image.compress(Bitmap.CompressFormat.PNG, 100, stream)
            }
            image.recycle()
        }
    }

    @Test
    fun enrollmentAndSixStatesPreservePublicIdentityAndNativeLayout() = runBlocking {
        val app = ApplicationProvider.getApplicationContext<TrackingApp>()
        try {
            for (night in listOf(false, true)) {
                app.getSharedPreferences("appearance", 0).edit().putBoolean("night", night).commit()
                app.repository.settings("Alpha", "Alpha", "http://192.168.1.10:8080", 10)
                app.repository.edit {
                    it.copy(
                        controlAuthority = null,
                        controlEnrollment = null,
                        controlDisabled = false,
                    )
                }
                val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
                val activity = controller.get()
                app.activityVisible = false
                val root = activity.findViewById<ViewGroup>(android.R.id.content)
                fun click(label: String) =
                    nativeViews(root)
                        .filterIsInstance<Button>()
                        .single { it.isShown && it.text == label }
                        .performClick()
                fun visible(label: String) =
                    nativeViews(root).filterIsInstance<TextView>().any {
                        // Selectable evidence values hold Spannable text; compare content.
                        it.isShown && it.text.toString() == label
                    }
                try {
                    settle()
                    openNativeScreen(activity, "Command access")
                    settle()
                    capture(root, activity, 360, 800, "$night-not-enrolled")
                    assertTrue(visible("Not enrolled"))
                    val input =
                        nativeViews(root).filterIsInstance<EditText>().single { it.hint == "8 characters" }
                    assertFalse(input.isSaveEnabled)
                    input.setText("invalid")
                    click("Continue")
                    assertTrue(visible("Enter the eight characters shown in Command."))
                    val authority = Protocol.newId()
                    val enrollment = Protocol.newId()
                    val phone = app.repository.state().deviceId
                    var authorized = false
                    activity.showPairingAuthorization("Survey laptop", false) { authorized = true }
                    val review = ShadowAlertDialog.getLatestAlertDialog()
                    assertEquals("Authorize Survey laptop?", shadowOf(review).title.toString())
                    assertFalse(review.findViewById<TextView>(android.R.id.message).text.contains(phone))
                    review.getButton(AlertDialog.BUTTON_NEGATIVE).performClick()
                    assertFalse(authorized)
                    activity.showPairingAuthorization("Survey laptop", false) { authorized = true }
                    val interruptedReview = ShadowAlertDialog.getLatestAlertDialog()
                    controller.pause()
                    controller.resume()
                    interruptedReview.getButton(AlertDialog.BUTTON_POSITIVE).performClick()
                    settle()
                    assertFalse(authorized)
                    assertNull(app.repository.state().controlEnrollment)
                    assertTrue(visible("Pairing code"))
                    assertFalse(visible("Compare this phone ID"))
                    // Contact state is shown on Manage access & trust (removed from Command access).
                    openNativeScreen(activity, "Manage Command access")
                    settle()
                    for ((index, label) in
                        listOf(
                                "Credential enrolled",
                                "Contact verified",
                                "Contact unavailable",
                                "Authentication failed",
                                "Disabled on this phone",
                            )
                            .withIndex()) {
                        val generation = 100L + index
                        val contact =
                            when (index) {
                                1 ->
                                    AuthenticatedContact(
                                        generation,
                                        authority,
                                        enrollment,
                                        SystemClock.wallMillis(),
                                        SystemClock.elapsedMillis(),
                                    )
                                2 ->
                                    AuthenticatedContact(
                                        generation,
                                        authority,
                                        enrollment,
                                        SystemClock.wallMillis() - 31000,
                                        SystemClock.elapsedMillis() - 31000,
                                    )
                                3 ->
                                    AuthenticatedContact(
                                        generation,
                                        authority,
                                        enrollment,
                                        failure = ContactFailure.AUTHENTICATION,
                                    )
                                else -> null
                            }
                        CommandControl::class
                            .java
                            .getDeclaredField("contact")
                            .apply { isAccessible = true }
                            .set(app.commandControl, contact)
                        app.repository.edit {
                            it.copy(
                                controlAuthority = authority,
                                controlEnrollment = enrollment,
                                endpointGeneration = generation,
                                controlDisabled = index == 4,
                                controlLastSuccess = null,
                                controlLastGeneration = null,
                            )
                        }
                        settle()
                        assertTrue("Contact state $label", visible(label))
                        capture(root, activity, 360, 800, "$night-state-$index")
                        if (index == 1) {
                            controller.pause()
                            org.robolectric.shadows.ShadowSystemClock.advanceBy(
                                java.time.Duration.ofSeconds(31)
                            )
                            controller.resume()
                            settle()
                            assertTrue(visible("Contact unavailable"))
                        }
                    }
                    openNativeScreen(activity, "Manage Command access")
                    settle()
                    // v3: the authorized Command ID is shown as selectable text on Command access.
                    assertTrue(nativeViews(root).filterIsInstance<TextView>().any { it.isShown && it.text.toString().contains(authority) })
                    capture(root, activity, 360, 800, "$night-identity")
                    assertFalse(app.operational.value.tracking)
                } finally {
                    controller.pause().stop().destroy()
                }
            }
        } finally {
            app.finishForTests()
        }
    }

    /** Invalid short codes keep actionable feedback and focus at the field. */
    @Test
    fun pairingInputShowsInlineFeedbackAndEnforcesEightCharacters() = runBlocking {
        val app = ApplicationProvider.getApplicationContext<TrackingApp>()
        app.repository.settings("Alpha", "Alpha", "http://192.168.1.10:8080", 10)
        app.repository.edit { it.copy(controlAuthority = null, controlEnrollment = null, controlDisabled = false) }
        val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
        val activity = controller.get()
        app.activityVisible = false
        val root = activity.findViewById<ViewGroup>(android.R.id.content)
        try {
            settle()
            openNativeScreen(activity, "Command access")
            settle()
            val density = activity.resources.displayMetrics.density
            fun layout() {
                root.measure(
                    View.MeasureSpec.makeMeasureSpec((360 * density).toInt(), View.MeasureSpec.EXACTLY),
                    View.MeasureSpec.makeMeasureSpec((800 * density).toInt(), View.MeasureSpec.EXACTLY),
                )
                root.layout(0, 0, root.measuredWidth, root.measuredHeight)
            }
            fun button(label: String) = nativeViews(root).filterIsInstance<Button>().single { it.isShown && it.text == label }
            val input = nativeViews(root).filterIsInstance<EditText>().single { it.hint == "8 characters" }
            fun shownError() = nativeViews(root).filterIsInstance<TextView>().filter {
                it !is Button && it !is EditText && it.isShown && it.text.isNotEmpty() &&
                    it.currentTextColor == activity.getColor(R.color.danger) && it.text.toString() != "Emergency SOS" &&
                    !it.text.startsWith("Hold")
            }
            val message = "Enter the eight characters shown in Command."
            for (value in listOf("", "AB01", "AAAAAAA", "OOOOOOOO", "LLLLLLLL", "12345678")) {
                input.setText(value)
                repeat(2) {
                    button("Continue").performClick()
                    settle()
                    layout()
                    val error = shownError().single()
                    assertEquals(message, error.text.toString())
                    assertTrue(error.height > 0)
                    assertTrue(error.getGlobalVisibleRect(android.graphics.Rect()))
                    assertTrue(input.hasFocus())
                    assertEquals(value, input.text.toString())
                    assertNull(app.repository.state().controlEnrollment)
                }
            }
            assertTrue(PairingClient.validCode("rk7m4h2q"))
            assertFalse(input.isSaveEnabled)
            input.setText("RK7M4H2Q-extra")
            assertEquals("RK7M4H2Q", input.text.toString())
            assertFalse(nativeViews(root).filterIsInstance<Button>().any { it.isShown && it.text == "Copy phone ID" })
        } finally {
            controller.pause().stop().destroy()
            app.finishForTests()
        }
    }

    @Test
    fun credentialNormalizationKeepsTheCanonicalWireFormat() {
        val phone = "48535e1c-4c24-4f06-ab8b-4c89c2ff3a8a"
        val a = "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa"
        val e = "bbbbbbbb-2222-4222-8222-bbbbbbbbbbbb"
        val k = "0123456789abcdef".repeat(4)
        val good = "gnss1:$a:$phone:$e:$k"
        assertEquals(good, ControlCrypto.normalizeCredential(" ${good.uppercase().chunked(5).joinToString("\n")} \u200D"))
        val valid = ControlCrypto.checkCredential(good.uppercase(), phone) as ControlCrypto.CredentialCheck.Valid
        assertEquals(ControlCredential(a, phone, e, k), valid.credential)
        assertEquals(ControlCredential(a, phone, e, k), ControlCrypto.parseCredential(" $good\n"))
        // Never shortened: a 63- or 65-hex secret is rejected.
        assertTrue(ControlCrypto.checkCredential(good.dropLast(1), phone) is ControlCrypto.CredentialCheck.Invalid)
        assertTrue(ControlCrypto.checkCredential(good + "0", phone) is ControlCrypto.CredentialCheck.Invalid)
    }

    @Test
    fun enrollmentLayoutsScrollAndKeepPrivateDraftFocusAtLargeText() = runBlocking {
        val app = ApplicationProvider.getApplicationContext<TrackingApp>()
        try {
            app.repository.state()
            for (night in listOf(false, true)) for ((width, height) in
                listOf(390 to 800, 800 to 390)) {
                app.getSharedPreferences("appearance", 0).edit().putBoolean("night", night).commit()
                org.robolectric.RuntimeEnvironment.setQualifiers(
                    "w${width}dp-h${height}dp-${if(width>height) "land" else "port"}"
                )
                @Suppress("DEPRECATION")
                app.resources.updateConfiguration(
                    android.content.res.Configuration(app.resources.configuration).apply {
                        fontScale = 2f
                    },
                    app.resources.displayMetrics,
                )
                val controller = Robolectric.buildActivity(MainActivity::class.java).setup()
                try {
                    settle()
                    openNativeScreen(controller.get(), "Command access")
                    settle()
                    fun root() = controller.get().findViewById<ViewGroup>(android.R.id.content)
                    val field =
                        nativeViews(root()).filterIsInstance<EditText>().single {
                            it.hint == "8 characters"
                        }
                    field.setText("draft")
                    field.requestFocus()
                    field.setSelection(3)
                    app.operational.value = Operational(health = Health(wifi_connected = true))
                    settle()
                    assertTrue(field.hasFocus())
                    assertEquals(3, field.selectionStart)
                    capture(
                        root(),
                        controller.get(),
                        width,
                        height,
                        "$night-${width}x$height-large",
                    )
                    controller.recreate()
                    settle()
                    val restored =
                        nativeViews(root()).filterIsInstance<EditText>().single {
                            it.hint == "8 characters"
                        }
                    assertTrue(restored.isShown)
                    assertEquals("", restored.text.toString())
                    val scroll =
                        nativeViews(root()).filterIsInstance<android.widget.ScrollView>().first()
                    capture(
                        root(),
                        controller.get(),
                        width,
                        height,
                        "$night-${width}x$height-recreated",
                    )
                    assertTrue(scroll.height > 0 && scroll.height <= root().height)
                } finally {
                    controller.pause().stop().destroy()
                }
            }
        } finally {
            app.finishForTests()
        }
    }
}
