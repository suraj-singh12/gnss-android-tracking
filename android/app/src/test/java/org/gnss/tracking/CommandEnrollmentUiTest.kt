package org.gnss.tracking

import android.app.AlertDialog
import android.content.ClipboardManager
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
                        nativeViews(root).filterIsInstance<EditText>().single {
                            it.hint == "Paste Command credential"
                        }
                    assertFalse(input.isSaveEnabled)
                    input.setText("invalid")
                    click("Review & authorize")
                    assertTrue(visible("This is not a Command credential. Command credentials start with gnss1:"))
                    val authority = Protocol.newId()
                    val enrollment = Protocol.newId()
                    val phone = app.repository.state().deviceId
                    input.setText(
                        "gnss1:$authority:${Protocol.newId()}:$enrollment:${"01".repeat(32)}"
                    )
                    click("Review & authorize")
                    assertNull(app.repository.state().controlEnrollment)
                    assertTrue(visible("This credential is for a different phone. In Phone controls, enroll the phone whose ID starts with ${phone.take(8)}."))
                    input.setText("gnss1:$authority:$phone:$enrollment:${"01".repeat(32)}")
                    click("Review & authorize")
                    assertEquals("", input.text.toString())
                    val review = ShadowAlertDialog.getLatestAlertDialog()
                    assertEquals("Authorize Command?", shadowOf(review).title.toString())
                    assertTrue(
                        review.findViewById<TextView>(android.R.id.message).text.contains(authority)
                    )
                    review.getButton(AlertDialog.BUTTON_NEGATIVE).performClick()
                    assertNull(app.repository.state().controlEnrollment)
                    input.setText("gnss1:$authority:$phone:$enrollment:${"01".repeat(32)}")
                    click("Review & authorize")
                    val interruptedReview = ShadowAlertDialog.getLatestAlertDialog()
                    controller.pause()
                    controller.resume()
                    interruptedReview.getButton(AlertDialog.BUTTON_POSITIVE).performClick()
                    settle()
                    assertNull(app.repository.state().controlEnrollment)
                    assertTrue(
                        nativeViews(root).filterIsInstance<TextView>().any {
                            it.text.toString().startsWith("Authorization review expired")
                        }
                    )

                    // v3: Command-side enrollment steps are inline while not enrolled.
                    assertTrue(visible("On the Command computer"))
                    assertTrue(visible("Paste the private credential"))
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

    /** #89: every Review & authorize tap produces visible, specific feedback under the field. */
    @Test
    fun reviewAndAuthorizeAlwaysShowsSpecificInlineFeedbackAndPasteNormalizes() = runBlocking {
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
            val input = nativeViews(root).filterIsInstance<EditText>().single { it.hint == "Paste Command credential" }
            fun shownError() = nativeViews(root).filterIsInstance<TextView>().filter {
                it !is Button && it !is EditText && it.isShown && it.text.isNotEmpty() &&
                    it.currentTextColor == activity.getColor(R.color.danger) && it.text.toString() != "Emergency SOS" &&
                    !it.text.startsWith("Hold")
            }
            val phone = app.repository.state().deviceId
            val authority = "aaaaaaaa-1111-4111-8111-aaaaaaaaaaaa"
            val enrollment = "bbbbbbbb-2222-4222-8222-bbbbbbbbbbbb"
            val key = "0123456789abcdef".repeat(4)
            val good = "gnss1:$authority:$phone:$enrollment:$key"
            val cases = listOf(
                "" to "Paste the private credential from Phone controls first.",
                "   \n " to "Paste the private credential from Phone controls first.",
                "hello" to "This is not a Command credential. Command credentials start with gnss1:",
                "gnss1:$authority:$phone:$enrollment:${key.dropLast(1)}z" to
                    "The credential contains characters Command never issues. Copy it again from Phone controls.",
                good.dropLast(10) to "The credential is incomplete. Copy the whole credential again from Phone controls.",
                "gnss1:$authority:$phone" to "The credential is incomplete. Copy the whole credential again from Phone controls.",
                "$good:abcd" to "The credential is damaged or has extra text. Copy it again from Phone controls.",
                "${good}00" to "The credential is damaged or has extra text. Copy it again from Phone controls.",
                "gnss1:$authority:cccccccc-3333-4333-8333-cccccccccccc:$enrollment:$key" to
                    "This credential is for a different phone. In Phone controls, enroll the phone whose ID starts with ${phone.take(8)}.",
            )
            for ((value, message) in cases) {
                input.setText(value)
                button("Review & authorize").performClick()
                settle()
                layout()
                val errors = shownError()
                assertEquals("feedback for '$value'", listOf(message), errors.map { it.text.toString() })
                val error = errors.single()
                // The regression: the label must have real height and sit on screen, not 0 px.
                assertTrue("error has height for '$value'", error.height > 0)
                assertTrue("error laid out on screen", error.getGlobalVisibleRect(android.graphics.Rect()))
                assertTrue(input.hasFocus())
                assertNull(app.repository.state().controlEnrollment)
                // Draft text is kept (not cleared) so the user can fix it; the secret is not echoed.
                assertEquals(value, input.text.toString())
                assertFalse(error.text.contains(key))
                // A repeated tap keeps the message visible.
                button("Review & authorize").performClick()
                settle(); layout()
                assertEquals(listOf(message), shownError().map { it.text.toString() })
            }
            // Editing clears the stale message.
            input.setText("g")
            settle(); layout()
            assertTrue(shownError().isEmpty())

            // Paste: explicit tap reads the clipboard; spaces/newlines/zero-width/upper-case are normalized.
            val clipboard = activity.getSystemService(ClipboardManager::class.java)
            clipboard.setPrimaryClip(android.content.ClipData.newPlainText("x", ""))
            input.setText("")
            button("Paste").performClick()
            settle(); layout()
            assertEquals(listOf("The clipboard is empty. Copy the credential in Phone controls first."), shownError().map { it.text.toString() })
            val messy = "  GNSS1:${authority.uppercase()}:$phone:\n$enrollment:\r\n${key.uppercase().chunked(8).joinToString(" ")}\u200B\u00A0\n"
            clipboard.setPrimaryClip(android.content.ClipData.newPlainText("x", messy))
            button("Paste").performClick()
            settle(); layout()
            assertEquals(good, input.text.toString())
            assertTrue(shownError().isEmpty())
            // The clipboard is not silently cleared or rewritten.
            assertEquals(messy, clipboard.primaryClip!!.getItemAt(0).text.toString())
            val preview = nativeViews(root).filterIsInstance<TextView>().single { it.isShown && it.text.startsWith("Ready to review") }
            assertFalse(preview.text.contains(key))
            assertTrue(preview.text.contains("for this phone"))
            assertFalse(input.isSaveEnabled)
            // Typed with spaces is also accepted and noted.
            input.setText(messy)
            settle()
            assertTrue(nativeViews(root).filterIsInstance<TextView>().any { it.isShown && it.text.endsWith("spaces and line breaks ignored") })
            button("Review & authorize").performClick()
            settle()
            val review = ShadowAlertDialog.getLatestAlertDialog()
            assertTrue(review.isShowing)
            assertEquals("Authorize Command?", shadowOf(review).title.toString())
            assertTrue(review.findViewById<TextView>(android.R.id.message).text.contains(authority))
            assertEquals("", input.text.toString())
            // Keystore sealing is unchanged and not available under Robolectric; Cancel keeps
            // the phone unenrolled and the canonical secret only in the dismissed review.
            review.getButton(AlertDialog.BUTTON_NEGATIVE).performClick()
            settle()
            assertNull(app.repository.state().controlEnrollment)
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
                listOf(360 to 800, 800 to 360)) {
                app.getSharedPreferences("appearance", 0).edit().putBoolean("night", night).commit()
                org.robolectric.RuntimeEnvironment.setQualifiers(
                    "w${width}dp-h${height}dp-${if(width>height) "land" else "port"}"
                )
                @Suppress("DEPRECATION")
                app.resources.updateConfiguration(
                    android.content.res.Configuration(app.resources.configuration).apply {
                        fontScale = 1.5f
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
                            it.hint == "Paste Command credential"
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
                            it.hint == "Paste Command credential"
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
