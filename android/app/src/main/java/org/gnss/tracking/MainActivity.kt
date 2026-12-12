package org.gnss.tracking

import android.Manifest
import android.app.*
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.provider.Settings
import android.view.KeyEvent
import android.view.View
import android.view.ViewGroup
import android.view.WindowInsets
import android.widget.*
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.update

private const val SOS_TRACKING_CARD_MILLIS = 30 * 60_000L

class MainActivity : Activity() {
    private val app
        get() = application as TrackingApp

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private lateinit var partyId: EditText
    private lateinit var partyName: EditText
    private lateinit var endpoint: EditText
    private lateinit var interval: EditText
    private var v46PartyInterval: EditText? = null
    private var v46IntervalPicker: Spinner? = null
    private var restoredCustomInterval = false
    private var restoredPartyCustomInterval = false
    private var v46PartyIntervalPicker: RadioGroup? = null
    private var renderPolicyInEffect: (() -> Unit)? = null
    private var accessLastVerified: TextView? = null
    private var accessPreviousVerified: TextView? = null
    private var renderReadiness: (() -> Unit)? = null
    private var physicalResults: View? = null
    private val routeScrolls = mutableMapOf<String, Int>()
    private var mainScroll: ScrollView? = null
    private lateinit var exportStatus: TextView
    private lateinit var physicalButtonPanel: LinearLayout
    private lateinit var physicalButtonSummary: TextView
    private lateinit var physicalButtonEvents: TextView
    private lateinit var physicalButtonStatus: TextView
    private lateinit var physicalButtonStart: Button
    private lateinit var physicalButtonStop: Button
    private lateinit var physicalButtonClear: Button
    private var physicalButtonDetails: TextView? = null
    private var physicalButtonRefresh: Job? = null
    private lateinit var sosStatus: TextView
    private lateinit var sosDetails: TextView
    private lateinit var sosHistoryPage: LinearLayout
    private lateinit var sosDetailPage: LinearLayout
    private var sosRows = emptyList<Outbound>()
    private var sosPage = 0
    private var selectedSos: String? = null
    private var renderedSosEvidence: List<Any?>? = null
    /** #87: SOS event ID → operator acknowledgement time proven by an applied Command notice. */
    private var sosAcknowledgements: Map<String, String> = emptyMap()
    private lateinit var emergencyDock: LinearLayout
    private lateinit var sosHold: SosHoldGesture
    private lateinit var keyOption: CheckBox
    private val volumePattern = TripleVolumeUp { count ->
        app.recorder.sos(
            DiagnosticEvent.SOS_KEY_EVALUATED,
            SosEvidence(trigger = SosTrigger.VOLUME_UP, count = count),
        )
    }
    private lateinit var trackingSummary: TextView
    private lateinit var trackingError: TextView
    private lateinit var gnssSummary: TextView
    private lateinit var commandSummary: TextView
    private lateinit var historySummary: TextView
    private lateinit var historyProgressLabel: TextView
    private lateinit var historyProgressBar: ProgressBar
    private var currentQueueCounts: QueueCounts? = null
    private var historyProgressStartDelivered: Long? = null
    private lateinit var batterySummary: TextView
    private lateinit var cancelStartButton: Button
    private var v46Layout = false
    private var v46Refresh: (() -> Unit)? = null
    private var v3Segment: ((String) -> Unit)? = null
    private var diagnosticsSegment = "Health"
    private var diagnosticsActivity = "All"
    private var v46Records: List<CommandRecord> = emptyList()
    private var v46Header: ((String) -> Unit)? = null
    private val v46Outcomes = linkedSetOf("applied", "unknown")
    // v3 Activity: one search and outcome filter across instructions, alerts and SOS.
    private val activityOutcomes = linkedSetOf("applied", "unknown", "rejected")
    private var activityQuery = ""
    private var refreshActivity: (() -> Unit)? = null
    private var sosAll = emptyList<Outbound>()
    private var recordSheet: AlertDialog? = null
    private var recordSheetPage: LinearLayout? = null
    private var destination = "Tracking"
    private var route = "Tracking"
    private val routeParents = linkedMapOf<String, String>()
    private var navigateTo: ((String) -> Unit)? = null
    private var headerThemeToggle: View? = null
    private var selectedInstruction: String? = null
    private lateinit var identityName: TextView
    private lateinit var identityMeta: TextView
    private lateinit var identityBadge: TextView
    private lateinit var pendingMetric: TextView
    private lateinit var deliveredMetric: TextView
    private lateinit var lastAckLabel: TextView
    private lateinit var fixAccuracy: TextView
    private lateinit var fixAge: TextView
    private lateinit var partySummary: TextView
    private lateinit var connectionSummary: TextView
    private lateinit var partyAck: TextView
    private lateinit var partyAuthenticated: TextView
    private var renderedAlerts: List<CommandRecord>? = null
    private lateinit var policyLocal: TextView
    private lateinit var policyApplied: TextView
    private lateinit var policyRequested: TextView
    private lateinit var pendingDetail: TextView
    private lateinit var deliveredDetail: TextView
    private lateinit var unresolvedDetail: TextView
    private lateinit var ackDetail: TextView
    private lateinit var locationReadiness: TextView
    private lateinit var notificationReadiness: TextView
    private lateinit var batteryReadiness: TextView
    private lateinit var serviceReadiness: TextView
    private lateinit var changeCurrent: TextView
    private lateinit var status: TextView
    private lateinit var diagnosticsSummary: TextView
    private lateinit var settingsFeedback: TextView
    private lateinit var commandTrust: TextView
    private lateinit var commandTrustEvidence: TextView
    private var enrollmentSecret: ControlCredential? = null
    private var enrollmentInput: EditText? = null
    private var refreshCommandAccess: (() -> Unit)? = null
    private var renderAccessEvidence: ((List<CommandRecord>) -> Unit)? = null
    private var contactExpiry: kotlinx.coroutines.Job? = null
    private lateinit var reportingPolicy: TextView
    private lateinit var reportingDetails: TextView
    private lateinit var healthHeadline: TextView
    private val healthRows = linkedMapOf<String, HealthRow>()
    private lateinit var diagnosticTrust: TextView
    private lateinit var phoneAlertSummary: TextView
    private lateinit var phoneAlertList: LinearLayout
    private lateinit var trackingContext: TextView
    private var savedInstallation: Installation? = null
    private val sectionBodies = linkedMapOf<String, LinearLayout>()
    private var draftState: Bundle? = null
    private var settingsDraftLoaded = false
    private lateinit var instructionFilter: EditText
    private var instructionPage = 0
    private var refreshConsole: (() -> Unit)? = null
    private var renderSaveBarsHook: (() -> Unit)? = null
    private var sosCardExpiry = Runnable {}
    private val sosCardTimer = Handler(Looper.getMainLooper())
    private var refreshTrust: (() -> Unit)? = null
    private val consoleFilters = linkedMapOf<String, Spinner>()
    private var consumedNotificationAction = false
    private var initialized = false
    private lateinit var syncNowButton: Button
    private lateinit var trackingActions: LinearLayout
    private lateinit var trackingAlerts: LinearLayout
    private var activePhoneAlerts = false
    private var showTracking: (() -> Unit)? = null
    private lateinit var startButton: Button
    private lateinit var readiness: TextView
    private lateinit var locationAction: Button
    private lateinit var gpsAction: Button
    private lateinit var notificationAction: Button
    private lateinit var saverAction: Button
    private lateinit var backgroundAction: Button
    private val preflight by lazy { FieldPreflight(this) }
    private var pendingStart = false
    private var savingStart = false
    private var startSave: Job? = null
    private var permissionInFlight: Int? = null
    private var askedLocation = false
    private var askedNotifications = false
    private var resumed = false
    private var visible = false
    private val trackingIntent by lazy { Intent(this, TrackingService::class.java) }

    private fun dp(value: Int) = (value * resources.displayMetrics.density).toInt()

    private fun TextView.updateText(value: String) {
        if (!android.text.TextUtils.equals(text, value)) text = value
    }

    /** Legacy call sites share the design-system secondary action. */
    private fun styleSecondary(button: Button) = NativeUi(this).style(button)

    // Shown dialogs, so a successful SOS can return to Tracking without leaving one open (#91).
    private val shownDialogs = mutableListOf<AlertDialog>()

    private fun AlertDialog.Builder.showRefined(): AlertDialog = show().also {
        NativeUi(this@MainActivity).dialog(it)
        shownDialogs.removeAll { dialog -> !dialog.isShowing }
        shownDialogs.add(it)
    }

    /** Legacy start-aligned text action, rendered with the shared quiet action style. */
    private fun styleQuiet(button: Button) {
        NativeUi(this).quiet(button)
        button.gravity = android.view.Gravity.START or android.view.Gravity.CENTER_VERTICAL
    }

    override fun attachBaseContext(newBase: android.content.Context) {
        val night = Appearance.isNight(newBase)
        val appearanceConfiguration =
            android.content.res.Configuration(newBase.resources.configuration)
        appearanceConfiguration.uiMode =
            (appearanceConfiguration.uiMode and
                android.content.res.Configuration.UI_MODE_NIGHT_MASK.inv()) or
                if (night) android.content.res.Configuration.UI_MODE_NIGHT_YES
                else android.content.res.Configuration.UI_MODE_NIGHT_NO
        super.attachBaseContext(newBase.createConfigurationContext(appearanceConfiguration))
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        val night =
            (resources.configuration.uiMode and android.content.res.Configuration.UI_MODE_NIGHT_MASK) ==
                android.content.res.Configuration.UI_MODE_NIGHT_YES
        setTheme(if (night) R.style.AppThemeNight else R.style.AppTheme)
        super.onCreate(savedInstanceState)
        consumedNotificationAction =
            savedInstanceState?.getBoolean("consumedNotificationAction") ?: false
        if (
            consumedNotificationAction &&
                intent.action in listOf(TrackingNotification.SYNC, TrackingNotification.STOP)
        )
            setIntent(Intent(intent).setAction(null))
        savedInstanceState?.getStringArrayList("v46Outcomes")?.let {
            v46Outcomes.clear()
            v46Outcomes.addAll(it)
        }
        savedInstanceState?.getStringArrayList("activityOutcomes")?.let {
            activityOutcomes.clear()
            activityOutcomes.addAll(it)
        }
        activityQuery = savedInstanceState?.getString("activityQuery") ?: ""
        diagnosticsSegment = savedInstanceState?.getString("diagnosticsSegment") ?: diagnosticsSegment
        diagnosticsActivity = savedInstanceState?.getString("diagnosticsActivity") ?: diagnosticsActivity
        restoredCustomInterval = savedInstanceState?.getBoolean("customIntervalChoice") ?: false
        restoredPartyCustomInterval = savedInstanceState?.getBoolean("partyCustomIntervalChoice") ?: false
        draftState = savedInstanceState?.getBundle("settingsDraft")
        selectedSos = savedInstanceState?.getString("selectedSos")
        sosPage = savedInstanceState?.getInt("sosPage") ?: 0
        instructionPage = savedInstanceState?.getInt("instructionPage") ?: 0
        pendingStart = savedInstanceState?.getBoolean("pendingStart") ?: false
        askedLocation = savedInstanceState?.getBoolean("askedLocation") ?: false
        askedNotifications = savedInstanceState?.getBoolean("askedNotifications") ?: false
        historyProgressStartDelivered =
            savedInstanceState
                ?.takeIf { it.containsKey("historyProgressStartDelivered") }
                ?.getLong("historyProgressStartDelivered")
        permissionInFlight = savedInstanceState?.getInt("permissionInFlight", 0)?.takeIf { it != 0 }
        if (pendingStart) app.operational.update { it.copy(starting = true) }
        if (savedInstanceState?.getBoolean("canceledSave") == true)
            app.operational.update {
                it.copy(
                    starting = false,
                    error =
                        "Start canceled while saving settings. Check settings and tap Start Tracking.",
                )
            }
        val root =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setBackgroundColor(getColor(R.color.background))
            }
        val navigation =
            LinearLayout(this).apply {
                orientation = LinearLayout.HORIZONTAL
                setPadding(dp(8), dp(4), dp(8), dp(4))
                setBackgroundColor(getColor(R.color.surface))
            }
        val pages =
            listOf("Tracking", "Settings", "Diagnostics").associateWith {
                LinearLayout(this).apply {
                    orientation = LinearLayout.VERTICAL
                    setPadding(dp(20), dp(16), dp(20), dp(24))
                }
            }
        val routes = pages.toMutableMap()
        val scroll =
            ScrollView(this).apply {
                isFillViewport = true
                mainScroll = this
            }
        val pageContainer = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        pages.values.forEach { pageContainer.addView(it) }
        scroll.addView(pageContainer)
        root.addView(scroll, LinearLayout.LayoutParams(-1, 0, 1f))
        root.addView(navigation)
        val tabButtons = mutableMapOf<String, Button>()
        fun navigate(requested: String) {
            val normalized =
                if (v46Layout)
                    when (requested) {
                        "Physical Button Test" -> "Diagnostic tools"
                        "Command trust",
                        "Manage Command access",
                        "Identity & verification details" -> "Command access"
                        "Storage health",
                        "Transfer recovery" -> "Saved data & sync"
                        "GNSS details",
                        "Command contact" -> "Diagnostics"
                        "Change trusted Command" -> "Command access"
                        "Policy details" -> "Tracking policy"
                        "Emergency controls" -> "Emergency"
                        "Edit connection" -> "Party & Command"
                        "Tracking & GNSS",
                        "Reporting interval" -> "Tracking policy"
                        "Appearance & SOS" -> "Emergency"
                        "Advanced settings",
                        "Compare this phone",
                        "Enter credential",
                        "Review authorization" -> "Command access"
                        else -> requested
                    }
                else requested
            val segment =
                if (v46Layout)
                    when (normalized) {
                        "Saved data & sync" -> "Health"
                        "Diagnostic tools" -> "Tools"
                        "Command Instructions" -> "Instructions"
                        "Phone Alerts" -> "Alerts"
                        "SOS event history" -> "SOS"
                        else -> null
                    }
                else null
            val name = (if (segment != null) "Diagnostics" else normalized).takeIf { routes.containsKey(it) } ?: "Tracking"
            if (route != name) routeScrolls[route] = scroll.scrollY
            if (name == "Instruction filters")
                v46Outcomes.addAll(listOf("applied", "unknown", "rejected"))
            if (v46Layout && route == "Diagnostics" && diagnosticsSegment == "Tools" && name != route)
                app.physicalButtonTest.activityPaused()
            if (::sosHold.isInitialized) sosHold.cancel()
            if (route != name) {
                if (name !in listOf("Enter credential", "Review authorization")) {
                    enrollmentSecret = null
                    enrollmentInput?.text?.clear()
                }
                currentFocus?.let { focused ->
                    getSystemService(android.view.inputmethod.InputMethodManager::class.java)
                        .hideSoftInputFromWindow(focused.windowToken, 0)
                    focused.clearFocus()
                }
            }
            if (name in listOf("Enter credential", "Review authorization", "Command access"))
                window.addFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)
            else window.clearFlags(android.view.WindowManager.LayoutParams.FLAG_SECURE)
            route = name
            v46Header?.invoke(name)
            var top = name
            while (routeParents.containsKey(top)) top = routeParents.getValue(top)
            destination = top
            headerThemeToggle?.visibility =
                if (v46Layout || destination == "Tracking") View.VISIBLE else View.GONE
            if (::emergencyDock.isInitialized)
                emergencyDock.visibility =
                    if (v46Layout || destination == "Tracking") View.VISIBLE else View.GONE
            if (::trackingActions.isInitialized)
                trackingActions.visibility =
                    if (destination == "Tracking") View.VISIBLE else View.GONE
            val pageHost = routes.getValue("Tracking").parent
            routes.forEach { (key, page) ->
                // Pages embedded in a Diagnostics segment stay owned by that segment.
                if (page.parent === pageHost) page.visibility = if (key == name) View.VISIBLE else View.GONE
            }
            tabButtons.forEach { (key, tab) ->
                tab.isSelected = key == destination
                tab.setTextColor(
                    if (key == destination) getColor(R.color.accent) else getColor(R.color.muted)
                )
                tab.contentDescription = "$key${if (key == destination) ", selected" else ""}"
            }
            scroll.post { scroll.scrollTo(0, routeScrolls[name] ?: 0) }
            if (destination == "Diagnostics") refreshConsole?.invoke()
            segment?.let { v3Segment?.invoke(it) }
            if (name == "Physical Button Test" || name == "Diagnostic tools")
                refreshPhysicalButtonHistory()
            refreshTrackingBanners()
        }
        navigateTo = ::navigate
        selectedInstruction = savedInstanceState?.getString("selectedInstruction")
        instructionFullExpanded = savedInstanceState?.getBoolean("instructionFullExpanded") ?: false
        showTracking = { navigate("Tracking") }
        for (name in pages.keys) {
            val tab =
                Button(this).apply {
                    text = name
                    isAllCaps = false
                    minHeight = dp(56)
                    textSize = 12f
                    minWidth = 0
                    setPadding(dp(4), dp(8), dp(4), dp(8))
                    backgroundTintList =
                        android.content.res.ColorStateList.valueOf(getColor(R.color.surface))
                    setOnClickListener { navigate(name) }
                }
            tabButtons[name] = tab
            navigation.addView(tab, LinearLayout.LayoutParams(0, -2, 1f))
        }
        setContentView(root)
        root.setOnApplyWindowInsetsListener { view, insets ->
            if (Build.VERSION.SDK_INT >= 30) {
                val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout())
                val keyboard = insets.getInsets(WindowInsets.Type.ime())
                view.setPadding(bars.left, bars.top, bars.right, maxOf(bars.bottom, keyboard.bottom))
            } else {
                @Suppress("DEPRECATION")
                view.setPadding(insets.systemWindowInsetLeft, insets.systemWindowInsetTop,
                    insets.systemWindowInsetRight, insets.systemWindowInsetBottom)
            }
            insets
        }
        var content = pages.getValue("Tracking")
        fun text(label: String, size: Float = 16f): TextView =
            TextView(this).apply {
                text = label
                textSize = size
                setTextColor(getColor(R.color.ink))
                setPadding(0, dp(12), 0, dp(4))
                content.addView(this)
            }
        fun edit(label: String, numeric: Boolean = false): EditText {
            val heading =
                text(label, 13f).apply {
                    setTextColor(getColor(R.color.muted))
                    setPadding(0, dp(8), 0, 0)
                }
            return EditText(this).apply {
                id = View.generateViewId()
                heading.labelFor = id
                setSingleLine(true)
                isEnabled = false // Wait for a saved form or an explicit restored draft.
                minHeight = dp(48)
                textSize = 16f
                inputType =
                    if (numeric) android.text.InputType.TYPE_CLASS_NUMBER
                    else android.text.InputType.TYPE_CLASS_TEXT
                content.addView(this, LinearLayout.LayoutParams(-1, -2))
            }
        }
        fun button(label: String, action: () -> Unit) =
            Button(this).apply {
                text = label
                minHeight = dp(48)
                isAllCaps = false
                if (content === pages.getValue("Tracking")) styleSecondary(this)
                else styleQuiet(this)
                setOnClickListener { action() }
                content.addView(this, LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(8) })
            }
        fun group(
            title: String,
            @Suppress("UNUSED_PARAMETER") expanded: Boolean = true,
        ): LinearLayout =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                content.addView(this)
                sectionBodies[title] = this
            }
        fun physicalButtonAction(label: String, action: () -> Unit) =
            Button(this).apply {
                text = label
                minHeight = dp(48)
                isAllCaps = false
                styleSecondary(this)
                setOnClickListener { action() }
                physicalButtonPanel.addView(
                    this,
                    LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(8) },
                )
            }
        val trackingTitle = text("GNSS Tracker", 24f)
        content.removeView(trackingTitle)
        content.addView(
            LinearLayout(this).apply {
                gravity = android.view.Gravity.CENTER_VERTICAL
                addView(trackingTitle, LinearLayout.LayoutParams(0, -2, 1f))
                addView(
                    Button(this@MainActivity).apply {
                        id = R.id.tracking_appearance
                        text = ""
                        setCompoundDrawables(NativeUi(this@MainActivity).icon(R.drawable.ic_appearance, 24), null, null, null)
                        contentDescription =
                            if (night) "Switch to Day mode" else "Switch to Night mode"
                        styleQuiet(this)
                        setPadding(dp(12), dp(12), dp(12), dp(12))
                        gravity = android.view.Gravity.CENTER
                        minHeight = dp(48)
                        minWidth = dp(48)
                        setOnClickListener {
                            Appearance.set(this@MainActivity, if (night) Appearance.DAY else Appearance.NIGHT)
                            NotificationAppearance.refresh(this@MainActivity)
                            recreate()
                        }
                    },
                    LinearLayout.LayoutParams(dp(48), -2),
                )
            },
            0,
        )
        trackingSummary = text("STOPPED", 32f)
        trackingSummary.accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        trackingError =
            text("").apply {
                setTextColor(getColor(R.color.danger))
                visibility = View.GONE
            }
        gnssSummary = text("GNSS · No fix")
        commandSummary = text("Command · Offline")
        historySummary = text("History · Loading…")
        batterySummary = text("Battery · Unavailable")
        historyProgressLabel =
            TextView(this).apply {
                text = "Saved GNSS sync · waiting for counts"
                textSize = 14f
                setTextColor(getColor(R.color.ink))
                setPadding(dp(12), dp(8), dp(12), dp(4))
            }
        historyProgressBar =
            ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply {
                max = 100
                progress = 0
                isIndeterminate = false
                contentDescription = "Saved GNSS synchronization progress"
                progressTintList =
                    android.content.res.ColorStateList.valueOf(getColor(R.color.accent))
            }
        val historyIndex = content.indexOfChild(historySummary) + 1
        content.addView(historyProgressLabel, historyIndex, LinearLayout.LayoutParams(-1, -2))
        content.addView(
            historyProgressBar,
            historyIndex + 1,
            LinearLayout.LayoutParams(-1, dp(8)).apply {
                leftMargin = dp(12)
                rightMargin = dp(12)
                bottomMargin = dp(8)
            },
        )
        sosStatus = text("SOS · No saved event", 16f)
        sosStatus.accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        val sosButton =
            button("Hold to activate SOS") {
                Toast.makeText(
                        this,
                        "Hold continuously for 1.2 seconds. Release to cancel. Accessibility: use the long-click action.",
                        Toast.LENGTH_SHORT,
                    )
                    .show()
            }
        sosButton.setTextColor(android.graphics.Color.WHITE)
        sosButton.backgroundTintList =
            android.content.res.ColorStateList.valueOf(getColor(R.color.emergency_action))
        sosButton.minHeight = dp(48)
        val holdProgress =
            HoldProgressBar(this).apply {
                contentDescription = "SOS hold progress"
                progressTintList =
                    android.content.res.ColorStateList.valueOf(getColor(R.color.danger))
            }
        sosHold =
            SosHoldGesture(
                sosButton,
                holdProgress,
                { resumed && (v46Layout || destination == "Tracking") },
            ) {
                app.activateSos(SosTrigger.SCREEN)
            }
        // Keep the deliberate emergency action reachable even with large fonts or backlog.
        content.removeView(sosStatus)
        content.removeView(sosButton)
        emergencyDock =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(dp(20), dp(8), dp(20), dp(8))
                setBackgroundColor(getColor(R.color.emergency_surface))
                sosStatus.setTextColor(getColor(R.color.danger))
                addView(sosStatus, LinearLayout.LayoutParams(-1, -2))
                addView(sosButton, LinearLayout.LayoutParams(-1, -2))
                addView(holdProgress, LinearLayout.LayoutParams(-1, dp(4)))
            }
        root.addView(emergencyDock, root.childCount - 1)
        content = pages.getValue("Settings")
        text("Settings", 24f)
        val emergencySettings = group("Emergency shortcut", false)
        content = emergencySettings
        keyOption =
            CheckBox(this).apply {
                text = getString(R.string.sos_volume_option)
                minHeight = dp(48)
                isChecked = getPreferences(MODE_PRIVATE).getBoolean("volumeSos", false)
                setOnCheckedChangeListener { _, checked ->
                    volumePattern.reset()
                    getPreferences(MODE_PRIVATE).edit().putBoolean("volumeSos", checked).apply()
                }
                content.addView(this)
            }
        text("Three presses within 1.5 s. Foreground only; unavailable when locked.")
        content = pages.getValue("Diagnostics")
        text("Diagnostics", 24f)
        healthHeadline =
            text("Checking phone…", 14f).apply { setTextColor(getColor(R.color.muted)) }
        val healthPanel =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                background =
                    android.graphics.drawable.GradientDrawable().apply {
                        setColor(getColor(R.color.surface))
                        cornerRadius = dp(12).toFloat()
                    }
            }
        content.addView(healthPanel, LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(12) })
        for ((name, icon) in
            listOf(
                "GNSS" to android.R.drawable.ic_menu_mylocation,
                "Storage" to android.R.drawable.ic_menu_save,
                "Command" to android.R.drawable.ic_menu_send,
                "Sync" to android.R.drawable.stat_notify_sync,
                "SOS" to android.R.drawable.ic_dialog_alert,
                "Device space" to android.R.drawable.ic_menu_manage,
                "Remote control" to android.R.drawable.ic_lock_lock,
            )) {
            healthRows[name] = HealthRow(this, name, icon).also { healthPanel.addView(it) }
        }
        content = group("Health details", false)
        diagnosticsSummary = text("Loading…", 14f)
        diagnosticTrust = text("", 14f)
        content = pages.getValue("Diagnostics")
        content = group("Phone Alerts", false)
        phoneAlertSummary = text("Loading…", 14f)
        phoneAlertList =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                content.addView(this)
            }
        button("Notification settings") {
            openSettings(
                Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
            )
        }
        content = pages.getValue("Diagnostics")
        content = group("SOS event details", false)
        sosDetails = text("No saved SOS event")
        content = pages.getValue("Tracking")
        scope.launch {
            combine(
                    app.repository.dao.observeSos(),
                    app.repository.dao.observeSosAcknowledgements(),
                    app.sosNotice,
                    app.operational,
                    app.repository.dao.observeState(),
                ) { rows, notices, notice, op, installation ->
                    val pending = rows.count { it.deliveredAt == null }
                    val relevant = rows.firstOrNull { it.deliveredAt == null } ?: rows.firstOrNull()
                    val acknowledgements = SosAcknowledgement.byEvent(notices)
                    sosAcknowledgements = acknowledgements
                    val enrolled = SosAcknowledgement.enrolled(installation)
                    // Received by Command (transport ACK) is never shown as a human
                    // acknowledgement; only an applied Command notice proves one (#87).
                    sosStatus.text =
                        when {
                            relevant == null -> "Hold 1.2 s · Release to cancel"
                            pending > 0 -> "SOS pending · $pending awaiting receipt"
                            else ->
                                SosAcknowledgement.dockStatus(
                                    SosAcknowledgement.step(
                                        true,
                                        acknowledgements[relevant.messageId],
                                        enrolled,
                                    )
                                )
                        }
                    // A latest save failure or debounce result must not be hidden
                    // merely because an older SOS is still queued or received.
                    val currentNotice =
                        when {
                            notice?.startsWith("SOS NOT SAVED") == true ->
                                "SOS NOT SAVED · Retry / seek help"
                            notice?.startsWith("SOS trigger detected") == true ->
                                "Saving SOS on phone…"
                            notice?.startsWith("Repeated trigger ignored") == true ->
                                "Repeat ignored · Existing SOS retained"
                            notice?.startsWith("Cannot restore saved SOS") == true ->
                                "SOS recovery failed · Check storage"
                            notice?.startsWith("Saved delivery unavailable") == true ->
                                "Delivery unavailable · Check storage"
                            else -> null
                        }
                    if (currentNotice != null) sosStatus.text = currentNotice
                    // When a notice replaces the dock caption, an earlier saved SOS that is still
                    // awaiting Command receipt stays visible on Tracking. Otherwise the dock
                    // caption already says it; no duplicate line.
                    if (v46Layout) {
                        trackingContext.text =
                            if (currentNotice != null && pending > 0)
                                "SOS pending · $pending awaiting Command receipt"
                            else ""
                        refreshTrackingBanners()
                    }
                    sosStatus.contentDescription =
                        listOfNotNull(
                                notice,
                                sosStatus.text.toString(),
                                "$pending awaiting Command receipt",
                            )
                            .joinToString(". ")
                    renderSosHistory(rows)
                    sosDetails.text = buildString {
                        notice?.let { appendLine(it) }
                        if (rows.isEmpty()) appendLine("SOS: no saved event")
                        for (row in rows.take(5)) {
                            val m = Protocol.decodeMessage(row.json)
                            appendLine(
                                "SOS ${sosReference(row.messageId)} • ${m.sos!!.triggered_at}"
                            )
                            appendLine(
                                (if (row.deliveredAt != null) "SOS Received · "
                                else "SOS Pending · ") +
                                    row.sosDescription(
                                        op.health.wifi_connected,
                                        app.activityVisible || op.tracking,
                                    )
                            )
                            val acknowledgedAt = acknowledgements[row.messageId]
                            appendLine(
                                "Operator acknowledgement: " +
                                    SosAcknowledgement.stepDetail(
                                        SosAcknowledgement.step(
                                            row.deliveredAt != null,
                                            acknowledgedAt,
                                            enrolled,
                                        ),
                                        acknowledgedAt,
                                    )
                            )
                        }
                        if (rows.size > 5)
                            appendLine("${rows.size} SOS events retained; latest five shown")
                        append(
                            "Command receipt is not an operator acknowledgement; only Command reports one."
                        )
                    }
                }
                .catch { sosStatus.text = getString(R.string.sos_read_failed) }
                .collect {}
        }
        content = pages.getValue("Diagnostics")
        content = group("Advanced technical evidence", false)
        status = text("Loading saved settings…")
        content = pages.getValue("Tracking")
        val phoneAlertActions =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                visibility = View.GONE
                val pad = NativeUi(this@MainActivity).px(R.dimen.space_md)
                setPadding(pad, pad, pad, pad)
                background = NativeUi(this@MainActivity).surface(R.color.emergency_surface)
            }
        trackingAlerts = phoneAlertActions
        content.addView(phoneAlertActions)
        scope.launch {
            var lastActive: List<CommandRecord>? = null
            app.repository.dao.observeCommands().collect { rows ->
                val active =
                    rows.filter {
                        it.trusted &&
                            it.operation == "alert" &&
                            it.state in listOf("output_attempted", "alert_blocked", "unknown")
                    }
                if (lastActive == active) return@collect
                lastActive = active
                phoneAlertActions.removeAllViews()
                activePhoneAlerts = active.isNotEmpty()
                val alertUi = NativeUi(this@MainActivity)
                for (row in active) {
                    val spec =
                        runCatching { PhoneAlertSpec.parse(Protocol.parse(row.requested)) }
                            .getOrNull()
                    val heading = if (spec?.mode == "urgent") "Urgent alert" else "Command alert"
                    val state =
                        if (row.state == "unknown") " · Output unconfirmed"
                        else if (row.state == "alert_blocked") " · Output blocked" else ""
                    alertUi.add(
                        phoneAlertActions,
                        alertUi.label(
                            "$heading$state · ${spec?.message.orEmpty()}",
                            TextRole.RowTitle,
                            R.color.danger,
                        ),
                        if (phoneAlertActions.childCount == 0) 0 else 12,
                    )
                    alertUi.add(
                        phoneAlertActions,
                        alertUi
                            .button("Acknowledge / Stop Alert") {
                                app.workScope.launch { app.acknowledgePhoneAlert(row.id) }
                            }
                            .apply {
                                // Filled emergency action: same burgundy fill/radius as other actions.
                                background =
                                    android.graphics.drawable.RippleDrawable(
                                        android.content.res.ColorStateList.valueOf(getColor(R.color.ripple)),
                                        alertUi.shape(R.color.emergency_action, R.dimen.radius_button, null),
                                        null,
                                    )
                                setTextColor(android.graphics.Color.WHITE)
                            },
                        8,
                    )
                }
                refreshTrackingBanners()
            }
        }
        syncNowButton =
            button("Sync Now") {
                // A new manual drain gets its own progress baseline. Repeated presses
                // preserve the in-progress baseline while a drain is already active.
                val op = app.operational.value
                if (!app.sender.aggressive && !op.drainStarting && !op.historyPaused)
                    historyProgressStartDelivered = currentQueueCounts?.deliveredGnss?.toLong()
                app.syncAllNow()
                if (!app.operational.value.tracking) {
                    try {
                        startForegroundService(Intent(this, RetainedTransferService::class.java))
                    } catch (e: RuntimeException) {
                        app.operational.update {
                            it.copy(
                                error = "Background transfer unavailable; keep this app visible"
                            )
                        }
                    }
                }
            }
        content = pages.getValue("Settings")
        val fieldSettings = group("Field readiness", false)
        content = fieldSettings
        text("Android may limit background operation.", 13f)
        readiness = text("Checking field setup…")
        locationAction =
            button("Allow precise location") {
                if (
                    !askedLocation ||
                        shouldShowRequestPermissionRationale(
                            Manifest.permission.ACCESS_FINE_LOCATION
                        )
                )
                    askPermission(1)
                else
                    openSettings(
                        Intent(
                            Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                            Uri.parse("package:$packageName"),
                        )
                    )
            }
        gpsAction =
            button("Open Location settings") {
                openSettings(Intent(Settings.ACTION_LOCATION_SOURCE_SETTINGS))
            }
        notificationAction =
            button("Allow notifications / notification settings") {
                val snapshot = preflight.snapshot()
                if (
                    Build.VERSION.SDK_INT >= 33 &&
                        !snapshot.notificationPermission &&
                        (!askedNotifications ||
                            shouldShowRequestPermissionRationale(
                                Manifest.permission.POST_NOTIFICATIONS
                            ))
                )
                    askPermission(2)
                else
                    openSettings(
                        Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                            .putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
                    )
            }
        saverAction =
            button("Open Battery Saver settings") {
                openSettings(Intent(Settings.ACTION_BATTERY_SAVER_SETTINGS))
            }
        backgroundAction =
            button("Battery/background settings") {
                openSettings(
                    Intent(
                        Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                        Uri.parse("package:$packageName"),
                    )
                )
            }
        content = pages.getValue("Settings")
        val connectionSettings = group("Party & Command")
        content = connectionSettings
        partyId = edit("Party ID")
        partyName = edit("Party name")
        val identityRow = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        for ((index, field) in listOf(partyId, partyName).withIndex()) {
            val heading =
                (0 until connectionSettings.childCount)
                    .map { connectionSettings.getChildAt(it) }
                    .filterIsInstance<TextView>()
                    .single { it.labelFor == field.id }
            connectionSettings.removeView(heading)
            connectionSettings.removeView(field)
            identityRow.addView(
                LinearLayout(this).apply {
                    orientation = LinearLayout.VERTICAL
                    addView(heading, LinearLayout.LayoutParams(-1, -2))
                    addView(field, LinearLayout.LayoutParams(-1, -2))
                },
                LinearLayout.LayoutParams(0, -2, 1f).apply { if (index == 1) leftMargin = dp(16) },
            )
        }
        connectionSettings.addView(identityRow, 0)
        commandTrust = text("Checking access…", 13f).apply { setTextColor(getColor(R.color.muted)) }
        endpoint = edit("Command address")
        endpoint.hint = "http://192.168.1.10:8080"

        interval = edit("Reporting interval (s)", true).apply { hint = "5–86400 · steps of 5" }
        val formActions = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        val saveSettingsButton =
            button("Save settings") { save() }
                .apply {
                    gravity = android.view.Gravity.CENTER
                    backgroundTintList =
                        android.content.res.ColorStateList.valueOf(0xff17654c.toInt())
                    setTextColor(android.graphics.Color.WHITE)
                    background =
                        android.graphics.drawable.GradientDrawable().apply {
                            setColor(0xff17654c.toInt())
                            cornerRadius = dp(8).toFloat()
                        }
                }
        val cancelEditsButton =
            button("Cancel") {
                val saved = savedInstallation
                if (saved == null) {
                    settingsFeedback.text = "Storage unavailable · edits retained"
                } else {
                    restoreSettings(saved)
                    settingsFeedback.text = "Edits canceled"
                }
            }
        content.removeView(saveSettingsButton)
        content.removeView(cancelEditsButton)
        formActions.addView(saveSettingsButton, LinearLayout.LayoutParams(0, dp(48), 2f))
        formActions.addView(
            cancelEditsButton,
            LinearLayout.LayoutParams(0, dp(48), 1f).apply { leftMargin = dp(12) },
        )
        content.addView(formActions, LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(16) })
        settingsFeedback =
            text("Local changes only", 13f).apply {
                setTextColor(getColor(R.color.muted))
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
            }
        val settingsPage = pages.getValue("Settings")
        content = settingsPage
        val appearanceButton =
            button("${if (night) "Night" else "Day"}  ⌄") {
                AlertDialog.Builder(this)
                    .setTitle("Appearance")
                    .setSingleChoiceItems(arrayOf("Day", "Night"), if (night) 1 else 0) {
                        dialog,
                        choice ->
                        if ((choice == 1) != night) {
                            Appearance.set(this@MainActivity, if (choice == 1) Appearance.NIGHT else Appearance.DAY)
                            NotificationAppearance.refresh(this@MainActivity)
                            recreate()
                        }
                        dialog.dismiss()
                    }
                    .setNegativeButton("Cancel", null)
                    .showRefined()
            }
        appearanceButton.id = R.id.appearance
        appearanceButton.contentDescription = "Appearance, ${if (night) "Night" else "Day"}"
        content = settingsPage
        val trackingPolicy = group("Tracking policy")
        content = trackingPolicy
        reportingPolicy = text("Loading…", 14f)
        content = trackingPolicy
        val adaptive =
            android.widget.Switch(this).apply {
                text = "Adaptive storage"
                minHeight = dp(48)
                isChecked = app.persistencePolicy.state.enabled
                content.addView(this)
            }
        text("Applies immediately to future observations.", 13f).apply {
            setTextColor(getColor(R.color.muted))
        }
        val policyStatus =
            text(
                if (app.persistencePolicy.state.enabled) "ON · Adaptive storage"
                else "OFF · Dense storage",
                13f,
            )
        content = group("Policy details", false)
        reportingDetails = text("Loading…", 14f)
        content = trackingPolicy
        var renderingAdaptive = false
        fun renderAdaptive() {
            val pending = app.pendingAdaptive
            val policy = app.persistencePolicy.state
            renderingAdaptive = true
            try {
                val checked = pending ?: policy.enabled
                if (adaptive.isChecked != checked) adaptive.isChecked = checked
            } finally {
                renderingAdaptive = false
            }
            val fallback = app.observationPersistence.samplingState.fallback ?: policy.error
            val status =
                when {
                    pending != null -> "Saving · ${if (pending) "Adaptive ON" else "Dense OFF"}"
                    app.adaptiveSaveFailed ->
                        "Not saved · Dense fallback · check storage · saved ${if (policy.enabled) "ON" else "OFF"}"
                    fallback != null -> "Dense fallback · $fallback"
                    policy.enabled -> "ON · Adaptive storage"
                    else -> "OFF · Dense storage"
                }
            if (policyStatus.text.toString() != status) policyStatus.text = status
        }
        adaptive.setOnCheckedChangeListener { _, enabled ->
            if (!renderingAdaptive) {
                app.requestAdaptive(enabled)
                renderAdaptive()
            }
        }
        renderAdaptive()
        scope.launch { app.adaptiveRequests.collect { renderAdaptive() } }

        content = pages.getValue("Diagnostics")
        val diagnosticTools =
            LinearLayout(this).apply {
                id = R.id.diagnostic_tools
                orientation = LinearLayout.VERTICAL
                content.addView(this, LinearLayout.LayoutParams(-1, -2))
            }
        content = diagnosticTools

        button("Physical Button Test") { navigate("Physical Button Test") }
        physicalButtonPanel =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(dp(12), dp(8), dp(12), dp(12))
                visibility = View.GONE
                background =
                    android.graphics.drawable.GradientDrawable().apply {
                        setColor(getColor(R.color.surface))
                        cornerRadius = dp(12).toFloat()
                        setStroke(dp(1), getColor(R.color.line))
                    }
                content.addView(this, LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(8) })
            }
        TextView(this).apply {
            text = "Physical Button Test"
            textSize = 20f
            setTextColor(getColor(R.color.ink))
            contentDescription = "Physical Button Test details"
            physicalButtonPanel.addView(this)
        }
        physicalButtonStatus =
            TextView(this).apply {
                textSize = 16f
                setTextColor(getColor(R.color.ink))
                setPadding(0, dp(8), 0, dp(8))
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                physicalButtonPanel.addView(this)
            }
        TextView(this).apply {
            text = "Foreground keys only. Locked/background keys: Mechanism unavailable."
            textSize = 14f
            setTextColor(getColor(R.color.ink))
            physicalButtonPanel.addView(this)
        }
        TextView(this).apply {
            text = "SOS shortcut paused during test. Saved SOS delivery continues."
            textSize = 14f
            setTextColor(getColor(R.color.ink))
            physicalButtonPanel.addView(this)
        }
        physicalButtonStart =
            physicalButtonAction("Start Test") {
                volumePattern.reset()
                app.physicalButtonTest.start()
                refreshPhysicalButtonHistory()
            }
        physicalButtonStop =
            physicalButtonAction("Stop Test") {
                volumePattern.reset()
                app.physicalButtonTest.stop()
                refreshPhysicalButtonHistory()
            }
        physicalButtonClear =
            physicalButtonAction("Clear results") {
                AlertDialog.Builder(this)
                    .setTitle("Clear physical test results?")
                    .setMessage("Only the retained physical-test event history is affected.")
                    .setNegativeButton("Cancel", null)
                    .setPositiveButton("Clear results") { _, _ ->
                        app.physicalButtonTest.clearResults()
                        refreshPhysicalButtonHistory()
                    }
                    .showRefined()
            }
        physicalButtonClear.isEnabled = false
        physicalButtonSummary =
            TextView(this).apply {
                textSize = 14f
                setTextColor(getColor(R.color.ink))
                setPadding(0, dp(8), 0, dp(8))
                physicalButtonPanel.addView(this)
            }
        ScrollView(this).apply {
            isFillViewport = false
            addView(
                TextView(this@MainActivity).apply {
                    textSize = 14f
                    setTextColor(getColor(R.color.ink))
                    setTextIsSelectable(true)
                    physicalButtonEvents = this
                },
                LinearLayout.LayoutParams(-1, -2),
            )
            physicalButtonPanel.addView(this, LinearLayout.LayoutParams(-1, dp(176)))
        }
        renderPhysicalButtonStatus()
        val retryMessagesButton =
            button("Retry saved messages") {
                AlertDialog.Builder(this)
                    .setTitle("Retry pending delivery?")
                    .setMessage(
                        "Retry saved messages after correcting a receiver or delivery error. Current Command enrollment and reporting override remain applied."
                    )
                    .setNegativeButton("Cancel", null)
                    .setPositiveButton("Retry") { _, _ ->
                        scope.launch {
                            try {
                                withContext(Dispatchers.IO) { app.repository.retryDelivery() }
                                app.operational.update {
                                    if (it.error?.startsWith("Saved delivery retry") == true)
                                        it.copy(error = null)
                                    else it
                                }
                            } catch (e: CancellationException) {
                                throw e
                            } catch (e: Exception) {
                                status.text = getString(R.string.cannot_start, e.message)
                                app.operational.update {
                                    it.copy(
                                        error =
                                            "Saved delivery retry could not be saved; check storage."
                                    )
                                }
                            }
                        }
                    }
                    .showRefined()
            }
        content = settingsPage
        val enrollmentSettings = group("Command access", false)
        content = enrollmentSettings
        commandTrustEvidence = text("Loading trust evidence…", 14f)
        content = enrollmentSettings

        content = pages.getValue("Diagnostics")
        val commandGroup = group("Command Instructions", false)
        content = commandGroup
        val commandFilter =
            EditText(this).apply {
                hint = "Search instructions"
                contentDescription = hint
            }
        instructionFilter = commandFilter
        commandFilter.setText(savedInstanceState?.getString("instructionFilter") ?: "")
        commandFilter.minHeight = dp(48)
        content.addView(commandFilter)
        content = group("Filters", false)
        for ((label, options) in
            listOf(
                "Command type" to
                    arrayOf(
                        "All types",
                        "reporting",
                        "adaptive",
                        "sync",
                        "tracking_start",
                        "tracking_stop",
                        "alert",
                    ),
                "Command outcome" to
                    arrayOf(
                        "All outcomes",
                        "received",
                        "applied",
                        "blocked",
                        "rejected",
                        "expired",
                        "duplicate",
                        "unknown",
                        "output_attempted",
                        "alert_blocked",
                        "recipient_acknowledged",
                        "cancelled",
                        "sync_partial",
                        "sync_complete",
                        "failed",
                        "superseded",
                        "unsupported",
                    ),
                "Received time" to arrayOf("All retained time", "Last 24 hours", "Last 7 days"),
            )) {
            val heading = text(label, 14f)
            val choice =
                Spinner(this).apply {
                    id = View.generateViewId()
                    minimumHeight = dp(48)
                    contentDescription = label
                    adapter =
                        object :
                            ArrayAdapter<String>(
                                this@MainActivity,
                                android.R.layout.simple_spinner_dropdown_item,
                                options,
                            ) {
                            private fun display(position: Int, view: View): View {
                                (view as TextView).text =
                                    when {
                                        position == 0 -> options[position]
                                        label == "Command type" ->
                                            commandTypeLabel(options[position])
                                        label == "Command outcome" ->
                                            commandStateLabel(options[position])
                                        else -> options[position]
                                    }
                                return view
                            }

                            private val shared = NativeUi(this@MainActivity)

                            override fun getView(
                                position: Int,
                                convertView: View?,
                                parent: ViewGroup,
                            ): View =
                                shared.selectorItem(
                                    display(position, super.getView(position, convertView, parent)),
                                    false,
                                )

                            override fun getDropDownView(
                                position: Int,
                                convertView: View?,
                                parent: ViewGroup,
                            ): View =
                                shared.selectorItem(
                                    display(
                                        position,
                                        super.getDropDownView(position, convertView, parent),
                                    ),
                                    true,
                                )
                        }
                    setSelection((savedInstanceState?.getInt(label) ?: 0).coerceIn(options.indices))
                }
            heading.labelFor = choice.id
            content.addView(choice, LinearLayout.LayoutParams(-1, -2))
            consoleFilters[label] = choice
        }
        content = commandGroup
        val instructionSummary =
            text("Loading…", 13f).apply { setTextColor(getColor(R.color.muted)) }
        val commandRows = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        content.addView(commandRows)
        var commandHistory = emptyList<CommandRecord>()
        var commandHistoryLoaded = false
        var renderedWindow: List<CommandRecord>? = null
        var renderedSelection: List<Any>? = null

        fun renderCommands() {
            if (
                !commandHistoryLoaded ||
                    route !in
                        listOf(
                            "Command Instructions",
                            "Instruction filters",
                            "History search & filters",
                        )
            )
                return
            val filter = commandFilter.text.toString().lowercase()
            val matching =
                commandHistory.filter {
                    val type = consoleFilters.getValue("Command type")
                    val outcome = consoleFilters.getValue("Command outcome")
                    val time = consoleFilters.getValue("Received time").selectedItemPosition
                    val since =
                        when (time) {
                            1 -> SystemClock.wallMillis() - 86400000L
                            2 -> SystemClock.wallMillis() - 7 * 86400000L
                            else -> Long.MIN_VALUE
                        }
                    (!v46Layout ||
                        route != "History search & filters" ||
                        v46Outcomes.contains(instructionOutcomeGroup(it))) &&
                        (type.selectedItemPosition == 0 ||
                            it.operation == type.selectedItem.toString()) &&
                        (outcome.selectedItemPosition == 0 ||
                            it.state == outcome.selectedItem.toString() ||
                            (outcome.selectedItem.toString() == "duplicate" &&
                                it.events.contains("Duplicate ignored"))) &&
                        it.received >= since &&
                        (filter.isEmpty() ||
                            (it.id +
                                    it.operation +
                                    it.state +
                                    it.reason +
                                    utc(it.received) +
                                    it.events)
                                .lowercase()
                                .contains(filter))
                }
            val pageCount = maxOf(1, (matching.size + 19) / 20)
            instructionPage = instructionPage.coerceIn(0, pageCount - 1)
            instructionSummary.text =
                "${matching.size} matching · Page ${instructionPage + 1} of $pageCount"
            val window = matching.drop(instructionPage * 20).take(20)
            val selection =
                listOf(filter, instructionPage, pageCount, matching.size, v46Outcomes.toList()) +
                    consoleFilters.values.map { it.selectedItemPosition }
            // Authenticated contact ticks are independent of row changes. Keep
            // existing native controls/focus while their canonical data is unchanged.
            if (renderedWindow == window && renderedSelection == selection) return
            renderedWindow = window
            renderedSelection = selection
            commandRows.removeAllViews()
            val rowUi = NativeUi(this@MainActivity)
            // Same list grammar as Command Instructions: one bordered list, status pill per row.
            val list = if (window.isEmpty()) null else rowUi.list(commandRows, 8)
            for (row in window) {
                rowUi.menu(
                        list!!,
                        commandTypeLabel(row.operation),
                        shortCommandTime(row.received),
                        commandStateLabel(row.state) to commandTone(row),
                    ) { showInstruction(row) }
                    .apply {
                        (layoutParams as LinearLayout.LayoutParams).topMargin = 0
                        background = rowUi.rowRipple()
                        contentDescription =
                            "${commandTypeLabel(row.operation)} · ${commandStateLabel(row.state)}. Open instruction details"
                    }
                if (
                    row.operation == "alert" &&
                        row.trusted &&
                        row.state in listOf("output_attempted", "alert_blocked", "unknown")
                ) {
                    // The row's own recipient action, inside the same list.
                    val holder = LinearLayout(this).apply {
                        val h = rowUi.px(R.dimen.list_row_padding_h)
                        setPadding(h, 0, h, rowUi.px(R.dimen.list_row_padding_v))
                    }
                    holder.addView(
                        Button(this).apply {
                            text = "Acknowledge / Stop Alert"
                            rowUi.style(this, danger = true)
                            setOnClickListener {
                                app.workScope.launch { app.acknowledgePhoneAlert(row.id) }
                            }
                        },
                        LinearLayout.LayoutParams(-1, -2),
                    )
                    list!!.addView(holder, LinearLayout.LayoutParams(-1, -2))
                }
            }
            if (matching.size > 20) {
                fun pageAction(label: String, enabled: Boolean, delta: Int) {
                    commandRows.addView(
                        Button(this).apply {
                            text = label
                            minHeight = dp(48)
                            isEnabled = enabled
                            NativeUi(this@MainActivity).style(this)
                            setOnClickListener {
                                instructionPage += delta
                                renderCommands()
                            }
                        },
                        LinearLayout.LayoutParams(-1, -2),
                    )
                }
                pageAction("Newer instructions", instructionPage > 0, -1)
                pageAction("Older instructions", instructionPage < pageCount - 1, 1)
            }
            if (matching.isEmpty())
                commandRows.addView(
                    TextView(this).apply { text = "No received instructions match this filter" }
                )
        }
        refreshConsole = ::renderCommands
        commandFilter.addTextChangedListener(
            object : android.text.TextWatcher {
                override fun beforeTextChanged(
                    s: CharSequence?,
                    start: Int,
                    count: Int,
                    after: Int,
                ) {}

                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {
                    instructionPage = 0
                    renderCommands()
                }

                override fun afterTextChanged(s: android.text.Editable?) {}
            }
        )
        consoleFilters.values.forEach { choice ->
            var previousSelection = choice.selectedItemPosition
            choice.onItemSelectedListener =
                object : AdapterView.OnItemSelectedListener {
                    override fun onNothingSelected(parent: AdapterView<*>?) {}

                    override fun onItemSelected(
                        parent: AdapterView<*>?,
                        view: View?,
                        position: Int,
                        id: Long,
                    ) {
                        if (position != previousSelection) {
                            previousSelection = position
                            instructionPage = 0
                        }
                        renderCommands()
                    }
                }
        }
        refreshTrust = {
            savedInstallation?.let { state ->
                reportingPolicy.text =
                    "Applied · ${state.config().effective_reporting_interval_s} s\nCommand · ${reportingRequestSummary(state, commandHistory)}"
                reportingDetails.text =
                    reportingPolicyDescription(state, commandHistory) +
                        "\nAdaptive · ${if (app.persistencePolicy.state.enabled) "ON" else "OFF"} · revision ${app.persistencePolicy.state.revision}\nHistorical observations are unchanged."
            }
            val alerts = commandHistory.filter { it.operation == "alert" }
            phoneAlertSummary.text =
                if (alerts.isEmpty()) "No alerts received" else "${alerts.size} recorded alerts"
            if (renderedAlerts != alerts) {
                renderedAlerts = alerts
                phoneAlertList.removeAllViews()
                val alertUi = NativeUi(this)
                for (alert in alerts.take(20)) {
                    alertUi.menu(
                        phoneAlertList,
                        commandStateLabel(alert.state),
                        "${shortCommandTime(alert.received)} · Result ACK ${if (alert.confirmed) "confirmed" else "pending"}",
                    ) {
                        showInstruction(alert)
                    }
                }
            }
            val binding = savedInstallation
            val trustState =
                commandContactLabel(
                    binding,
                    app.commandControl.contact,
                    SystemClock.elapsedMillis(),
                )
            if (::partyAuthenticated.isInitialized)
                partyAuthenticated.text = "Authenticated contact · $trustState"
            commandTrustEvidence.text =
                commandTrustDescription(
                    savedInstallation,
                    commandHistory,
                    "Current state: $trustState",
                    app.commandControl.contact,
                )
            refreshCommandAccess?.invoke()
            renderAccessEvidence?.invoke(commandHistory)
            commandTrust.text = "Command access · $trustState"
            diagnosticTrust.text = commandTrustEvidence.text
            healthRows
                .getValue("Remote control")
                .update(
                    when (trustState) {
                        "Not enrolled", "Loading…" -> trustState
                        "Disabled on this phone" -> "Disabled"
                        "Authentication failed", "Contact unavailable" -> "Unconfirmed"
                        else -> "Enrolled"
                    },
                    when (trustState) {
                        "Not enrolled" -> "Enrollment required"
                        "Credential enrolled" -> "Contact not checked yet"
                        else -> trustState
                    },
                    when (trustState) {
                        "Contact verified", "Credential enrolled" -> R.color.accent
                        "Disabled on this phone", "Authentication failed", "Contact unavailable" -> R.color.warning
                        else -> R.color.muted
                    },
                )
        }
        scope.launch {
            try {
                combine(
                        app.repository.dao.observeCommands(),
                        app.commandControl.updates,
                        app.commandControl.contactUpdates,
                    ) { rows, _, _ ->
                        rows
                    }
                    .collect {
                        commandHistory =
                            withContext(Dispatchers.Default) {
                                it.sortedByDescending { row -> row.received }
                            }
                        commandHistoryLoaded = true
                        contactExpiry?.cancel()
                        app.commandControl.contact?.receivedElapsed?.let { at ->
                            val remaining = 30_000 - (SystemClock.elapsedMillis() - at)
                            if (remaining > 0)
                                contactExpiry =
                                    scope.launch {
                                        delay(remaining)
                                        refreshTrust?.invoke()
                                    }
                        }
                        refreshTrust?.invoke()
                        renderCommands()
                        if (route == "Instruction details" || sheetShows(instructionDetailsPage))
                            commandHistory
                                .firstOrNull { row -> row.id == selectedInstruction }
                                ?.let { showInstruction(it, false) }
                    }
            } catch (_: Exception) {
                instructionSummary.text =
                    "Command Instructions unavailable: cannot read durable journal; check storage"
                phoneAlertSummary.text =
                    "Alert history unavailable · journal could not be read; no output or acknowledgement inferred."
            }
        }
        content = diagnosticTools
        val exportDiagnosticsButton =
            button("Export diagnostics") {
                if (
                    !app.operational.value.diagnosticExporting &&
                        !app.operational.value.diagnosticExportSelecting
                ) {
                    try {
                        app.operational.update {
                            it.copy(
                                diagnosticExportSelecting = true,
                                diagnosticExportStatus = "Choose an export destination",
                            )
                        }
                        startActivityForResult(
                            Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
                                addCategory(Intent.CATEGORY_OPENABLE)
                                type = "application/zip"
                                putExtra(
                                    Intent.EXTRA_TITLE,
                                    "gnss-diagnostics-${java.time.Instant.now().toString().replace(':', '-')}.zip",
                                )
                            },
                            EXPORT_DIAGNOSTICS,
                        )
                    } catch (e: android.content.ActivityNotFoundException) {
                        app.operational.update {
                            it.copy(
                                diagnosticExportSelecting = false,
                                diagnosticExportStatus = getString(R.string.diagnostics_no_picker),
                            )
                        }
                    }
                }
            }
        exportStatus = text("Sanitized ZIP · tracking continues", 13f)
        scope.launch {
            app.operational.collect { op ->
                op.diagnosticExportStatus?.let { exportStatus.text = it }
                exportDiagnosticsButton.isEnabled =
                    !op.diagnosticExporting && !op.diagnosticExportSelecting
            }
        }
        content = pages.getValue("Tracking")
        startButton =
            button("Loading settings…") {
                if (app.operational.value.tracking) stopTracking() else save(start = true)
            }
        startButton.backgroundTintList =
            android.content.res.ColorStateList.valueOf(0xff17654c.toInt())
        startButton.setTextColor(android.graphics.Color.WHITE)
        startButton.minHeight = dp(56)
        startButton.isEnabled = false
        cancelStartButton = button("Cancel Start") { stopTracking() }
        cancelStartButton.visibility = View.GONE
        content.removeView(startButton)
        content.addView(startButton, 2)
        draftState?.let { draft ->
            restoreSettings(null, draft)
            settingsDraftLoaded = true
            draftState = null
            settingsFeedback.text = "Unsaved changes restored"
        }
        installReferenceScreens(
            root,
            navigation,
            pageContainer,
            routes,
            tabButtons,
            enrollmentSettings,
            commandGroup,
            phoneAlertActions,
            saveSettingsButton,
            cancelEditsButton,
            appearanceButton,
            adaptive,
            policyStatus,
            retryMessagesButton,
            exportDiagnosticsButton,
            ::navigate,
        )
        installV46Screens(
            root,
            navigation,
            pageContainer,
            routes,
            tabButtons,
            adaptive,
            policyStatus,
            saveSettingsButton,
            cancelEditsButton,
            retryMessagesButton,
            exportDiagnosticsButton,
            ::navigate,
        )
        sosHold.monitorFocus(root)
        savedInstanceState?.getBundle("routeScrolls")?.let { positions ->
            positions.keySet().forEach { routeScrolls[it] = positions.getInt(it) }
        }
        navigate(
            savedInstanceState?.getString("route")?.let {
                // Review candidates are private process memory, never restored form state.
                if (it == "Review authorization") "Enter credential" else it
            } ?: savedInstanceState?.getString("destination") ?: "Tracking"
        )
        savedInstanceState?.getBundle("settingsDraft")?.let { draft ->
            if (route == "Tracking policy" && draft.getString("focus") == "interval")
                v46PartyInterval?.apply {
                    requestFocus()
                    setSelection(draft.getInt("intervalSelection", length()).coerceIn(0, length()))
                }
        }

        scope.launch {
            try {
                withContext(Dispatchers.IO) { app.repository.state() }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                status.text = getString(R.string.cannot_load_settings, e.message)
                healthHeadline.text = "Storage unavailable"
                healthRows.values.forEach { it.update("Unknown") }
                healthRows
                    .getValue("Storage")
                    .update("Unavailable", "Check device space", R.color.warning)
                diagnosticsSummary.text = "Storage unavailable · health and queues unknown."
                settingsFeedback.text =
                    "Settings unavailable · local persistence could not be read."
                trackingSummary.text = "ERROR"
                trackingError.text = status.text
                trackingError.visibility = View.VISIBLE
                return@launch
            }
            combine(
                    app.repository.dao.observeState(),
                    app.repository.dao.queueCounts(),
                    app.repository.dao.blockedError(),
                    app.operational,
                    app.persistencePolicy.updates,
                ) { state, queues, blockedError, _, localPolicy ->
                    if (state != null) {
                        val oldestPending =
                            withContext(Dispatchers.IO) {
                                app.repository.dao.oldestPendingCapturedMillis()?.let { utc(it) }
                            }
                        // The diagnostic query suspends. Snapshot current operational state once
                        // afterwards, so the fix, Tracking pill and controls describe one instant.
                        val op = app.operational.value
                        savedInstallation = state
                        renderSaveBarsHook?.invoke()
                        // Set the counts before rendering so Sync never sees stale controls
                        // that can move focus and cancel a protected accessibility SOS attempt.
                        currentQueueCounts = queues

                        if (!initialized) {
                            if (!settingsDraftLoaded) restoreSettings(state)
                            settingsDraftLoaded = true
                            initialized = true
                            updateStartControls(op)
                            dispatchNotificationAction()
                            attemptStart()
                        }
                        identityName.text = state.partyName.ifBlank { "Phone not named" }
                        identityMeta.text = state.partyId.ifBlank { "Party not configured" }
                        identityBadge.text =
                            state.partyName.firstOrNull()?.uppercaseChar()?.toString() ?: "?"
                        partySummary.text =
                            state.partyName.ifBlank { "Not configured" } + " · " + state.partyId
                        connectionSummary.text = state.endpoint.ifBlank { "Not configured" }
                        changeCurrent.text = state.endpoint.ifBlank { "Not configured" }
                        serviceReadiness.updateText(
                            if (op.tracking) "Foreground tracking active"
                            else "Start from the app · Android limits apply"
                        )
                        partyAck.text =
                            "Message ACK · ${state.lastAck?.let { shortUtcTime(it) } ?: "None"}"
                        policyLocal.text = "${state.localInterval} s"
                        policyApplied.text = "${state.config().effective_reporting_interval_s} s"
                        policyRequested.text = reportingRequestSummary(state, commandHistory)
                        // V4.6 owns the visible hero and fix fields in its refresh below.
                        if (!v46Layout) {
                            trackingSummary.text =
                                when {
                                    op.starting -> "Starting…"
                                    op.stopping -> "Stopping…"
                                    op.tracking -> "Tracking on"
                                    else -> "Tracking off"
                                }
                            NativeUi(this@MainActivity).pill(trackingSummary, op.tracking)
                        }
                        // A retryable delivery attempt (e.g. "Wi-Fi unavailable" while an SOS
                        // or observation is safely saved) is not a failure on Tracking; the
                        // Command indicator and SOS dock state carry it. Paused receivers and
                        // rejected (quarantined) rows remain real errors.
                        val deliveryProblem =
                            state.operationalError?.takeIf {
                                !v46Layout || state.deliveryPaused || queues.blocked > 0
                            }
                        trackingError.updateText(op.error ?: deliveryProblem.orEmpty())
                        trackingError.visibility =
                            if (trackingError.text.isEmpty()) View.GONE else View.VISIBLE
                        if (!v46Layout) {
                            gnssSummary.text =
                                when {
                                    !op.tracking ->
                                        if (op.ageMillis != null) "Last known fix" else "No current fix"
                                    op.gnss == "fix" &&
                                        op.ageMillis != null &&
                                        op.ageMillis in 0..30000 -> "Fresh fix"
                                    op.ageMillis != null -> "Stale fix"
                                    else -> "No fix"
                                }
                            fixAccuracy.text =
                                op.accuracy?.let { "± %.1f m".format(java.util.Locale.ROOT, it) }
                                    ?: "— m"
                            fixAge.text =
                                when {
                                    !op.tracking ->
                                        op.ageMillis?.let { "At last update · ${it / 1000} s" }
                                            ?: "Age unavailable · Tracking off"
                                    else ->
                                        op.ageMillis?.let { "${it / 1000} s old" } ?: "Waiting for GNSS"
                                }
                        }
                        // Tracking state has its own pill; fix age never changes the card height.
                        val connection =
                            if (app.sender.commandReachable == true) "Command Connected"
                            else "Offline"
                        if (!v46Layout) {
                            commandSummary.text =
                                if (app.sender.commandReachable == true) "Command reachable"
                                else "Command offline"
                            NativeUi(this@MainActivity)
                                .pill(commandSummary, app.sender.commandReachable == true)
                        }
                        pendingMetric.updateText(queues.gnss.toString())
                        deliveredMetric.updateText(queues.deliveredGnss.toString())
                        pendingDetail.text = queues.gnss.toString()
                        deliveredDetail.text = queues.deliveredGnss.toString()
                        unresolvedDetail.text = queues.blocked.toString()
                        lastAckLabel.text =
                            "Last ACK · ${state.lastAck?.let { shortUtcTime(it) } ?: "None"}"
                        ackDetail.text = state.lastAck ?: "—"
                        // V4.6: the Command indicator owns connectivity and the SOS collector
                        // owns pending-SOS context (see the observeSos combine).
                        if (!v46Layout) {
                            trackingContext.text =
                                when {
                                    queues.sos > 0 -> "SOS pending · Waiting for Command receipt"
                                    app.sender.commandReachable != true ->
                                        "Command offline · Saved data will retry"
                                    else -> ""
                                }
                            trackingContext.visibility =
                                if (trackingContext.text.isEmpty()) View.GONE else View.VISIBLE
                        }
                        val progressBaseline =
                            historyProgressStartDelivered
                                ?: queues.deliveredGnss.toLong().also {
                                    historyProgressStartDelivered = it
                                }
                        val sync =
                            savedGnssSyncProgress(
                                progressBaseline,
                                queues.deliveredGnss.toLong(),
                                queues.gnss.toLong(),
                            )
                        historyProgressBar.progress = sync.percentage
                        historyProgressLabel.text =
                            if (sync.total == 0L) "Queue clear"
                            else "${sync.percentage}% · ${sync.pending} pending"
                        historyProgressBar.contentDescription =
                            "Saved GNSS sync ${sync.percentage} percent; " +
                                "${sync.acknowledged} of ${sync.total} currently known GNSS observations acknowledged, " +
                                "${sync.pending} pending"
                        historySummary.text =
                            when {
                                queues.blocked > 0 || state.deliveryPaused ->
                                    "${queues.blocked} unresolved · Check Diagnostics"
                                queues.gnss == 0 -> "All saved GNSS acknowledged"
                                app.sender.aggressive -> "Syncing saved observations"
                                else -> "${queues.gnss} waiting to sync"
                            }
                        batterySummary.text =
                            "Battery · ${op.health.battery_percent?.let { "$it%" } ?: "Unavailable"}${if (op.health.charging == true) " · Charging" else ""}"
                        renderAdaptive()
                        val collectionHealth = app.observationPersistence.state
                        val attention =
                            when {
                                collectionHealth.writeFailures > 0 ||
                                    state.knownCollectionLoss > 0 -> "Storage needs attention"
                                queues.sos > 0 -> "SOS delivery pending"
                                queues.blocked > 0 || state.deliveryPaused ->
                                    "Delivery needs attention"
                                op.error != null || state.operationalError != null ->
                                    "Tracking needs attention"
                                else -> if (op.tracking) "Tracking active" else "Tracking stopped"
                            }
                        healthHeadline.text = attention
                        healthHeadline.setTextColor(
                            getColor(
                                if (attention.contains("attention") || queues.sos > 0)
                                    R.color.warning
                                else R.color.muted
                            )
                        )
                        val fresh =
                            op.tracking &&
                                op.gnss == "fix" &&
                                op.ageMillis != null &&
                                op.ageMillis in 0..maxOf(30_000L, (state.overrideSeconds ?: state.localInterval) * 2_000L)
                        healthRows
                            .getValue("GNSS")
                            .update(
                                if (!op.tracking) "Stopped"
                                else if (fresh) "Fresh"
                                else if (op.ageMillis != null) "Stale" else "No fix",
                                listOfNotNull(
                                        op.accuracy?.let {
                                            "%.1f m".format(java.util.Locale.ROOT, it)
                                        },
                                        op.ageMillis?.let {
                                            if (op.tracking) "${it / 1000} s old"
                                            else "${it / 1000} s at last update"
                                        },
                                    )
                                    .joinToString(" · ")
                                    .ifEmpty { "Accuracy unavailable" },
                                if (!op.tracking) R.color.muted else if (fresh) R.color.accent else R.color.warning,
                            )
                        healthRows
                            .getValue("Storage")
                            .update(
                                if (collectionHealth.writeFailures > 0) "Write error"
                                else if (state.knownCollectionLoss > 0) "Needs attention"
                                else if (collectionHealth.awaitingCommit > 0) "Writing"
                                else "OK",
                                "${queues.gnss} queued" +
                                    if (state.knownCollectionLoss > 0)
                                        " · ${state.knownCollectionLoss} lost"
                                    else "",
                                if (
                                    collectionHealth.writeFailures > 0 ||
                                        state.knownCollectionLoss > 0
                                )
                                    R.color.warning
                                else R.color.accent,
                            )
                        healthRows
                            .getValue("Command")
                            .update(
                                // Same vocabulary and authority as the Tracking indicator.
                                when {
                                    state.endpoint.isBlank() -> "Not set up"
                                    app.sender.commandReachable == true -> "Reachable"
                                    app.sender.commandReachable == false -> "Unreachable"
                                    else -> "Not checked yet"
                                },
                                "Message ACK · ${state.lastAck?.let { shortUtcTime(it) } ?: "None"}",
                                when {
                                    state.endpoint.isBlank() -> R.color.muted
                                    app.sender.commandReachable == true -> R.color.accent
                                    app.sender.commandReachable == false -> R.color.warning
                                    else -> R.color.muted
                                },
                            )
                        healthRows
                            .getValue("Sync")
                            .update(
                                if (queues.blocked > 0 || state.deliveryPaused) "Needs attention"
                                else if (op.historyPaused) "Paused"
                                else if (queues.gnss > 0) "${queues.gnss} waiting"
                                else if (queues.deliveredGnss == 0) "Nothing saved" else "Up to date",
                                "${queues.gnss} pending" +
                                    if (queues.blocked > 0) " · ${queues.blocked} unresolved"
                                    else "",
                                if (queues.blocked > 0 || state.deliveryPaused ||
                                    (queues.gnss > 0 && app.sender.commandReachable == false)) R.color.warning
                                else if (queues.gnss == 0 && queues.deliveredGnss > 0) R.color.accent
                                else R.color.muted,
                            )
                        healthRows
                            .getValue("SOS")
                            .update(
                                if (queues.sos > 0) "Active" else "None",
                                if (queues.sos > 0) "${queues.sos} awaiting Command receipt"
                                else "Nothing awaiting Command receipt",
                                if (queues.sos > 0) R.color.warning else R.color.muted,
                            )
                        val freeSpace = freeSpaceForTests ?: filesDir.usableSpace
                        healthRows
                            .getValue("Device space")
                            .update(
                                (if (freeSpace < 64L * 1024 * 1024) "Low · " else "") +
                                    if (freeSpace >= 1024L * 1024 * 1024)
                                        "%.1f GB free"
                                            .format(
                                                java.util.Locale.ROOT,
                                                freeSpace.toDouble() / (1024L * 1024 * 1024),
                                            )
                                    else "${freeSpace / (1024 * 1024)} MB free",
                                "",
                                if (freeSpace < 64L * 1024 * 1024) R.color.warning
                                else R.color.muted,
                            )
                        diagnosticsSummary.text = buildString {
                            val collection = app.observationPersistence.state
                            appendLine(
                                when {
                                    collection.writeFailures > 0 || state.knownCollectionLoss > 0 ->
                                        "ATTENTION · persistence needs investigation"
                                    queues.blocked > 0 || state.deliveryPaused ->
                                        "ATTENTION · saved delivery needs recovery"
                                    queues.sos > 0 -> "ATTENTION · SOS awaiting Command receipt"
                                    op.error != null || state.operationalError != null ->
                                        "ATTENTION · ${op.error ?: state.operationalError}"
                                    else ->
                                        "Review current evidence below · Tracking ${if (op.tracking) "active" else "stopped"}"
                                }
                            )
                            appendLine()
                            appendLine(
                                "GNSS · ${if (op.tracking) "Collecting" else "Tracking stopped"}"
                            )
                            appendLine(op.fixDescription().replace("GPS:", "Fix:"))
                            appendLine()
                            appendLine(
                                "Storage · ${collection.awaitingCommit} awaiting Room commit · ${collection.writeFailures} write failures"
                            )
                            appendLine(
                                "${queues.gnss} saved GNSS queued · ${state.knownCollectionLoss} known collection loss"
                            )
                            if (collection.writeFailures > 0 || state.knownCollectionLoss > 0)
                                appendLine(
                                    "Attention: inspect storage and export evidence; queued data is retained."
                                )
                            appendLine()
                            appendLine(
                                "Command · ${if (app.sender.commandReachable == true) "Transport reachable" else "Contact unavailable or unknown"}"
                            )
                            appendLine(
                                "Last durable message ACK: ${state.lastAck ?: "None"} · authentication shown separately below"
                            )
                            appendLine()
                            appendLine(
                                "Synchronization · ${if (op.historyPaused) "Paused" else app.sender.syncProgress.mode}"
                            )
                            appendLine(
                                "${queues.deliveredGnss} GNSS ACKed · ${queues.gnss} pending · ${queues.blocked} unresolved"
                            )
                            if (queues.blocked > 0 || state.deliveryPaused)
                                appendLine(
                                    "Check Command endpoint, then Retry saved messages in Advanced Diagnostics. ${blockedError ?: ""}"
                                )
                            appendLine("Command reconstruction is separate from delivery ACK.")
                            appendLine()
                            appendLine("SOS · ${queues.sos} awaiting durable delivery")
                            appendLine(
                                "Operator acknowledgement is separate from Command receipt; see SOS event details."
                            )
                            appendLine()
                            val free = filesDir.usableSpace
                            append(
                                "Device storage · ${free / (1024 * 1024)} MiB free · ${if (free < 64L * 1024 * 1024) "LOW: free space before further capture" else "no low-space warning"}"
                            )
                        }
                        status.text = buildString {
                            appendLine("Device: ${state.deviceId}")
                            val sampling = app.observationPersistence.samplingState
                            val policy = localPolicy
                            appendLine(
                                "Persistence policy · ${if (policy.enabled && sampling.fallback == null) "Adaptive ON" else "Dense OFF"} · revision ${policy.revision} · changes ${policy.changes} · saved change ${policy.effectiveAt ?: "default"} · first callback applied ${sampling.firstCallbackAppliedAt ?: "none this process"}"
                            )
                            app.diagnostics.value?.source?.let {
                                appendLine(
                                    "This service · ${it.locationCallbacks} native location callbacks · ${it.callbackGaps} arrival gaps >2.5 s · ${it.rejectedObservations} rejected/stale for latest display"
                                )
                            }
                            appendLine(
                                "This Sender · ${app.sender.syncProgress.attemptedGnssRecords} GNSS record attempts · ${app.sender.syncProgress.ackedGnssRecords} GNSS records ACKed (retries may repeat attempts)"
                            )
                            appendLine(
                                "This process · ${sampling.candidates} valid callback candidates · ${app.observationPersistence.state.committedObservations} originals committed · ${sampling.intentionallyNotSelected} intentionally sampled · ${sampling.callbackGaps} valid-candidate arrival gaps"
                            )
                            appendLine(
                                "Boundary candidate in memory: ${sampling.boundaryCandidate} · ${sampling.reason}"
                            )
                            (sampling.fallback ?: policy.error)?.let { appendLine(it) }
                            appendLine(
                                "GNSS durably ACKed · ${queues.deliveredGnss} · pending ${queues.gnss}"
                            )
                            appendLine(
                                "Storage free · ${filesDir.usableSpace / (1024 * 1024)} MiB · ${if (filesDir.usableSpace < 64L * 1024 * 1024) "LOW — new durable capture at risk" else "no automatic deletion"}"
                            )
                            appendLine(
                                "GNSS observations: ${state.observationSequence} · known collection loss: ${state.knownCollectionLoss}"
                            )
                            val collection = app.observationPersistence.state
                            appendLine(
                                "Persistence: ${collection.awaitingCommit} awaiting commit · ${collection.writeFailures} failures"
                            )
                            val transfer = app.sender.syncProgress
                            appendLine(
                                "This process: ${transfer.attemptedBytes} payload bytes attempted · ${transfer.ackedBytes} bytes durably ACKed · last batch ${transfer.lastBatchRecords} records"
                            )
                            transfer.lastError?.let { appendLine("Sync retry: $it") }
                            appendLine(
                                "History sync: ${if (op.historyPaused) "Paused" else app.sender.syncProgress.mode}"
                            )
                            appendLine(
                                "Oldest pending envelope capture: ${oldestPending ?: "None"}"
                            )
                            app.diagnostics.value?.let { diagnostic ->
                                appendLine("Network: ${diagnostic.network}")
                                appendLine("Transport: ${diagnostic.sender}")
                                appendLine(
                                    "Last ACK age: ${diagnostic.lastAckAgeMs?.let { "${it / 1000} s" } ?: "Unavailable"}"
                                )
                            }
                            appendLine(
                                if (op.starting) "Starting…"
                                else if (op.tracking) "Tracking active"
                                else "Tracking stopped — saved history can sync without collection"
                            )
                            appendLine(op.fixDescription())
                            appendLine("Command: ${state.endpoint.ifEmpty { "Not configured" }}")
                            appendLine("${op.link} • last ACK: ${state.lastAck ?: "None"}")
                            appendLine(
                                "Reporting: local ${state.localInterval} s • effective ${state.config().effective_reporting_interval_s} s"
                            )
                            if (state.overrideSeconds != null)
                                appendLine("Command override active (${state.overrideSeconds} s)")
                            appendLine(
                                "Battery: ${op.health.battery_percent?.let { "$it%" } ?: "Unavailable"} • pending: ${queues.pending}"
                            )
                            appendLine(
                                "Pending GNSS: ${queues.gnss} • SOS: ${queues.sos} • routine: ${queues.routine}"
                            )
                            if (queues.blocked > 0)
                                appendLine(
                                    "${queues.blocked} saved message(s) need attention: ${blockedError ?: "Delivery blocked"}"
                                )
                            if (state.deliveryPaused)
                                appendLine(
                                    "Sending paused — correct receiver, then Retry saved messages"
                                )
                            op.warning?.let { appendLine("Field setup: $it") }
                            state.configError?.let { appendLine("Configuration error: $it") }
                            (op.error ?: state.operationalError)?.let {
                                appendLine("Attention: $it")
                            }
                        }
                        updateStartControls(op)
                        refreshTrackingBanners()
                        refreshTrust?.invoke()
                    }
                }
                .catch { e ->
                    initialized = false
                    currentQueueCounts = null
                    pendingMetric.text = "—"
                    deliveredMetric.text = "—"
                    pendingDetail.text = "Unavailable"
                    deliveredDetail.text = "Unavailable"
                    v46Refresh?.invoke()
                    updateStartControls()
                    status.text = getString(R.string.cannot_read_settings, e.message)
                    healthHeadline.text = "Storage unavailable"
                    healthRows.values.forEach { it.update("Unknown") }
                    healthRows
                        .getValue("Storage")
                        .update("Unavailable", "Check device space", R.color.warning)
                    diagnosticsSummary.text = "Storage unavailable · health and queues unknown."
                    settingsFeedback.text = "Storage unavailable · edits retained"
                    trackingSummary.text = "ERROR"
                    trackingError.text = status.text
                    trackingError.visibility = View.VISIBLE
                }
                .collect {}
        }
    }

    override fun onPostCreate(savedInstanceState: Bundle?) {
        super.onPostCreate(savedInstanceState)
        // Framework hierarchy restoration runs after onCreate. Restore the editor caret last.
        savedInstanceState?.getBundle("settingsDraft")?.let { draft ->
            val editor =
                when (draft.getString("focus")) {
                    "partyId" -> partyId
                    "partyName" -> partyName
                    "endpoint" -> endpoint
                    "interval" ->
                        v46PartyInterval ?: interval // only Party & Command edits the interval
                    else -> null
                }
            editor?.let {
                it.requestFocus()
                val name = draft.getString("focus")
                it.setSelection(
                    draft.getInt("${name}Selection", it.length()).coerceIn(0, it.length())
                )
            }
        }
    }

    private fun renderSosHistory(all: List<Outbound>) {
        if (!::sosHistoryPage.isInitialized) return
        sosAll = all
        val rows = all.filter(::sosMatches)
        if (sosRows != rows || sosHistoryPage.childCount <= 2) {
            sosRows = rows
            while (sosHistoryPage.childCount > 2) sosHistoryPage.removeViewAt(2)
            val ui = NativeUi(this)
            val pages = maxOf(1, (rows.size + 19) / 20)
            sosPage = sosPage.coerceIn(0, pages - 1)
            if (rows.isEmpty())
                ui.add(
                    sosHistoryPage,
                    ui.label(if (all.isEmpty()) "No SOS events saved" else "No matching SOS events", TextRole.RowTitle, R.color.muted),
                    if (v46Layout) 4 else 18,
                )
            for ((n, row) in rows.drop(sosPage * 20).take(20).withIndex()) {
                ui.menu(
                    sosHistoryPage,
                    if (row.deliveredAt != null) "Command received" else "Delivery pending",
                    "${shortCommandTime(row.capturedMillis)} · ${sosReference(row.messageId)}",
                ) {
                    showSos(row)
                }.also {
                    // Separate bordered rows keep a card gap rather than a 1dp double border.
                    if (v46Layout) (it.layoutParams as LinearLayout.LayoutParams).topMargin = dp(if (n == 0) 0 else 8)
                }
            }
            if (pages > 1) {
                ui.add(
                    sosHistoryPage,
                    ui.label("Page ${sosPage + 1} of $pages", 12f, muted = true),
                    8,
                )
                for ((label, delta) in listOf("Newer events" to -1, "Older events" to 1)) ui.add(
                    sosHistoryPage,
                    ui.button(label) {
                            sosPage += delta
                            sosRows = emptyList()
                            renderSosHistory(all)
                        }
                        .apply { isEnabled = sosPage + delta in 0 until pages },
                    8,
                )
            }
        }
        if (route == "SOS details" || sheetShows(sosDetailPage))
            all.firstOrNull { it.messageId == selectedSos }?.let { showSos(it, false) }
    }

    private fun sosMatches(row: Outbound): Boolean {
        if (!v46Layout) return true
        val outcome = when {
            row.deliveredAt != null -> "applied"
            row.quarantined -> "rejected"
            else -> "unknown"
        }
        val query = activityQuery.trim()
        return outcome in activityOutcomes &&
            (query.isEmpty() ||
                listOf(
                    "SOS",
                    if (row.deliveredAt != null) "Command received" else "Delivery pending",
                    shortCommandTime(row.capturedMillis),
                    sosReference(row.messageId),
                    row.messageId,
                ).any { it.contains(query, ignoreCase = true) })
    }

    private fun activityMatches(row: CommandRecord): Boolean {
        val query = activityQuery.trim()
        return instructionOutcomeGroup(row) in activityOutcomes &&
            (query.isEmpty() ||
                listOf(
                    commandTypeLabel(row.operation),
                    commandStateLabel(row.state),
                    shortCommandTime(row.received),
                    row.id,
                    row.reason,
                    row.requested,
                ).any { it.contains(query, ignoreCase = true) })
    }

    private fun sheetShows(page: LinearLayout) = recordSheet?.isShowing == true && recordSheetPage === page

    /** v3: Activity records open in a sheet over Diagnostics; the route remains for deep links. */
    private fun presentRecord(page: LinearLayout, name: String) {
        // #90: a rejection opened from Command access uses the same sheet as Activity.
        if (!v46Layout || route !in setOf("Diagnostics", "Command access")) {
            navigateTo?.invoke(name)
            return
        }
        if (sheetShows(page)) return
        recordSheet?.dismiss()
        val host = page.parent as? ViewGroup ?: return navigateTo?.invoke(name) ?: Unit
        val index = host.indexOfChild(page)
        val params = page.layoutParams
        val shown = page.visibility
        val padding = intArrayOf(page.paddingLeft, page.paddingTop, page.paddingRight, page.paddingBottom)
        host.removeView(page)
        page.visibility = View.VISIBLE
        page.setPadding(0, 0, 0, 0)
        val ui = NativeUi(this)
        // Record cards carry their own padding; a narrower inset keeps values unbroken at large text.
        val inset = ui.px(R.dimen.space_md)
        val body = ui.column().apply { setPadding(inset, dp(4), inset, dp(8)) }
        body.addView(page, LinearLayout.LayoutParams(-1, -2))
        recordSheetPage = page
        recordSheet =
            AlertDialog.Builder(this)
                .setTitle(name)
                .setView(ui.dialogContent(body))
                .setPositiveButton("Close", null)
                .setOnDismissListener {
                    body.removeView(page)
                    page.setPadding(padding[0], padding[1], padding[2], padding[3])
                    page.visibility = shown
                    host.addView(page, index.coerceIn(0, host.childCount), params)
                    recordSheet = null
                    recordSheetPage = null
                }
                .showRefined()
    }

    private fun showSos(row: Outbound, navigate: Boolean = true) {
        val evidence =
            listOf(
                row,
                app.operational.value.health.wifi_connected,
                app.activityVisible || app.operational.value.tracking,
                sosAcknowledgements[row.messageId],
                SosAcknowledgement.enrolled(savedInstallation),
            )
        if (renderedSosEvidence == evidence) {
            if (navigate) presentRecord(sosDetailPage, "SOS details")
            return
        }
        renderedSosEvidence = evidence
        selectedSos = row.messageId
        val ui = NativeUi(this)
        sosDetailPage.removeAllViews()
        // V4.6: the shared app bar owns Back and the title; no duplicate in-page header.
        if (!v46Layout) {
            ui.add(
                sosDetailPage,
                ui.button("‹ SOS event history") { navigateTo?.invoke("SOS event history") }
                    .apply { styleQuiet(this) },
            )
            ui.add(sosDetailPage, ui.label("SOS details", 22f, bold = true), 8)
        }
        val message = Protocol.decodeMessage(row.json)
        val card = ui.card(sosDetailPage, if (v46Layout) 0 else 18, R.color.emergency_surface)
        ui.add(
            card,
            ui.label(
                if (row.deliveredAt == null) "SOS saved on phone" else "SOS received by Command",
                TextRole.Hero,
                R.color.danger,
            ),
        )
        ui.add(card, ui.label(row.messageId, TextRole.Meta).apply { setTextIsSelectable(true) }, 4)
        ui.fact(card, "Created", shortCommandTime(row.capturedMillis)).also {
            ((it.parent as View).layoutParams as LinearLayout.LayoutParams).topMargin = dp(10)
        }
        val facts = ui.card(sosDetailPage)
        ui.fact(
            facts,
            "Location",
            message.fix?.let {
                "%.5f, %.5f".format(java.util.Locale.ROOT, it.latitude, it.longitude)
            } ?: "Unavailable",
        )
        ui.fact(
            facts,
            "Fix age at save",
            message.fix?.let { "${it.fix_age_ms / 1000} s" } ?: "Unknown",
        )
        ui.fact(
            facts,
            "Delivery",
            if (row.deliveredAt != null) "Command received"
            else if (row.quarantined) "Unresolved" else "Pending",
        )
        ui.fact(facts, "Message ACK", row.deliveredAt?.let(::shortUtcTime) ?: "Unconfirmed")
        val acknowledgedAt = sosAcknowledgements[row.messageId]
        ui.fact(
            facts,
            "Operator ACK",
            SosAcknowledgement.shortValue(
                SosAcknowledgement.step(
                    row.deliveredAt != null,
                    acknowledgedAt,
                    SosAcknowledgement.enrolled(savedInstallation),
                ),
                acknowledgedAt,
            ),
        )
        ui.add(
            facts,
            ui.label(
                row.sosDescription(
                    app.operational.value.health.wifi_connected,
                    app.activityVisible || app.operational.value.tracking,
                ),
                TextRole.Caption,
            ),
            10,
        )
        ui.add(sosDetailPage, ui.button("Export evidence") { exportEvidence?.invoke() }, 12)
        if (navigate) presentRecord(sosDetailPage, "SOS details")
    }

    private lateinit var instructionDetailsPage: LinearLayout
    private var exportEvidence: (() -> Unit)? = null
    private var renderedInstruction: CommandRecord? = null
    private var instructionFullExpanded = false

    private fun showInstruction(row: CommandRecord, navigate: Boolean = true) {
        if (selectedInstruction != row.id) instructionFullExpanded = false
        selectedInstruction = row.id
        if (renderedInstruction != row) {
            renderedInstruction = row
            val ui = NativeUi(this)
            instructionDetailsPage.removeAllViews()
            // V4.6: the shared app bar owns Back and the title; no duplicate in-page header.
            if (!v46Layout) {
                ui.add(
                    instructionDetailsPage,
                    ui.button("‹ Command Instructions") { navigateTo?.invoke("Command Instructions") }
                        .apply {
                            styleQuiet(this)
                            setTextColor(getColor(R.color.secondary))
                        },
                )
                ui.add(instructionDetailsPage, ui.label("Instruction details", 22f, bold = true), 12)
            }
            // A status pill hugs its text instead of stretching across the page.
            // Header inside the summary card: type + outcome pill, then the selectable ID.
            val summary = ui.card(instructionDetailsPage, if (v46Layout) 0 else 12)
            val header = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
            header.addView(ui.label(commandTypeLabel(row.operation), TextRole.Heading), LinearLayout.LayoutParams(0, -2, 1f))
            header.addView(
                ui.label(commandStateLabel(row.state), TextRole.Pill).apply { ui.statusPill(this, commandTone(row)) },
                LinearLayout.LayoutParams(-2, -2).apply { marginStart = dp(8) },
            )
            ui.add(summary, header)
            ui.add(summary, ui.label(row.id, TextRole.Meta).apply { setTextIsSelectable(true) }, 4)
            ui.fact(summary, "Received", shortCommandTime(row.received)).also {
                ((it.parent as View).layoutParams as LinearLayout.LayoutParams).topMargin = dp(12)
            }
            ui.fact(summary, "Verification", if (row.trusted) "Authenticated" else "Unverified")
            ui.fact(summary, "Execution", if (row.attempted) "Attempt recorded" else "Unconfirmed")
            ui.fact(summary, "Result ACK", if (row.confirmed) "Confirmed" else "Pending")
            ui.fact(summary, "Authority", row.authority)
            val stages = ui.card(instructionDetailsPage)
            ui.add(stages, ui.label("STAGES", TextRole.Section))
            ui.fact(stages, "Received", shortCommandTime(row.received))
            ui.fact(
                stages,
                "Attempt",
                row.attemptedAt.takeIf { it > 0 }?.let(::shortCommandTime) ?: "Unconfirmed",
            )
            ui.fact(
                stages,
                "Result",
                row.completedAt.takeIf { it > 0 }?.let(::shortCommandTime) ?: "Pending / unknown",
            )
            ui.fact(
                stages,
                "Custody",
                row.confirmedAt.takeIf { it > 0 }?.let(::shortCommandTime) ?: "Unconfirmed",
            )
            ui.add(stages, ui.label(row.reason, TextRole.RowTitle), 12)
            ui.add(
                stages,
                ui.label(
                    commandReasonExplanation(row.reason) ?: commandOutcomeExplanation(row.state),
                    TextRole.Caption,
                ),
                3,
            )
            val idActions = LinearLayout(this)
            idActions.addView(
                ui.button(if (row.trusted) "Copy instruction ID" else "Copy security event ID") {
                    getSystemService(android.content.ClipboardManager::class.java)
                        .setPrimaryClip(
                            android.content.ClipData.newPlainText(
                                if (row.trusted) "Instruction ID" else "Security event ID",
                                row.id,
                            )
                        )
                    Toast.makeText(this, "ID copied", Toast.LENGTH_SHORT).show()
                },
                LinearLayout.LayoutParams(0, -2, 1f),
            )
            idActions.addView(
                ui.button("Export evidence") { exportEvidence?.invoke() },
                LinearLayout.LayoutParams(0, -2, 1f).apply { marginStart = dp(8) },
            )
            ui.equalHeights(idActions)
            ui.add(instructionDetailsPage, idActions, 12)
            if (
                row.operation == "alert" &&
                    row.trusted &&
                    row.state in listOf("output_attempted", "alert_blocked", "unknown")
            )
                ui.add(
                    instructionDetailsPage,
                    ui.button("Acknowledge / Stop Alert") {
                        app.workScope.launch { app.acknowledgePhoneAlert(row.id) }
                    },
                    8,
                )
            if (
                row.trusted &&
                    row.operation == "alert" &&
                    row.state in
                        listOf(
                            "output_attempted",
                            "alert_blocked",
                            "unknown",
                            "recipient_acknowledged",
                        )
            )
                ui.add(
                    instructionDetailsPage,
                    ui.button("Stop output") {
                        app.workScope.launch { app.stopPhoneAlertOutput(row.id) }
                    },
                    8,
                )
            // Full canonical record: a quiet disclosure into a readable, selectable card.
            val full =
                ui.card(instructionDetailsPage, 8).apply {
                    ui.add(this, ui.label(commandInstructionDetails(row), TextRole.Caption).apply {
                        setTextIsSelectable(true)
                        setLineSpacing(dp(3).toFloat(), 1f)
                    })
                    visibility = if (instructionFullExpanded) View.VISIBLE else View.GONE
                }
            val toggle = ui.button("Full record") {
                instructionFullExpanded = !instructionFullExpanded
                full.visibility = if (instructionFullExpanded) View.VISIBLE else View.GONE
            }.apply { ui.quiet(this) }
            instructionDetailsPage.addView(toggle, instructionDetailsPage.indexOfChild(full),
                LinearLayout.LayoutParams(-2, -2).apply { topMargin = dp(4) })
        }
        if (navigate) presentRecord(instructionDetailsPage, "Instruction details")
    }

    /** Compose the PDF's native destinations around the existing operational controls. */
    private fun installReferenceScreens(
        root: LinearLayout,
        navigation: LinearLayout,
        pageContainer: LinearLayout,
        routes: MutableMap<String, LinearLayout>,
        tabs: Map<String, Button>,
        enrollment: LinearLayout,
        console: LinearLayout,
        phoneAlertActions: LinearLayout,
        saveButton: Button,
        cancelButton: Button,
        appearance: Button,
        adaptive: Switch,
        policyStatus: TextView,
        retryButton: Button,
        exportButton: Button,
        navigate: (String) -> Unit,
    ) {
        val ui = NativeUi(this)
        fun detach(view: View) {
            (view.parent as? ViewGroup)?.removeView(view)
        }
        fun title(page: LinearLayout, name: String) {
            val heading = ui.label(name, 22f, bold = true)
            if (Build.VERSION.SDK_INT >= 28) {
                heading.isAccessibilityHeading = true
                page.accessibilityPaneTitle = name
            }
            ui.add(page, heading, 8)
        }
        fun newPage(name: String, parent: String): LinearLayout {
            routeParents[name] = parent
            val page = ui.column().apply { setPadding(dp(20), 0, dp(20), dp(24)) }
            routes[name] = page
            pageContainer.addView(page)
            ui.add(
                page,
                ui.button("‹ $parent") { navigate(parent) }
                    .apply {
                        styleQuiet(this)
                        setTextColor(getColor(R.color.secondary))
                    },
            )
            title(page, name)
            return page
        }
        fun menu(page: LinearLayout, name: String, subtitle: String) {
            ui.menu(page, name, subtitle) { navigate(name) }
        }
        fun moveAll(from: LinearLayout, to: LinearLayout) {
            val children = (0 until from.childCount).map { from.getChildAt(it) }
            children.forEach { ui.add(to, it, 4) }
        }
        fun labeledField(parent: LinearLayout, caption: String, input: EditText) {
            val heading = ui.label(caption, 12f, muted = true).apply { labelFor = input.id }
            ui.add(parent, heading, 8)
            ui.add(parent, input)
        }
        fun formActions(page: LinearLayout) {
            ui.add(
                page,
                ui.button("Save") { saveButton.performClick() }
                    .apply { ui.style(this, primary = true) },
                16,
            )
            ui.add(
                page,
                ui.button("Cancel") {
                    cancelButton.performClick()
                    navigate(routeParents[route] ?: "Settings")
                },
                8,
            )
        }
        // Capture retained diagnostic sections before rebuilding the destination roots.
        val healthPanel = healthRows.values.first().parent as LinearLayout
        val healthDetails = sectionBodies.getValue("Health details")
        val technical = sectionBodies.getValue("Advanced technical evidence")
        val alertPanel = sectionBodies.getValue("Phone Alerts")
        val filters = sectionBodies.getValue("Filters")
        val policyDetails = sectionBodies.getValue("Policy details")
        detach(filters)
        val themeToggle =
            routes.getValue("Tracking").let { page ->
                page.findViewById<Button>(R.id.tracking_appearance)
            }
        // The shared app header never competes with the party identity or screen title.
        val header =
            LinearLayout(this).apply {
                gravity = android.view.Gravity.CENTER_VERTICAL
                setPadding(dp(20), dp(8), dp(12), dp(6))
                addView(
                    ui.label("GNSS Tracker", 23f, bold = true),
                    LinearLayout.LayoutParams(0, -2, 1f),
                )
            }
        headerThemeToggle = themeToggle
        header.minimumHeight = dp(62)
        detach(themeToggle)
        header.addView(themeToggle, LinearLayout.LayoutParams(dp(48), -2))
        root.addView(header, 0)
        fun addRoute(name: String, parent: String, body: LinearLayout): LinearLayout {
            val page = newPage(name, parent)
            body.visibility = View.VISIBLE
            (0 until body.childCount)
                .map { body.getChildAt(it) }
                .filterIsInstance<Button>()
                .forEach { action ->
                    ui.style(
                        action,
                        primary = action.text == "Authorize Command",
                        danger = action.text == "Disable remote control locally",
                    )
                }
            moveAll(body, page)
            return page
        }
        // Root pages consist only of the operator's next destinations.
        for (name in listOf("Settings", "Diagnostics")) routes.getValue(name).removeAllViews()
        val settings = routes.getValue("Settings")
        settings.setPadding(dp(20), 0, dp(20), dp(24))
        title(settings, "Settings")
        menu(settings, "Party & Command", "Identity, connection and trust")
        val accessEntry =
            ui.menu(settings, "Command access", "Loading…") { navigate("Command access") }
        menu(settings, "Tracking & GNSS", "Reporting interval and storage policy")
        menu(settings, "Field readiness", "Permissions and battery")
        menu(settings, "Appearance & SOS", "Theme and emergency controls")
        menu(settings, "Advanced settings", "Device identity and Command access")
        val party = newPage("Party & Command", "Settings")
        val identity = ui.card(party, 18)
        ui.add(identity, ui.label("PARTY", 11f, muted = true, bold = true))
        partySummary = ui.label("Loading…", 18f, bold = true)
        ui.add(identity, partySummary)
        ui.add(identity, ui.button("Edit party") { navigate("Edit connection") }, 4)
        val connection = ui.card(party)
        ui.add(connection, ui.label("COMMAND", 11f, muted = true, bold = true))
        connectionSummary = ui.label("Loading…", 17f, bold = true)
        ui.add(connection, connectionSummary)
        ui.add(connection, commandTrust)
        partyAck = ui.label("Message ACK · Unknown", 12f, muted = true)
        partyAuthenticated = ui.label("Authenticated contact · Unknown", 12f, muted = true)
        ui.add(connection, partyAck)
        ui.add(connection, partyAuthenticated)
        ui.add(party, ui.button("Edit connection") { navigate("Edit connection") }, 16)
        ui.add(
            party,
            ui.button("Change trusted Command") { navigate("Change trusted Command") }
                .apply { ui.style(this, danger = true) },
            8,
        )
        menu(party, "Command trust", "Authority and authenticated contact")
        val editConnection = newPage("Edit connection", "Party & Command")
        val form = ui.card(editConnection, 18)
        labeledField(form, "Party ID", partyId)
        labeledField(form, "Party name", partyName)
        labeledField(form, "Command address", endpoint)
        formActions(editConnection)
        ui.add(editConnection, settingsFeedback, 8)
        val intervalFeedback = ui.label("", 13f, muted = true)
        settingsFeedback.addTextChangedListener(
            object : android.text.TextWatcher {
                override fun beforeTextChanged(
                    s: CharSequence?,
                    start: Int,
                    count: Int,
                    after: Int,
                ) {}

                override fun afterTextChanged(s: android.text.Editable?) {}

                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {
                    intervalFeedback.text = s
                }
            }
        )
        val policyPage = newPage("Tracking & GNSS", "Settings")
        val intervalCard = ui.card(policyPage, 18)
        ui.add(intervalCard, ui.label("REPORTING INTERVAL", 11f, muted = true, bold = true))
        policyLocal = ui.fact(intervalCard, "Phone interval", "Loading…")
        policyApplied = ui.fact(intervalCard, "Applied interval", "Unknown")
        policyRequested = ui.fact(intervalCard, "Command request", "Unknown")
        ui.add(intervalCard, ui.button("Change interval") { navigate("Reporting interval") }, 10)
        val intervalPage = newPage("Reporting interval", "Tracking & GNSS")
        labeledField(ui.card(intervalPage, 18), "Phone interval · seconds", interval)
        formActions(intervalPage)
        ui.add(intervalPage, intervalFeedback, 8)
        val adaptiveCard = ui.card(policyPage)
        ui.add(adaptiveCard, ui.label("GNSS STORAGE", 11f, muted = true, bold = true))
        adaptive.text = "Adaptive storage"
        adaptive.setTextColor(getColor(R.color.ink))
        adaptive.textSize = 16f
        adaptive.switchPadding = dp(16)
        // Native checked semantics plus the adjacent policy status expose ON/OFF without
        // squeezing scaled state text into Android's fixed-width switch thumb.
        adaptive.showText = false
        ui.add(adaptiveCard, adaptive, 6)
        ui.add(
            adaptiveCard,
            ui.label("Future observations only. History is unchanged.", 12f, muted = true),
            4,
        )
        ui.add(adaptiveCard, policyStatus, 4)
        addRoute("Policy details", "Tracking & GNSS", policyDetails)
        menu(policyPage, "Policy details", "Revision and requested / applied evidence")
        val readinessPage = newPage("Field readiness", "Settings")
        fun readinessCard(name: String, actions: List<Button>): TextView {
            val card = ui.card(readinessPage)
            ui.add(card, ui.label(name, 16f, bold = true))
            val value = ui.label("Checking…", 13f, muted = true)
            ui.add(card, value, 4)
            actions.forEach { action ->
                ui.style(action)
                ui.add(card, action, 8)
            }
            return value
        }
        locationReadiness = readinessCard("Location", listOf(locationAction, gpsAction))
        notificationReadiness = readinessCard("Notifications", listOf(notificationAction))
        batteryReadiness =
            readinessCard("Battery & background", listOf(saverAction, backgroundAction))
        serviceReadiness = readinessCard("Tracking service", emptyList())
        ui.add(
            readinessPage,
            ui.label("Android may limit background tracking and alerts.", 12f, muted = true),
            12,
        )
        val appearancePage = newPage("Appearance & SOS", "Settings")
        val appearanceCard = ui.card(appearancePage, 18)
        ui.add(appearanceCard, ui.label("Appearance", 16f, bold = true))
        ui.style(appearance)
        ui.add(appearanceCard, appearance, 8)
        val shortcut = ui.card(appearancePage)
        ui.add(shortcut, ui.label("Volume shortcut", 16f, bold = true))
        keyOption.text = "Enable volume-up SOS"
        keyOption.textSize = 14f
        ui.add(shortcut, keyOption, 8)
        ui.add(shortcut, ui.label("3 presses in 1.5 s · App open and unlocked", 12f, muted = true))
        val hold = ui.card(appearancePage)
        ui.fact(hold, "SOS hold", "1.2 seconds")
        ui.add(hold, ui.label("Release early to cancel.", 12f, muted = true))
        val advancedSettings = newPage("Advanced settings", "Settings")
        menu(advancedSettings, "Command access", "Authorize or disable remote control")
        menu(advancedSettings, "Command trust", "Phone identity and trust evidence")
        val access = newPage("Command access", "Advanced settings")
        val accessCard = ui.card(access, 18)
        val accessTitle = ui.label("Loading…", 20f, bold = true)
        val accessSubtitle = ui.label("", 14f, muted = true)
        ui.add(accessCard, accessTitle)
        ui.add(accessCard, accessSubtitle, 8)
        val accessAddress = ui.fact(ui.card(access), "Command address", "Loading…")
        val primaryAccess =
            ui.button("Set up Command access") {
                    if (accessTitle.text in listOf("Contact verified", "Contact unavailable"))
                        navigate("Identity & verification details")
                    else navigate("Compare this phone")
                }
                .apply { ui.style(this, primary = true) }
        ui.add(access, primaryAccess, 16)
        menu(
            access,
            "Identity & verification details",
            "Public identities and authenticated evidence",
        )
        val disableAccess =
            ui.button("Disable remote control locally") {
                AlertDialog.Builder(this)
                    .setTitle("Disable remote control?")
                    .setMessage(
                        "New remote instructions will be unavailable. Pending results are retained."
                    )
                    .setNegativeButton("Cancel", null)
                    .setPositiveButton("Disable") { _, _ ->
                        scope.launch {
                            withContext(Dispatchers.IO) { app.commandControl.disable() }
                        }
                    }
                    .showRefined()
            }
        ui.add(access, disableAccess, 8)
        ui.add(
            access,
            ui.button("How to authorize this Command") { navigate("Compare this phone") },
            8,
        )
        fun publicCopy(label: String, value: () -> String?) =
            ui.button(label) {
                value()?.let { id ->
                    (getSystemService(CLIPBOARD_SERVICE) as android.content.ClipboardManager)
                        .setPrimaryClip(android.content.ClipData.newPlainText(label, id))
                }
            }
        val compare = newPage("Compare this phone", "Command access")
        val steps = ui.card(compare, 18)
        ui.add(steps, ui.label("On the Command computer", 18f, bold = true))
        ui.add(
            steps,
            ui.label("Open http://127.0.0.1:8081 → Phone controls → select this phone.", 15f),
            8,
        )
        val phoneSetup = ui.label("Loading phone ID…", 16f).apply { setTextIsSelectable(true) }
        ui.add(ui.card(compare), phoneSetup)
        ui.add(compare, publicCopy("Copy phone ID") { savedInstallation?.deviceId }, 8)
        ui.add(
            compare,
            ui.label(
                "Compare the full phone ID, then choose Enroll remote control on Command. Transfer the per-phone credential privately.",
                14f,
            ),
            12,
        )
        ui.add(
            compare,
            ui.button("I have the private credential") { navigate("Enter credential") }
                .apply { ui.style(this, primary = true) },
            16,
        )
        val entry = newPage("Enter credential", "Compare this phone")
        ui.add(
            entry,
            ui.label("Transfer the per-phone credential privately from Phone controls.", 15f),
            18,
        )
        val secretInput =
            EditText(this).apply {
                id = View.generateViewId()
                hint = "Private credential"
                inputType =
                    android.text.InputType.TYPE_CLASS_TEXT or
                        android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD
                importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
                setSaveEnabled(false)
                minHeight = dp(56)
            }
        ui.input(secretInput)
        enrollmentInput = secretInput
        labeledField(entry, "Private enrollment credential", secretInput)
        val entryError = ui.label("", 14f)
        ui.add(
            entry,
            ui.label(
                "Private authorization secret. Never include it in screenshots or diagnostics.",
                14f,
                muted = true,
            ),
            8,
        )
        val review = newPage("Review authorization", "Enter credential")
        val reviewIdentity = ui.label("", 16f).apply { setTextIsSelectable(true) }
        ui.add(ui.card(review, 18), reviewIdentity)
        ui.add(
            review,
            ui.label(
                "Compare the full Command ID with This Command ID in Phone controls. A matching public ID alone does not prove trust.",
                15f,
            ),
            12,
        )
        ui.add(
            entry,
            ui.button("Review authorization") {
                    try {
                        val parsed = ControlCrypto.parseCredential(secretInput.text.toString())
                        require(parsed.device == savedInstallation?.deviceId) { "phone" }
                        enrollmentSecret = parsed
                        secretInput.text.clear()
                        entryError.text = ""
                        reviewIdentity.text =
                            "Command ID from credential\n${parsed.authority}\n\nThis phone ID\n${parsed.device}\n\nThis phone ID matches the credential."
                        navigate("Review authorization")
                    } catch (_: Exception) {
                        enrollmentSecret = null
                        entryError.text =
                            "Credential invalid or for a different phone. Check the phone ID and private credential."
                    }
                }
                .apply { ui.style(this, primary = true) },
            16,
        )
        ui.add(entry, entryError, 8)
        ui.add(
            review,
            ui.button("Continue") {
                    val key = enrollmentSecret
                    if (key == null) {
                        navigate("Enter credential")
                        return@button
                    }
                    AlertDialog.Builder(this)
                        .setTitle("Authorize remote control?")
                        .setMessage(
                            "Only authorize after comparing the phone and Command IDs directly on your Command computer. Allows reporting, adaptive storage, Sync, phone alerts and OS-permitted tracking controls. Saved data stays on this phone."
                        )
                        .setNegativeButton("Cancel") { _, _ -> enrollmentSecret = null }
                        .setPositiveButton("Authorize Command") { _, _ ->
                            val approved = enrollmentSecret
                            if (approved == null) {
                                entryError.text =
                                    "Private credential cleared. Enter it again to authorize."
                                navigate("Enter credential")
                                return@setPositiveButton
                            }
                            enrollmentSecret = null
                            scope.launch {
                                try {
                                    withContext(Dispatchers.IO) {
                                        app.commandControl.bind(approved) {
                                            app.controlKeys.save(approved)
                                        }
                                    }
                                    navigate("Command access")
                                } catch (_: Exception) {
                                    entryError.text =
                                        "Authorization failed. Check phone identity and secure key storage."
                                    navigate("Enter credential")
                                }
                            }
                        }
                        .showRefined()
                }
                .apply { ui.style(this, primary = true) },
            16,
        )
        ui.add(
            review,
            ui.button("Cancel") {
                enrollmentSecret = null
                navigate("Command access")
            },
            8,
        )
        val details = newPage("Identity & verification details", "Command access")
        val detailsIdentity = ui.label("Loading…", 15f).apply { setTextIsSelectable(true) }
        ui.add(ui.card(details, 18), detailsIdentity)
        val copyAuthority = publicCopy("Copy Command ID") { savedInstallation?.controlAuthority }
        ui.add(details, copyAuthority, 8)
        ui.add(details, publicCopy("Copy phone ID") { savedInstallation?.deviceId }, 8)
        val contactDetails = ui.label("", 14f)
        ui.add(ui.card(details), contactDetails)
        val moreEvidence = ui.column().apply { visibility = View.GONE }
        ui.add(
            moreEvidence,
            ui.label("", 14f).also { evidence ->
                commandTrustEvidence.addTextChangedListener(
                    object : android.text.TextWatcher {
                        override fun beforeTextChanged(
                            s: CharSequence?,
                            start: Int,
                            count: Int,
                            after: Int,
                        ) {}

                        override fun onTextChanged(
                            s: CharSequence?,
                            start: Int,
                            before: Int,
                            count: Int,
                        ) {
                            evidence.text = s
                        }

                        override fun afterTextChanged(s: android.text.Editable?) {}
                    }
                )
            },
        )
        ui.add(
            details,
            ui.button("More evidence & rejection reasons") {
                moreEvidence.visibility =
                    if (moreEvidence.visibility == View.VISIBLE) View.GONE else View.VISIBLE
            },
            8,
        )
        ui.add(details, moreEvidence, 8)
        refreshCommandAccess = {
            val state = savedInstallation
            val evidence = app.commandControl.contact
            val label = commandContactLabel(state, evidence, SystemClock.elapsedMillis())
            copyAuthority.isEnabled = state?.controlAuthority != null
            accessTitle.text = label
            accessSubtitle.text =
                when (label) {
                    "Not enrolled" -> "Authorize this Command to control this phone."
                    "Credential enrolled" -> "Waiting for authenticated contact."
                    "Contact verified" -> "Authenticated response received."
                    "Contact unavailable" ->
                        if (
                            evidence?.takeIf { state != null && it.matches(state) }?.receivedUtc !=
                                null ||
                                (state?.controlLastSuccess != null &&
                                    state.controlLastGeneration == state.endpointGeneration)
                        )
                            "Previously verified. Waiting to reconnect."
                        else "Current authenticated contact unavailable."
                    "Authentication failed" -> "Check Command identity and enrollment."
                    "Disabled on this phone" -> "New remote instructions are disabled."
                    else -> "Reading local storage…"
                }
            primaryAccess.text =
                when (label) {
                    "Not enrolled" -> "Set up Command access"
                    "Credential enrolled" -> "View setup steps"
                    "Authentication failed" -> "Review enrollment"
                    "Disabled on this phone" -> "Authorize Command"
                    else -> "View verification details"
                }
            accessEntry.contentDescription = "Command access. $label. Open"
            (accessEntry.getChildAt(0) as? LinearLayout)?.let { column ->
                (column.getChildAt(1) as? TextView)?.text = label
            }
            accessAddress.text = state?.endpoint?.ifBlank { "Not configured" } ?: "Unknown"
            disableAccess.visibility =
                if (state?.controlEnrollment != null) View.VISIBLE else View.GONE
            phoneSetup.text = "This phone ID\n${state?.deviceId ?: "Unknown"}"
            detailsIdentity.text =
                "Authorized Command ID\n${state?.controlAuthority ?: "Not enrolled"}\n\nThis phone ID\n${state?.deviceId ?: "Unknown"}\n\nSaved Command address\n${state?.endpoint?.ifBlank { "Not configured" } ?: "Unknown"}"
            val matching = state?.let { st -> evidence?.takeIf { it.matches(st) } }
            val last =
                matching?.receivedUtc
                    ?: state?.controlLastSuccess?.takeIf {
                        state.controlLastGeneration == state.endpointGeneration
                    }
            val age =
                matching?.receivedElapsed?.let {
                    (SystemClock.elapsedMillis() - it).coerceAtLeast(0) / 1000
                }
            val previousBinding =
                state?.controlLastSuccess?.takeIf {
                    state.controlLastGeneration != state.endpointGeneration
                }
            accessLastVerified?.text = "${last?.let(::utc) ?: "None for this binding"}${age?.let { " · $it s ago" } ?: ""}"
            accessPreviousVerified?.let { note ->
                note.text = previousBinding?.let { "Previous binding: ${utc(it)} · historical only" }.orEmpty()
                note.visibility = if (previousBinding == null) View.GONE else View.VISIBLE
            }
            contactDetails.text =
                "Current state: $label\nLast verified response: ${last?.let(::utc) ?: "None for this binding"}${age?.let { " · $it s ago" } ?: ""}${previousBinding?.let { "\nPrevious binding response: ${utc(it)} · historical only" } ?: ""}\nContact is current for 30 s after a verified response, and unconfirmed after restart until a new one. Wi-Fi, enrollment and GNSS delivery do not prove it."
        }
        val trust = newPage("Command trust", "Party & Command")
        ui.add(ui.card(trust, 18), commandTrustEvidence)
        val change = newPage("Change trusted Command", "Party & Command")
        val currentCommand = ui.card(change, 18)
        ui.add(currentCommand, ui.label("CURRENT COMMAND", 11f, muted = true, bold = true))
        changeCurrent = ui.label("Loading…", 17f, bold = true)
        ui.add(currentCommand, changeCurrent)
        val proposed = ui.card(change)
        ui.add(proposed, ui.label("COMMAND TO ENROLL", 11f, muted = true, bold = true))
        val proposedAddress =
            ui.label(endpoint.text.toString().ifBlank { "Not configured" }, 17f, bold = true)
        ui.add(proposed, proposedAddress)
        endpoint.addTextChangedListener(
            object : android.text.TextWatcher {
                override fun beforeTextChanged(
                    s: CharSequence?,
                    start: Int,
                    count: Int,
                    after: Int,
                ) {}

                override fun afterTextChanged(s: android.text.Editable?) {}

                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {
                    proposedAddress.text = s?.takeIf { it.isNotBlank() } ?: "Not configured"
                }
            }
        )
        ui.add(proposed, ui.button("Edit address") { navigate("Edit connection") }, 8)
        ui.add(
            ui.card(change),
            ui.label(
                "Saved messages and phone identity are retained. Remote control must be authorized again.",
                14f,
            ),
        )
        ui.add(
            change,
            ui.button("Confirm change") {
                    AlertDialog.Builder(this)
                        .setTitle("Change trusted Command?")
                        .setMessage(
                            "Clear remote-control authorization and the reporting override? Saved observations remain on this phone."
                        )
                        .setNegativeButton("Cancel", null)
                        .setPositiveButton("Re-enroll") { _, _ -> save(reenroll = true) }
                        .showRefined()
                }
                .apply { ui.style(this, danger = true) },
            16,
        )
        ui.add(change, ui.button("Cancel") { navigate("Party & Command") }, 8)
        val diagnostics = routes.getValue("Diagnostics")
        diagnostics.setPadding(dp(20), 0, dp(20), dp(24))
        title(diagnostics, "Diagnostics")
        ui.add(diagnostics, ui.label("DEVICE HEALTH", 11f, muted = true, bold = true), 18)
        ui.add(diagnostics, healthPanel, 6)
        menu(diagnostics, "Command Instructions", "Received instructions and outcomes")
        menu(diagnostics, "Phone Alerts", "Output and human acknowledgement")
        menu(diagnostics, "Saved data & sync", "Backlog, receipt and storage")
        menu(diagnostics, "Diagnostic tools", "Recovery, export and button test")
        addRoute("Command Instructions", "Diagnostics", console)
        addRoute("Instruction filters", "Command Instructions", filters)
        val consolePage = routes.getValue("Command Instructions")
        ui.add(consolePage, ui.button("Filters") { navigate("Instruction filters") })
        val chips = LinearLayout(this)
        for ((label, position) in
            listOf("All" to 0, "Applied" to 2, "Blocked" to 3, "Pending" to 1)) {
            chips.addView(
                ui.button(label) {
                        consoleFilters.getValue("Command outcome").setSelection(position)
                    }
                    .apply {
                        textSize = 12f
                        setPadding(dp(4), dp(8), dp(4), dp(8))
                    },
                LinearLayout.LayoutParams(0, -2, 1f).apply { rightMargin = dp(4) },
            )
        }
        consolePage.addView(chips, 2)
        instructionDetailsPage = newPage("Instruction details", "Command Instructions")
        addRoute("Phone Alerts", "Diagnostics", alertPanel)
        menu(
            routes.getValue("Phone Alerts"),
            "Command Instructions",
            "Open a recorded alert for details",
        )
        val savedData = newPage("Saved data & sync", "Diagnostics")
        val totals = ui.card(savedData, 18)
        ui.add(totals, ui.label("SAVED OBSERVATIONS", 11f, muted = true, bold = true))
        pendingDetail = ui.fact(totals, "Pending", "Unknown")
        deliveredDetail = ui.fact(totals, "Command ACKed", "Unknown")
        unresolvedDetail = ui.fact(totals, "Unresolved", "Unknown")
        val ack = ui.card(savedData)
        ui.add(ack, ui.label("LAST COMMAND ACK", 11f, muted = true, bold = true))
        ackDetail = ui.label("Unknown", 14f)
        ui.add(ack, ackDetail)
        ui.add(savedData, ui.button("Retry saved messages") { retryButton.performClick() }, 16)
        ui.add(
            savedData,
            ui.label("Message receipt and Command reconstruction are separate.", 12f, muted = true),
            8,
        )
        menu(savedData, "Storage health", "Room and delivery evidence")
        addRoute("Storage health", "Saved data & sync", healthDetails)
        val toolsPage =
            newPage("Diagnostic tools", "Diagnostics").apply { id = R.id.diagnostic_tools }
        ui.style(retryButton)
        ui.style(exportButton)
        ui.add(toolsPage, retryButton, 18)
        exportButton.text = "Export diagnostic ZIP"
        ui.add(toolsPage, exportButton, 8)
        ui.add(toolsPage, exportStatus, 4)
        menu(toolsPage, "Physical Button Test", "Inspect foreground key events")
        menu(toolsPage, "Advanced logs", "Technical device evidence")
        menu(toolsPage, "SOS event history", "Delivery and Command acknowledgement")
        addRoute("Advanced logs", "Diagnostic tools", technical)
        sosHistoryPage = newPage("SOS event history", "Diagnostic tools")
        sosDetailPage = newPage("SOS details", "SOS event history")
        ui.add(routes.getValue("Advanced logs"), sosDetails)
        val physical = newPage("Physical Button Test", "Diagnostic tools")
        physicalButtonPanel.visibility = View.VISIBLE
        // Preserve the real test controller; compact its instructions and controls.
        val physicalChildren =
            (0 until physicalButtonPanel.childCount).map { physicalButtonPanel.getChildAt(it) }
        physicalChildren
            .filterIsInstance<TextView>()
            .filter { it !== physicalButtonStatus && it !== physicalButtonSummary && it !is Button }
            .forEach { physicalButtonPanel.removeView(it) }
        ui.add(physical, physicalButtonStatus, 18)
        ui.add(
            ui.card(physical),
            ui.label(
                "Press a hardware key while this screen is open. SOS key shortcut is paused during the test.",
                13f,
                muted = true,
            ),
        )
        ui.style(physicalButtonStart, primary = true)
        ui.style(physicalButtonStop)
        ui.add(physical, physicalButtonStart, 12)
        ui.add(physical, physicalButtonStop, 8)
        physicalChildren
            .filterIsInstance<Button>()
            .filter { it !== physicalButtonStart && it !== physicalButtonStop }
            .forEach {
                ui.style(it)
                ui.add(physical, it, 8)
            }
        ui.add(physical, physicalButtonSummary, 8)
        ui.add(physical, physicalButtonPanel, 8)
        ui.add(physical, ui.button("Export test results") { exportButton.performClick() }, 8)
        exportEvidence = { exportButton.performClick() }
        // Tracking has a fixed order in every operational state.
        val tracking = routes.getValue("Tracking")
        tracking.removeAllViews()
        tracking.setPadding(dp(20), dp(4), dp(20), dp(16))
        val phone = ui.card(tracking, 0)
        identityName = ui.label("Loading phone…", 18f, bold = true)
        identityMeta = ui.label("Party", 12f, muted = true)
        phone.setPadding(dp(10), dp(7), dp(10), dp(7))
        identityName.setPadding(0, 0, 0, 0)
        identityMeta.setPadding(0, 0, 0, 0)
        val identityRow =
            LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        identityBadge =
            ui.label("?", 16f, bold = true).apply {
                gravity = android.view.Gravity.CENTER
                background = ui.surface(R.color.positive_surface, 18)
                setTextColor(getColor(R.color.accent))
            }
        identityRow.addView(
            identityBadge,
            LinearLayout.LayoutParams(dp(34), dp(34)).apply { rightMargin = dp(12) },
        )
        identityRow.addView(
            ui.column().apply {
                addView(identityName)
                addView(identityMeta)
            },
            LinearLayout.LayoutParams(0, -2, 1f),
        )
        ui.add(phone, identityRow)
        val pills = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        detach(trackingSummary)
        detach(commandSummary)
        ui.pill(trackingSummary)
        ui.pill(commandSummary)
        pills.addView(trackingSummary, LinearLayout.LayoutParams(-2, -2))
        pills.addView(
            commandSummary,
            LinearLayout.LayoutParams(-2, -2).apply { leftMargin = dp(8) },
        )
        ui.add(tracking, pills, 12)
        val fix = ui.card(tracking, 14)
        ui.add(fix, ui.label("GNSS", 11f, muted = true, bold = true))
        val fixRow = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        detach(gnssSummary)
        gnssSummary.background = null
        gnssSummary.setPadding(0, dp(4), 0, dp(4))
        gnssSummary.textSize = 19f
        gnssSummary.setTypeface(null, android.graphics.Typeface.BOLD)
        fixRow.addView(gnssSummary, LinearLayout.LayoutParams(0, -2, 1f))
        fixAccuracy = ui.label("— m", 18f, bold = true)
        fixRow.addView(fixAccuracy)
        ui.add(fix, fixRow)
        fixAge = ui.label("Waiting for GNSS", 12f, muted = true)
        ui.add(fix, fixAge)
        val observations = ui.card(tracking, 14)
        ui.add(observations, ui.label("SAVED OBSERVATIONS", 11f, muted = true, bold = true))
        val metrics = LinearLayout(this)
        fun metric(caption: String): TextView {
            val column = ui.column()
            val value = ui.label("—", 25f, bold = true)
            column.addView(value)
            column.addView(ui.label(caption, 12f, muted = true))
            metrics.addView(column, LinearLayout.LayoutParams(0, -2, 1f))
            return value
        }
        pendingMetric = metric("Pending")
        deliveredMetric = metric("Command ACKed")
        ui.add(observations, metrics, 6)
        ui.add(observations, historyProgressBar, 10)
        historyProgressBar.layoutParams.height = dp(4)
        lastAckLabel = ui.label("Last ACK · Unknown", 10f, muted = true)
        ui.add(observations, lastAckLabel, 6)
        // Secondary sync and primary start/stop never move with banners.
        val actions = LinearLayout(this)
        trackingActions = actions
        detach(syncNowButton)
        detach(startButton)
        ui.style(syncNowButton)
        syncNowButton.minHeight = dp(if (resources.configuration.fontScale > 1.25f) 72 else 48)
        ui.style(startButton, primary = true)
        actions.addView(syncNowButton, LinearLayout.LayoutParams(0, -2, 1f))
        actions.addView(
            startButton,
            LinearLayout.LayoutParams(0, -2, 1f).apply { leftMargin = dp(12) },
        )
        ui.add(tracking, actions, 18)
        ui.add(tracking, cancelStartButton, 4)
        trackingError.textSize = 13f
        trackingError.setPadding(dp(12), dp(10), dp(12), dp(10))
        trackingError.background = ui.surface(R.color.emergency_surface)
        trackingContext =
            ui.label("", 13f).apply {
                visibility = View.GONE
                setPadding(dp(12), dp(10), dp(12), dp(10))
                background = ui.surface(R.color.secondary_surface)
            }
        ui.add(tracking, trackingContext, 12)
        ui.add(tracking, trackingError, 8)
        ui.add(tracking, phoneAlertActions, 6)
        // Read-only extra telemetry belongs to Diagnostics, never the routine dashboard.
        ui.add(routes.getValue("Advanced logs"), readiness)
        ui.add(routes.getValue("Advanced logs"), batterySummary)
        ui.add(routes.getValue("Storage health"), historySummary)
        ui.add(routes.getValue("Storage health"), historyProgressLabel)
        ui.add(routes.getValue("Command trust"), diagnosticTrust)
        ui.add(routes.getValue("Policy details"), reportingPolicy)
        emergencyDock.background = null
        emergencyDock.setPadding(dp(20), dp(6), dp(20), dp(8))
        val dockChildren = (0 until emergencyDock.childCount).map { emergencyDock.getChildAt(it) }
        emergencyDock.removeAllViews()
        val dock = ui.card(emergencyDock, 0, R.color.emergency_surface)
        dock.setPadding(dp(14), dp(10), dp(14), dp(10))
        ui.add(
            dock,
            ui.label("SOS", 16f, bold = true).apply {
                setTextColor(getColor(R.color.danger))
                setPadding(0, 0, 0, 0)
            },
        )
        sosStatus.textSize = 12f
        sosStatus.minHeight = dp(if (resources.configuration.fontScale > 1.25f) 52 else 20)
        sosStatus.setPadding(0, 0, 0, dp(2))
        dockChildren.forEach { ui.add(dock, it) }
        (dockChildren.last().layoutParams as LinearLayout.LayoutParams).height = dp(2)
        tabs.forEach { (name, tab) ->
            tab.textSize = 13f
            tab.backgroundTintList = null
            tab.background =
                android.graphics.drawable.StateListDrawable().apply {
                    addState(
                        intArrayOf(android.R.attr.state_selected),
                        ui.surface(R.color.positive_surface, 12),
                    )
                    addState(
                        intArrayOf(),
                        android.graphics.drawable.ColorDrawable(android.graphics.Color.TRANSPARENT),
                    )
                }
        }
        navigation.setPadding(dp(12), dp(8), dp(12), dp(8))
        navigation.setBackgroundColor(getColor(R.color.surface))
        // Preserve immediate access to the same two controls when enlarged type or a short
        // landscape viewport needs the facts to scroll. Ordinary portrait follows the reference.
        val pinActions =
            resources.configuration.fontScale > 1.25f ||
                resources.configuration.orientation ==
                    android.content.res.Configuration.ORIENTATION_LANDSCAPE
        if (pinActions) {
            detach(actions)
            root.addView(
                actions,
                root.indexOfChild(emergencyDock),
                LinearLayout.LayoutParams(-1, -2).apply {
                    leftMargin = dp(20)
                    rightMargin = dp(20)
                    topMargin = dp(4)
                    bottomMargin = dp(4)
                },
            )
            if (
                resources.configuration.orientation ==
                    android.content.res.Configuration.ORIENTATION_LANDSCAPE
            ) {
                // Share a single short footer in landscape so alerts, tracking actions and
                // deliberate SOS remain reachable without consuming the entire viewport.
                val footer =
                    LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
                detach(actions)
                detach(emergencyDock)
                root.addView(
                    footer,
                    root.indexOfChild(navigation),
                    LinearLayout.LayoutParams(-1, -2),
                )
                footer.addView(
                    actions,
                    LinearLayout.LayoutParams(0, -2, 1f).apply {
                        leftMargin = dp(20)
                        rightMargin = dp(6)
                    },
                )
                footer.addView(emergencyDock, LinearLayout.LayoutParams(0, -2, 1f))
                emergencyDock.setPadding(dp(6), dp(6), dp(10), dp(8))
                val title = dock.getChildAt(0)
                val sosButton = dockChildren[1]
                val progress = dockChildren[2]
                listOf(title, sosStatus, sosButton, progress).forEach(::detach)
                dock.orientation = LinearLayout.HORIZONTAL
                dock.gravity = android.view.Gravity.CENTER_VERTICAL
                sosStatus.minHeight = dp(if (resources.configuration.fontScale > 1.25f) 72 else 48)
                dock.addView(
                    ui.column().apply {
                        ui.add(this, title)
                        ui.add(this, sosStatus)
                    },
                    LinearLayout.LayoutParams(0, -2, 1f).apply { rightMargin = dp(10) },
                )
                dock.addView(
                    ui.column().apply {
                        ui.add(this, sosButton)
                        ui.add(this, progress)
                        progress.layoutParams.height = dp(2)
                    },
                    LinearLayout.LayoutParams(0, -2, 1f),
                )
            }
            detach(trackingAlerts)
            root.addView(
                trackingAlerts,
                (if (actions.parent === root) root.indexOfChild(actions)
                else root.indexOfChild(actions.parent as View)),
                LinearLayout.LayoutParams(-1, -2).apply {
                    leftMargin = dp(20)
                    rightMargin = dp(20)
                    topMargin = dp(4)
                    bottomMargin = dp(4)
                },
            )
        }
    }

    private fun commandTone(row: CommandRecord): StatusTone =
        when (instructionOutcomeGroup(row)) {
            "applied" -> StatusTone.POSITIVE
            "rejected" -> StatusTone.WARNING
            else -> StatusTone.NEUTRAL
        }

    private fun instructionOutcomeGroup(row: CommandRecord): String =
        when (row.state) {
            "applied",
            "sync_complete",
            "recipient_acknowledged" -> "applied"
            "rejected",
            "blocked",
            "failed",
            "expired",
            "cancelled",
            "superseded",
            "unsupported",
            "alert_blocked" -> "rejected"
            else -> "unknown"
        }

    /** V4.6 presentation over the existing native controls and operational owners. */
    private fun installV46Screens(
        root: LinearLayout,
        navigation: LinearLayout,
        container: LinearLayout,
        routes: MutableMap<String, LinearLayout>,
        tabs: Map<String, Button>,
        adaptive: Switch,
        policyStatus: TextView,
        saveButton: Button,
        cancelButton: Button,
        retryButton: Button,
        exportButton: Button,
        navigate: (String) -> Unit,
    ) {
        val ui = NativeUi(this)
        fun detach(v: View) {
            (v.parent as? ViewGroup)?.removeView(v)
        }
        fun add(p: LinearLayout, v: View, gap: Int = 0) = ui.add(p, v, gap)
        fun section(p: LinearLayout, title: String) {
            ui.section(p, title)
        }
        fun pagePadding(p: View) =
            p.setPadding(
                ui.px(R.dimen.page_margin),
                ui.px(R.dimen.page_top),
                ui.px(R.dimen.page_margin),
                ui.px(R.dimen.page_bottom),
            )
        fun page(name: String, parent: String): LinearLayout {
            val p =
                routes[name]
                    ?: ui.column().also {
                        routes[name] = it
                        container.addView(it)
                    }
            p.removeAllViews()
            pagePadding(p)
            routeParents[name] = parent
            return p
        }
        fun menu(
            p: LinearLayout,
            title: String,
            subtitle: String,
            route: String = title,
        ): LinearLayout {
            val previous =
                (if (p.childCount > 0) p.getChildAt(p.childCount - 1) else null) as? LinearLayout
            val group =
                if (previous?.tag == "v46-menu-list") previous
                else
                    ui.column().apply {
                        tag = "v46-menu-list"
                        background =
                            if (p.background == null && p.tag != "v46-records")
                                ui.shape(R.color.surface)
                            else null
                        clipToOutline = true
                        add(p, this, 1)
                    }
            if (group.childCount > 0)
                add(group, View(this).apply { setBackgroundColor(getColor(R.color.line)) }).also {
                    group.getChildAt(group.childCount - 1).layoutParams.height = dp(1)
                }
            return ui.menu(group, title, subtitle) { navigate(route) }
                .apply {
                    // Rows already inside a padded card align with that card's content edge.
                    if (group.background == null) setPadding(0, paddingTop, 0, paddingBottom)
                    background =
                        android.graphics.drawable.RippleDrawable(
                            android.content.res.ColorStateList.valueOf(getColor(R.color.ripple)),
                            android.graphics.drawable.ColorDrawable(
                                android.graphics.Color.TRANSPARENT
                            ),
                            null,
                        )
                }
        }
        fun field(p: LinearLayout, title: String, v: EditText) {
            ui.formField(p, title, v)
        }
        fun action(
            p: LinearLayout,
            title: String,
            primary: Boolean = false,
            block: () -> Unit,
        ): Button =
            ui.button(title, block).also {
                ui.style(it, primary = primary)
                add(p, it, 12)
            }
        fun note(p: LinearLayout, title: String) {
            add(p, ui.label(title, TextRole.Caption).apply { setLineSpacing(dp(2).toFloat(), 1f) }, 12)
        }
        fun export(p: LinearLayout, title: String) {
            val button = action(p, title) { exportButton.performClick() }
            val feedback =
                ui.label("", TextRole.Meta).apply {
                    accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                }
            add(p, feedback, 4)
            scope.launch {
                app.operational.collect { op ->
                    feedback.text = op.diagnosticExportStatus.orEmpty()
                    feedback.visibility = if (feedback.text.isEmpty()) View.GONE else View.VISIBLE
                    button.isEnabled = !op.diagnosticExporting && !op.diagnosticExportSelecting
                }
            }
        }
        /** Label/value row. A card heading uses [TextRole.Heading]; ordinary facts use Label. */
        fun peerRow(p: LinearLayout, title: String, value: TextView, heading: Boolean = false) {
            val row = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
            row.addView(ui.label(title, if (heading) TextRole.Heading else TextRole.Label), LinearLayout.LayoutParams(0, -2, 1f))
            detach(value)
            value.maxWidth = (resources.displayMetrics.widthPixels * .46).toInt()
            value.gravity = android.view.Gravity.END or android.view.Gravity.CENTER_VERTICAL
            row.addView(value, LinearLayout.LayoutParams(-2, -2).apply { marginStart = dp(8) })
            add(p, row, if (p.childCount == 0) 0 else 9)
        }
        /** Plain read-only value presented with the shared fact typography. */
        fun value(v: TextView): TextView = v.also {
            ui.text(it, TextRole.Value)
            it.background = null
            it.setPadding(0, 0, 0, 0)
            it.includeFontPadding = false
        }
        v46Layout = true
        val appbar = root.getChildAt(0) as LinearLayout
        appbar.removeAllViews()
        appbar.minimumHeight = dp(56)
        appbar.setPadding(ui.px(R.dimen.appbar_padding_start), dp(4), ui.px(R.dimen.appbar_padding_end), dp(4))
        // V4.6 `.iconbtn.flat`: Back is a borderless icon target, not a bordered card.
        val back =
            ui.button("") { routeParents[route]?.let(navigate) }
                .apply {
                    id = R.id.appbar_back
                    ui.iconButton(this, R.drawable.ic_back, "Back")
                }
        val heading = ui.label("GNSS Tracker", TextRole.AppBarTitle).apply {
            maxLines = 1
            ellipsize = android.text.TextUtils.TruncateAt.END
        }
        val subtitle = ui.label("Operator device", TextRole.AppBarSubtitle).apply {
            maxLines = 1
            ellipsize = android.text.TextUtils.TruncateAt.END
        }
        appbar.addView(back, LinearLayout.LayoutParams(ui.px(R.dimen.control_height), ui.px(R.dimen.control_height)).apply { rightMargin = dp(4) })
        appbar.addView(
            ui.column().apply {
                addView(heading)
                addView(subtitle)
            },
            LinearLayout.LayoutParams(0, -2, 1f),
        )
        // v3: Day/Night lives in Settings › Appearance; no app-bar theme control.
        headerThemeToggle?.let { detach(it) }
        headerThemeToggle = null
        // v3: root tabs use a large in-page title; nested pages show Back, title and parent.
        v46Header = { name ->
            val nested = routeParents.containsKey(name)
            appbar.visibility = if (nested) View.VISIBLE else View.GONE
            back.visibility = if (nested) View.VISIBLE else View.GONE
            heading.text = name
            subtitle.text = routeParents[name].orEmpty()
            back.contentDescription = "Back to ${routeParents[name].orEmpty()}"
        }
        fun rootTitle(p: LinearLayout, title: String, lead: String = ""): TextView {
            p.removeAllViews()
            pagePadding(p)
            add(p, ui.label(title, TextRole.Display).apply {
                if (Build.VERSION.SDK_INT >= 28) isAccessibilityHeading = true
            })
            return ui.label(lead, TextRole.Caption).also {
                add(p, it, 4)
                it.visibility = if (lead.isEmpty()) View.GONE else View.VISIBLE
            }
        }
        fun statusDot(view: TextView, tone: Int) {
            val size = dp(10)
            view.setCompoundDrawablesRelative(
                android.graphics.drawable.GradientDrawable().apply {
                    shape = android.graphics.drawable.GradientDrawable.OVAL
                    setColor(getColor(tone))
                    setBounds(0, 0, size, size)
                },
                null, null, null,
            )
            view.compoundDrawablePadding = dp(10)
            view.gravity = android.view.Gravity.START or android.view.Gravity.CENTER_VERTICAL
        }
        /** Grouped-list row: title at the start, an existing owner value at the end. */
        fun valueRow(list: LinearLayout, title: String, value: TextView, note: String = ""): TextView {
            val row = LinearLayout(this).apply {
                gravity = android.view.Gravity.CENTER_VERTICAL
                minimumHeight = ui.px(R.dimen.list_row_min_height)
                setPadding(ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.list_row_padding_v), ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.list_row_padding_v))
            }
            row.addView(ui.column().apply {
                addView(ui.label(title, TextRole.RowTitle))
                if (note.isNotEmpty()) add(this, ui.label(note, TextRole.Meta), 3)
            }, LinearLayout.LayoutParams(0, -2, 1f))
            detach(value)
            value.gravity = android.view.Gravity.END or android.view.Gravity.CENTER_VERTICAL
            row.addView(value, LinearLayout.LayoutParams(-2, -2).apply { marginStart = ui.px(R.dimen.space_md) })
            list.addView(row, LinearLayout.LayoutParams(-1, -2))
            return value
        }
        fun plainValue(view: TextView, text: String = "—"): TextView = view.apply {
            ui.text(this, TextRole.Value)
            background = null
            setPadding(0, 0, 0, 0)
            setCompoundDrawablesRelative(null, null, null, null)
            if (text.isNotEmpty() && this.text.isNullOrEmpty()) this.text = text
        }
        fun footer(p: LinearLayout, text: String) =
            ui.label(text, TextRole.Meta).also {
                add(p, it, 6)
                (it.layoutParams as LinearLayout.LayoutParams).marginStart = dp(2)
            }
        val tracking = routes.getValue("Tracking")
        val partyLine = rootTitle(tracking, "Tracking")
        // SOS active: three separate checkpoints; transport delivery is never shown as
        // a human acknowledgement.
        val sosCard = ui.card(tracking, 15, R.color.emergency_surface).apply { visibility = View.GONE }
        val sosTitle = ui.label("SOS active", TextRole.Hero, R.color.danger).apply {
            accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
        }
        statusDot(sosTitle, R.color.danger)
        add(sosCard, sosTitle)
        val sosRaised = ui.label("", TextRole.Caption)
        add(sosCard, sosRaised, 4)
        fun sosStep(title: String): Pair<TextView, TextView> {
            val row = LinearLayout(this).apply { gravity = android.view.Gravity.TOP }
            val mark = ui.label("…", TextRole.Pill).apply {
                gravity = android.view.Gravity.CENTER
                importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
            }
            row.addView(mark, LinearLayout.LayoutParams(ui.px(R.dimen.step_badge), ui.px(R.dimen.step_badge)).apply { marginEnd = ui.px(R.dimen.space_md) })
            val detail = ui.label("", TextRole.Meta)
            row.addView(ui.column().apply {
                addView(ui.label(title, TextRole.RowTitle))
                add(this, detail, 2)
            }, LinearLayout.LayoutParams(0, -2, 1f))
            add(sosCard, row, 10)
            return mark to detail
        }
        val sosSaved = sosStep("Saved on phone")
        val sosDelivered = sosStep("Received by Command")
        val sosOperator = sosStep("Acknowledged by an operator")
        fun markStep(step: Pair<TextView, TextView>, done: Boolean, detail: String) {
            step.first.updateText(if (done) "✓" else "…")
            ui.statusPill(step.first, if (done) StatusTone.POSITIVE else StatusTone.NEUTRAL)
            step.first.setPadding(0, 0, 0, 0)
            step.first.background = ui.shape(if (done) R.color.positive_surface else R.color.surface, R.dimen.radius_pill, null)
            step.second.updateText(detail)
        }
        // Needs attention: one tinted row above the status card.
        val attentionList = ui.list(tracking, 12).apply {
            background = ui.shape(R.color.warning_surface, R.dimen.radius_card, null)
        }
        var attentionShown: Triple<String, String, String>? = null
        val hero = ui.card(tracking, 12)
        detach(trackingSummary)
        trackingSummary.setPadding(0, 0, 0, 0)
        trackingSummary.includeFontPadding = false
        add(hero, trackingSummary)
        val trackingCopy =
            ui.label("Reading collection state", TextRole.Caption).apply {
                minLines = if (resources.configuration.fontScale > 1.25f) 2 else 1
            }
        add(hero, trackingCopy, 4)
        detach(startButton)
        add(hero, startButton, 12)
        add(tracking, cancelStartButton)
        // Position: four value tiles over the existing GNSS owners.
        section(tracking, "Position")
        val tilesTop = ui.tileRow(tracking)
        ui.tile(tilesTop, "Fix", gnssSummary)
        ui.tile(tilesTop, "Accuracy", fixAccuracy)
        val tilesBottom = ui.tileRow(tracking, 8)
        ui.tile(tilesBottom, "Last fix", fixAge)
        val batteryValue = ui.label("—", TextRole.Tile)
        val batteryCaption = ui.tile(tilesBottom, "Battery", batteryValue).getChildAt(0) as TextView
        // Delivery: Command status, then real Room counts on phone → delivered (Command ACK).
        section(tracking, "Delivery")
        val deliveryCard = ui.card(tracking, 0)
        val commandRow = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        commandRow.addView(ui.label("Command", TextRole.RowTitle), LinearLayout.LayoutParams(0, -2, 1f))
        detach(commandSummary)
        commandRow.addView(commandSummary, LinearLayout.LayoutParams(-2, -2))
        deliveryCard.addView(commandRow, LinearLayout.LayoutParams(-1, -2))
        deliveryCard.addView(
            View(this).apply { setBackgroundColor(getColor(R.color.line)) },
            LinearLayout.LayoutParams(-1, ui.px(R.dimen.stroke)).apply {
                topMargin = ui.px(R.dimen.space_md)
                bottomMargin = ui.px(R.dimen.space_md)
            },
        )
        val flow = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        fun deliveryCount(value: TextView, caption: String) {
            val node = ui.column().apply {
                gravity = android.view.Gravity.CENTER_HORIZONTAL
                isFocusable = true
                if (Build.VERSION.SDK_INT >= 28) isScreenReaderFocusable = true
            }
            detach(value)
            if (Build.VERSION.SDK_INT >= 26) value.setAutoSizeTextTypeWithDefaults(TextView.AUTO_SIZE_TEXT_TYPE_NONE)
            ui.text(value, TextRole.Tile)
            value.background = null
            value.includeFontPadding = false
            value.setPadding(0, 0, 0, 0)
            value.gravity = android.view.Gravity.CENTER
            node.addView(value, LinearLayout.LayoutParams(-1, -2))
            node.addView(
                ui.label(caption, TextRole.Caption).apply { gravity = android.view.Gravity.CENTER },
                LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(2) },
            )
            flow.addView(node, LinearLayout.LayoutParams(0, -2, 1f))
        }
        deliveryCount(pendingMetric, "On phone")
        flow.addView(ui.label("→", TextRole.Heading, R.color.muted).apply {
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        })
        deliveryCount(deliveredMetric, "Delivered")
        deliveryCard.addView(flow, LinearLayout.LayoutParams(-1, -2))
        val lastAckValue = ui.label("", TextRole.Caption).apply { gravity = android.view.Gravity.CENTER }
        add(deliveryCard, lastAckValue, 8)
        detach(syncNowButton)
        ui.style(syncNowButton)
        syncNowButton.text = "Sync now"
        add(deliveryCard, syncNowButton, 12)
        val syncRow: View = syncNowButton
        add(tracking, trackingContext, 12)
        add(tracking, trackingError, 12)
        add(tracking, trackingAlerts, 12)
        for (banner in listOf(trackingContext, trackingError)) {
            ui.text(banner, TextRole.Value, if (banner === trackingError) R.color.danger else R.color.ink)
            banner.setPadding(ui.px(R.dimen.space_md), dp(10), ui.px(R.dimen.space_md), dp(10))
        }
        var latestSos: List<Outbound> = emptyList()
        fun renderSosCard() {
            val latest = latestSos.maxByOrNull { it.capturedMillis }
            val now = System.currentTimeMillis()
            val active = latest != null &&
                (latest.deliveredAt == null || now - latest.capturedMillis < SOS_TRACKING_CARD_MILLIS)
            sosCard.visibility = if (active) View.VISIBLE else View.GONE
            hero.visibility = View.VISIBLE
            sosCardTimer.removeCallbacks(sosCardExpiry)
            if (latest == null || !active) return
            // Room only emits on outbox writes; re-evaluate when the delivered card's window ends.
            if (latest.deliveredAt != null)
                sosCardTimer.postDelayed(sosCardExpiry, latest.capturedMillis + SOS_TRACKING_CARD_MILLIS - now + 1_000L)
            val installation = savedInstallation
            val raised = shortCommandTime(latest.capturedMillis)
            sosRaised.updateText("Raised $raised on this phone")
            markStep(sosSaved, true, raised)
            markStep(
                sosDelivered,
                latest.deliveredAt != null,
                latest.deliveredAt?.let { shortUtcTime(it) } ?: when {
                    latest.quarantined -> "Delivery rejected · fix the error, then Retry saved messages"
                    installation != null && installation.endpoint.isBlank() -> "Not sent · add a Command address"
                    installation?.deliveryPaused == true -> "Not sent · delivery paused; check Saved data & sync"
                    else -> "Waiting for Command receipt · retries automatically"
                },
            )
            val acknowledgedAt = sosAcknowledgements[latest.messageId]
            val operatorStep =
                SosAcknowledgement.step(
                    latest.deliveredAt != null,
                    acknowledgedAt,
                    SosAcknowledgement.enrolled(installation),
                )
            markStep(
                sosOperator,
                operatorStep == SosAcknowledgement.Step.ACKNOWLEDGED,
                SosAcknowledgement.stepDetail(operatorStep, acknowledgedAt),
            )
        }
        sosCardExpiry = Runnable { renderSosCard(); v46Refresh?.invoke() }
        scope.launch {
            app.repository.dao.observeSos().collect { rows ->
                latestSos = rows
                renderSosCard()
                v46Refresh?.invoke()
            }
        }
        scope.launch {
            app.repository.dao.observeSosAcknowledgements().collect { rows ->
                sosAcknowledgements = SosAcknowledgement.byEvent(rows)
                renderSosCard()
            }
        }
        val settings = routes.getValue("Settings")
        rootTitle(settings, "Settings")
        // v3: a short grouped list; each row shows its current value and opens one page.
        val settingsGroups = ui.column()
        add(settings, settingsGroups, 12)
        var settingsSignature = ""
        fun readinessIssues(setup: FieldReadiness) =
            listOf(!setup.precise, setup.gps != true, setup.notifications != true, setup.powerSave != false, setup.optimizationExemption != true).count { it }
        fun renderSettingsLanding() {
            val state = savedInstallation
            val configured = !state?.endpoint.isNullOrBlank()
            val issues = readinessIssues(preflight.snapshot())
            val accessStatus =
                when {
                    state == null -> "Loading" to StatusTone.NEUTRAL
                    state.controlDisabled -> "Disabled" to StatusTone.WARNING
                    state.controlEnrollment != null -> "Enrolled" to StatusTone.POSITIVE
                    else -> "Not enrolled" to StatusTone.NEUTRAL
                }
            val intervalValue = state?.localInterval?.let { "$it s" } ?: "—"
            val mode = Appearance.mode(this)
            val signature = listOf(configured, state?.endpoint, state?.partyName, accessStatus.first, intervalValue, issues, mode).joinToString("|")
            if (signature == settingsSignature) return
            settingsSignature = signature
            settingsGroups.removeAllViews()
            val teal = Triple(0, R.color.positive_surface, R.color.accent)
            fun icon(resource: Int, tone: Triple<Int, Int, Int> = teal) = tone.copy(first = resource)
            val inset = ui.iconInset()
            ui.list(settingsGroups, inset = inset).also { g ->
                ui.menu(g, "Party & Command", if (configured) state!!.endpoint else "Not set up", value = if (configured) state!!.partyName else null, icon = icon(R.drawable.ic_person)) { navigate("Party & Command") }
                ui.menu(g, "Command access", "", accessStatus, icon = icon(R.drawable.ic_health_trust)) { navigate("Command access") }
            }
            ui.list(settingsGroups, 20, inset).also { g ->
                ui.menu(g, "Tracking policy", "", value = intervalValue, icon = icon(R.drawable.ic_tracking)) { navigate("Tracking policy") }
                ui.menu(
                    g, "Field readiness", "",
                    if (issues == 0) "Ready" to StatusTone.POSITIVE
                    else "$issues ${if (issues == 1) "issue" else "issues"}" to StatusTone.WARNING,
                    icon = icon(R.drawable.ic_check, if (issues == 0) teal else Triple(0, R.color.warning_surface, R.color.warning)),
                ) { navigate("Field readiness") }
            }
            ui.list(settingsGroups, 20, inset).also { g ->
                ui.menu(g, "Emergency", "", icon = icon(R.drawable.ic_warning, Triple(0, R.color.emergency_surface, R.color.danger))) { navigate("Emergency") }
                ui.menu(g, "Appearance", "", value = mode, icon = icon(R.drawable.ic_appearance, Triple(0, R.color.background, R.color.muted))) { navigate("Appearance") }
            }
        }
        val party = page("Party & Command", "Settings")
        section(party, "Party")
        val form = ui.card(party, 0)
        field(form, "Party ID", partyId)
        field(form, "Party name", partyName)
        section(party, "Command")
        val commandForm = ui.card(party, 0)
        field(commandForm, "Address", endpoint)
        partyId.hint = "e.g. alpha-2"
        partyName.hint = "e.g. Field team"
        endpoint.hint = "e.g. http://192.168.1.10:8080"
        val partyInterval =
            EditText(this)
                .also { v46PartyInterval = it }
                .apply {
                    id = View.generateViewId()
                    inputType = android.text.InputType.TYPE_CLASS_NUMBER
                    isEnabled = interval.isEnabled
                }
        var mirroring = false
        fun watch(v: EditText, update: (String) -> Unit) {
            v.addTextChangedListener(
                object : android.text.TextWatcher {
                    override fun beforeTextChanged(
                        s: CharSequence?,
                        start: Int,
                        count: Int,
                        after: Int,
                    ) {}

                    override fun onTextChanged(
                        s: CharSequence?,
                        start: Int,
                        before: Int,
                        count: Int,
                    ) {
                        update(s.toString())
                    }

                    override fun afterTextChanged(s: android.text.Editable?) {}
                }
            )
        }
        watch(partyInterval) {
            if (!mirroring) {
                mirroring = true
                interval.setText(it)
                mirroring = false
            }
        }
        watch(interval) {
            if (!mirroring) {
                mirroring = true
                partyInterval.setText(it)
                mirroring = false
            }
        }
        partyInterval.setText(interval.text)
        /**
         * Shared reporting-interval control: 5/10/30/60 s selector plus a Custom field that
         * preserves valid non-preset values. Both Party & Command and Tracking policy use it
         * over the same mirrored interval draft; no second validation or save path.
         */
        /** Visible interval choice (5 / 10 / 30 / 60 s / Custom) with inline custom validation. */
        fun intervalPicker(card: LinearLayout, editor: EditText, restoredCustom: Boolean): RadioGroup {
            val values = listOf("5", "10", "30", "60")
            val picker =
                RadioGroup(this).apply {
                    id = View.generateViewId()
                    orientation = LinearLayout.HORIZONTAL
                    contentDescription = "Reporting interval"
                    // Auto-sized labels must not shift their segment down to a shared baseline.
                    isBaselineAligned = false
                    background = ui.shape(R.color.secondary_surface, R.dimen.radius_button, null)
                    ui.px(R.dimen.segment_inset).let { setPadding(it, it, it, it) }
                }
            val choices = (values.map { "$it s" } + "Custom").map { label ->
                RadioButton(this).apply {
                    id = View.generateViewId()
                    text = label
                    buttonDrawable = null
                    background = null
                    gravity = android.view.Gravity.CENTER
                    maxLines = 1
                    includeFontPadding = false
                    setPadding(ui.px(R.dimen.segment_label_padding), 0, ui.px(R.dimen.segment_label_padding), 0)
                    minHeight = ui.px(R.dimen.control_height)
                    minimumHeight = minHeight
                    // Large text shrinks to fit its segment instead of escaping it.
                    ui.text(this, TextRole.RowTitle, R.color.muted)
                    setAutoSizeTextTypeUniformWithConfiguration(
                        ui.px(R.dimen.segment_text_min), textSize.toInt().coerceAtLeast(ui.px(R.dimen.segment_text_max_floor)), 1, android.util.TypedValue.COMPLEX_UNIT_PX,
                    )
                    picker.addView(this, RadioGroup.LayoutParams(0, ui.px(R.dimen.control_height), 1f))
                }
            }
            add(card, picker)
            val customLabel = ui.formField(card, "Seconds", editor)
            editor.contentDescription = "Custom interval · seconds"
            val customHint = ui.label("5–86,400 seconds · multiples of 5", TextRole.Meta)
            add(card, customHint, 5)
            var customSelected = restoredCustom
            fun renderPicker() {
                val predefined = values.indexOf(editor.text.toString())
                val index = if (customSelected || editor.hasFocus() || predefined < 0) 4 else predefined
                choices.forEachIndexed { i, choice ->
                    val on = i == index
                    if (choice.isChecked != on) choice.isChecked = on
                    choice.setTextColor(getColor(if (on) R.color.ink else R.color.muted))
                    choice.setTypeface(null, if (on) android.graphics.Typeface.BOLD else android.graphics.Typeface.NORMAL)
                    choice.background = if (on) ui.shape(R.color.surface, R.dimen.radius_button, R.color.line) else null
                }
                val custom = index == 4
                customLabel.visibility = if (custom) View.VISIBLE else View.GONE
                editor.visibility = customLabel.visibility
                customHint.visibility = customLabel.visibility
                val raw = editor.text.toString()
                val invalid = raw.isNotEmpty() && raw.toIntOrNull()?.let { it in 5..86_400 && it % 5 == 0 } != true
                customHint.text = if (invalid) "Use 5–86,400 seconds in multiples of 5." else "5–86,400 seconds · multiples of 5"
                customHint.setTextColor(getColor(if (invalid) R.color.danger else R.color.muted))
            }
            choices.forEachIndexed { i, choice ->
                choice.setOnClickListener {
                    customSelected = i == 4
                    if (i < 4) {
                        editor.clearFocus()
                        if (editor.text.toString() != values[i]) editor.setText(values[i])
                    }
                    renderPicker()
                    if (i == 4) editor.requestFocus()
                }
            }
            watch(editor) { renderPicker() }
            renderPicker()
            return picker
        }
        /** Save / Cancel appear only while the page has unsaved changes. */
        fun saveBar(page: LinearLayout, commit: () -> Unit, cancel: () -> Unit): LinearLayout {
            val bar = LinearLayout(this)
            bar.addView(ui.label("Unsaved changes", TextRole.Caption), LinearLayout.LayoutParams(0, -2, 1f))
            bar.addView(ui.button("Cancel") { cancel() }, LinearLayout.LayoutParams(-2, -2).apply { leftMargin = dp(8) })
            bar.addView(
                ui.button("Save") { commit() }.apply { ui.style(this, primary = true) },
                LinearLayout.LayoutParams(-2, -2).apply { leftMargin = dp(8) },
            )
            ui.equalHeights(bar)
            add(page, bar, 16)
            bar.visibility = View.GONE
            return bar
        }
        // Each bar saves only its own page; the other page's draft is neither saved nor validated.
        val partyActions = saveBar(party, { save(partyOnly = true) }) {
            val state = savedInstallation ?: return@saveBar
            partyId.setText(state.partyId)
            partyName.setText(state.partyName)
            endpoint.setText(state.endpoint)
        }
        add(party, settingsFeedback)
        // The idle placeholder is not feedback; only real save results show.
        fun renderPartyFeedback() {
            val text = settingsFeedback.text.toString()
            settingsFeedback.visibility = if (text.isEmpty() || text == "Local changes only") View.GONE else View.VISIBLE
        }
        settingsFeedback.addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) { renderPartyFeedback() }
            override fun afterTextChanged(s: android.text.Editable?) {}
        })
        renderPartyFeedback()
        val policy = page("Tracking policy", "Settings")
        // Tracking policy owns only Adaptive storage; the reporting interval lives in
        // Party & Command. The Switch applies and persists through its existing owner
        // (app.requestAdaptive), so there is no Save button. The canonical `interval`
        // editor stays off-screen as the shared draft mirrored by the Party field.
        detach(interval)
        ui.section(policy, "Reporting interval").also { (it.layoutParams as LinearLayout.LayoutParams).topMargin = 0 }
        val intervalCard = ui.card(policy, 0)
        v46PartyIntervalPicker = intervalPicker(intervalCard, partyInterval, restoredPartyCustomInterval)
        val policyActions = saveBar(policy, { save(policyOnly = true) }) {
            savedInstallation?.let { interval.setText(it.localInterval.toString()) }
        }
        fun renderSaveBars() {
            val state = savedInstallation
            partyActions.visibility =
                if (state != null && (partyId.text.toString() != state.partyId || partyName.text.toString() != state.partyName ||
                        endpoint.text.toString() != state.endpoint)) View.VISIBLE else View.GONE
            policyActions.visibility =
                if (state != null && interval.text.toString() != state.localInterval.toString()) View.VISIBLE else View.GONE
        }
        listOf(partyId, partyName, endpoint, interval).forEach { watch(it) { renderSaveBars() } }
        renderSaveBarsHook = ::renderSaveBars
        section(policy, "Storage")
        val policyCard = ui.card(policy, 0)
        ui.switchRow(adaptive)
        ui.text(policyStatus, TextRole.Meta)
        policyStatus.setPadding(0, 0, 0, 0)
        policyStatus.includeFontPadding = false
        add(policyCard, adaptive)
        add(policyCard, ui.label("Fewer points when stationary", TextRole.Meta), 2)
        // Plain ON/OFF is already the switch and Applied storage; only saving or fallback shows.
        add(policyCard, policyStatus, 6)
        fun renderPolicyStatus() {
            val text = policyStatus.text.toString()
            policyStatus.visibility = if (text.isEmpty() || text.startsWith("ON · ") || text.startsWith("OFF · ")) View.GONE else View.VISIBLE
        }
        policyStatus.addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) { renderPolicyStatus() }
            override fun afterTextChanged(s: android.text.Editable?) {}
        })
        renderPolicyStatus()
        val policyFeedback = ui.collapsingLabel(TextRole.Caption)
        section(policy, "In effect")
        // One list for the facts in effect; values come from the saved installation and policy owners.
        val inEffect = ui.list(policy)
        fun effectValue() = ui.label("—", TextRole.Value, R.color.muted).apply { setTextIsSelectable(true) }
        valueRow(inEffect, "Phone interval", plainValue(policyLocal).apply { setTextColor(getColor(R.color.muted)) })
        val appliedInterval = valueRow(inEffect, "Applied interval", effectValue())
        valueRow(inEffect, "Command request", plainValue(policyRequested).apply { setTextColor(getColor(R.color.muted)) })
        val overrideValue = valueRow(inEffect, "Command override", effectValue())
        val appliedStorage = valueRow(inEffect, "Applied storage", effectValue())
        val serviceValue = effectValue()
        valueRow(inEffect, "Start from the app", serviceValue)
        val serviceTitle = ((inEffect.getChildAt(inEffect.childCount - 1) as LinearLayout).getChildAt(0) as LinearLayout).getChildAt(0) as TextView
        val configErrorValue = ui.label("", TextRole.Value, R.color.danger).apply { setTextIsSelectable(true) }
        valueRow(inEffect, "Configuration error", configErrorValue)
        val configErrorRow = inEffect.getChildAt(inEffect.childCount - 1)
        fun renderService() {
            val text = serviceReadiness.text.toString()
            val split = text.indexOf(" · ")
            serviceTitle.text = if (split > 0) text.substring(0, split) else "Tracking service"
            serviceValue.text = if (split > 0) text.substring(split + 3) else text.ifEmpty { "—" }
        }
        serviceReadiness.addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) { renderService() }
            override fun afterTextChanged(s: android.text.Editable?) {}
        })
        renderService()
        renderPolicyInEffect = {
            savedInstallation?.let { state ->
                appliedInterval.text = "${state.config().effective_reporting_interval_s} s · rev ${state.version}"
                overrideValue.text = state.overrideSeconds?.let { "$it s" } ?: "None"
                val storage = app.persistencePolicy.state
                // The sampler stores densely while a fallback is active, whatever the saved switch says.
                val adaptiveInEffect = storage.enabled && storage.error == null && app.observationPersistence.samplingState.fallback == null
                appliedStorage.text = "${if (adaptiveInEffect) "Adaptive" else "Dense"} · rev ${storage.revision}"
                configErrorValue.text = state.configError.orEmpty()
                configErrorRow.visibility = if (state.configError == null) View.GONE else View.VISIBLE
            }
        }
        val ready = page("Field readiness", "Settings")
        // One peer list: each requirement shows its actual state; only a requirement that
        // needs attention offers the existing OS action that resolves it.
        val readinessAttentionHeader = ui.section(ready, "Needs attention")
        val readinessAttention = ui.list(ready)
        val readinessOkHeader = ui.section(ready, "Ready")
        val readinessList = ui.list(ready)
        class ReadinessRow(val view: LinearLayout, val state: TextView, val action: Button, val detail: TextView, val issue: String)
        fun readinessRow(title: String, owner: Button, actionLabel: String, issue: String): ReadinessRow {
            val row = LinearLayout(this).apply {
                gravity = android.view.Gravity.CENTER_VERTICAL
                minimumHeight = ui.px(R.dimen.list_row_min_height)
                val h = ui.px(R.dimen.list_row_padding_h)
                setPadding(h, ui.px(R.dimen.list_row_padding_v), h, ui.px(R.dimen.list_row_padding_v))
            }
            val text = ui.column()
            text.addView(ui.label(title, TextRole.RowTitle))
            val detail = ui.label("", TextRole.Meta).apply { visibility = View.GONE }
            add(text, detail, 3)
            row.addView(text, LinearLayout.LayoutParams(0, -2, 1f))
            val state = ui.label("Checking", TextRole.Pill)
            ui.statusPill(state, StatusTone.NEUTRAL)
            row.addView(state, LinearLayout.LayoutParams(-2, -2).apply { marginStart = dp(8) })
            val fix = ui.button("Fix") { owner.performClick() }.apply {
                ui.style(this)
                contentDescription = "$actionLabel · $title"
                visibility = View.GONE
            }
            row.addView(fix, LinearLayout.LayoutParams(-2, -2).apply { marginStart = dp(8) })
            return ReadinessRow(row, state, fix, detail, issue)
        }
        val preciseRow = readinessRow("Precise location", locationAction, "Allow precise location", "Allow precise location so fixes are accurate.")
        val gpsRow = readinessRow("Location (GPS)", gpsAction, "Open Location settings", "Turn on location to collect GNSS fixes.")
        val notifyRow = readinessRow("Notifications", notificationAction, "Allow notifications", "Tracking and phone alerts need notifications.")
        val saverRow = readinessRow("Battery Saver", saverAction, "Open Battery Saver settings", "Battery Saver can stop background tracking.")
        val backgroundRow = readinessRow("Background activity", backgroundAction, "Open battery settings", "Android may limit background tracking and alerts.")
        action(ready, "Recheck") {
            renderReadiness?.invoke()
            v46Refresh?.invoke()
        }
        renderReadiness = {
            var readyIndex = 0
            var attentionIndex = 0
            fun showReadiness(row: ReadinessRow, ok: Boolean, value: String) {
                val group = if (ok) readinessList else readinessAttention
                // Rows are visited in display order. Move only a row whose group changed,
                // leaving keyboard and accessibility focus on any unchanged sibling.
                val index = if (ok) readyIndex++ else attentionIndex++
                if (row.view.parent === group && row.state.text == value) return
                row.state.text = value
                ui.statusPill(row.state, StatusTone.POSITIVE)
                row.state.visibility = if (ok) View.VISIBLE else View.GONE
                row.action.visibility = if (ok) View.GONE else View.VISIBLE
                row.detail.text = value
                row.detail.visibility = if (ok) View.GONE else View.VISIBLE
                if (row.view.parent !== group) {
                    detach(row.view)
                    group.addView(row.view, index, LinearLayout.LayoutParams(-1, -2))
                }
            }
            val setup = preflight.snapshot()
            showReadiness(preciseRow, setup.precise, if (setup.precise) "Allowed" else "Required")
            showReadiness(gpsRow, setup.gps == true, when (setup.gps) { true -> "On"; false -> "Off"; null -> "Unknown" })
            showReadiness(notifyRow, setup.notifications == true, if (setup.notifications == true) "Allowed" else "Blocked")
            showReadiness(saverRow, setup.powerSave == false, when (setup.powerSave) { false -> "Off"; true -> "On"; null -> "Unknown" })
            showReadiness(
                backgroundRow,
                setup.optimizationExemption == true,
                if (setup.optimizationExemption == true) "Exempt" else "May be limited",
            )
            readinessAttentionHeader.visibility = if (readinessAttention.childCount > 0) View.VISIBLE else View.GONE
            readinessAttention.visibility = readinessAttentionHeader.visibility
            readinessOkHeader.visibility = if (readinessList.childCount > 0) View.VISIBLE else View.GONE
            readinessList.visibility = readinessOkHeader.visibility
        }
        add(routes.getValue("Policy details"), serviceReadiness)
        val emergency = page("Emergency", "Settings")
        val safety = ui.card(emergency, 0)
        peerRow(safety, "Protected SOS hold", ui.label("Always on", TextRole.Pill).also { ui.statusPill(it, StatusTone.NEUTRAL) })
        keyOption.visibility = View.GONE
        val shortcut =
            Switch(this).apply {
                text = "Volume-up SOS shortcut"
                isChecked = keyOption.isChecked
                setOnCheckedChangeListener { _, on -> keyOption.isChecked = on }
            }
        ui.switchRow(shortcut)
        add(safety, shortcut, 12)
        add(safety, ui.label("3 × Volume + within 1.5 s · app open", TextRole.Meta), 2)
        val appearancePage = page("Appearance", "Settings")
        val appearanceList = ui.list(appearancePage)
        val currentMode = Appearance.mode(this)
        for (mode in Appearance.modes) {
            val selected = mode == currentMode
            appearanceList.addView(
                LinearLayout(this).apply {
                    gravity = android.view.Gravity.CENTER_VERTICAL
                    minimumHeight = ui.px(R.dimen.list_row_min_height)
                    setPadding(ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.list_row_padding_v), ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.list_row_padding_v))
                    background = ui.rowRipple()
                    isClickable = true
                    isFocusable = true
                    isSelected = selected
                    contentDescription = "$mode${if (selected) ", selected" else ""}"
                    addView(ui.label(mode, TextRole.RowTitle), LinearLayout.LayoutParams(0, -2, 1f))
                    addView(ui.label(if (selected) "✓" else "", TextRole.RowTitle, R.color.accent).apply {
                        importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
                    })
                    setOnClickListener {
                        if (mode == Appearance.mode(this@MainActivity)) return@setOnClickListener
                        Appearance.set(this@MainActivity, mode)
                        NotificationAppearance.refresh(this@MainActivity)
                        recreate()
                    }
                },
                LinearLayout.LayoutParams(-1, -2),
            )
        }
        val access = page("Command access", "Settings")
        fun clip(label: String, value: () -> String?) = ui.button(label) {
            value()?.let { id ->
                (getSystemService(CLIPBOARD_SERVICE) as android.content.ClipboardManager)
                    .setPrimaryClip(android.content.ClipData.newPlainText(label, id))
            }
        }
        fun mono(view: TextView) = view.apply {
            ui.text(this, TextRole.Mono, R.color.muted)
            setTextIsSelectable(true)
            setLineSpacing(dp(2).toFloat(), 1f)
        }
        fun lastRow(list: LinearLayout) = list.getChildAt(list.childCount - 1)
        // State: enrollment, authenticated contact and trust in one group.
        val statusList = ui.list(access)
        val enrollmentState = ui.label("Loading…", TextRole.Pill).also { ui.statusPill(it, StatusTone.NEUTRAL) }
        valueRow(statusList, "Status", enrollmentState)
        // Authenticated contact remains owned by CommandControl; this row only presents its label.
        val contact = ui.label("Not verified", TextRole.Pill).also { ui.statusPill(it, StatusTone.NEUTRAL) }
        valueRow(statusList, "Authenticated contact", contact)
        val contactRow = lastRow(statusList)
        // Long addresses wrap inside half the row so the title never breaks mid-word.
        fun addressValue() = ui.label("", TextRole.Value, R.color.muted).apply {
            setTextIsSelectable(true)
            maxWidth = (resources.displayMetrics.widthPixels * .5).toInt()
        }
        val statusAddress = valueRow(statusList, "Saved Command address", addressValue())
        val statusAddressRow = lastRow(statusList)
        val lastVerified = ui.label("None for this binding", TextRole.Value, R.color.muted).apply { setTextIsSelectable(true) }
        accessLastVerified = lastVerified
        valueRow(statusList, "Last verified response", lastVerified, "Previous binding")
        val lastVerifiedRow = lastRow(statusList)
        // A response from an earlier Command address stays readable, marked historical.
        accessPreviousVerified = (((lastVerifiedRow as LinearLayout).getChildAt(0) as LinearLayout).getChildAt(1) as TextView).apply {
            setTextIsSelectable(true)
            visibility = View.GONE
        }
        val aboutText = ui.label(
            "Contact is current for 30 s after a verified response, and unconfirmed after restart until a new one. Wi-Fi, enrollment and GNSS delivery do not prove it.",
            TextRole.Meta,
        ).apply {
            visibility = View.GONE
            setPadding(ui.px(R.dimen.list_row_padding_h), 0, ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.space_md))
        }
        fun disclosureRow(title: String, ink: Int = R.color.accent, onClick: (Button) -> Unit) = ui.button(title) {}.apply {
            ui.quiet(this)
            gravity = android.view.Gravity.START or android.view.Gravity.CENTER_VERTICAL
            setTextColor(getColor(ink))
            setTypeface(null, android.graphics.Typeface.NORMAL)
            ui.text(this, TextRole.RowTitle, ink)
            minHeight = ui.px(R.dimen.list_row_min_height)
            setPadding(ui.px(R.dimen.list_row_padding_h), 0, ui.px(R.dimen.list_row_padding_h), 0)
            background = ui.rowRipple()
            setOnClickListener { onClick(this) }
        }
        fun chevron(button: Button, open: Boolean) {
            button.setCompoundDrawablesRelative(null, null, ui.icon(if (open) R.drawable.ic_chevron_down else R.drawable.ic_chevron_right, 20), null)
        }
        val aboutBlock = ui.column().apply {
            val about = disclosureRow("About trust") { b ->
                aboutText.visibility = if (aboutText.visibility == View.VISIBLE) View.GONE else View.VISIBLE
                chevron(b, aboutText.visibility == View.VISIBLE)
                if (Build.VERSION.SDK_INT >= 30) b.stateDescription = if (aboutText.visibility == View.VISIBLE) "Expanded" else "Collapsed"
            }
            chevron(about, false)
            addView(about, LinearLayout.LayoutParams(-1, -2))
            addView(aboutText, LinearLayout.LayoutParams(-1, -2))
        }
        statusList.addView(aboutBlock, LinearLayout.LayoutParams(-1, -2))
        val recheckBox = ui.column().apply {
            setPadding(ui.px(R.dimen.list_row_padding_h), dp(4), ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.list_row_padding_h))
        }
        statusList.addView(recheckBox, LinearLayout.LayoutParams(-1, -2))
        // Not enrolled: the Command-side steps and the credential are one group.
        val enrollHeader = ui.section(access, "Enroll this phone")
        val stepsCard = ui.list(access, inset = ui.px(R.dimen.step_badge) + ui.px(R.dimen.space_md))
        val phone = mono(ui.label("", TextRole.Mono))
        val stepPhone = mono(ui.label("", TextRole.Mono))
        listOf(
            "On the Command computer" to "Open Phone controls and select this phone.",
            "Compare this phone ID" to "",
            "Paste the private credential" to "Transfer it privately from Phone controls.",
        ).forEachIndexed { n, (title, detail) ->
            val row = LinearLayout(this).apply {
                gravity = android.view.Gravity.TOP
                val h = ui.px(R.dimen.list_row_padding_h)
                setPadding(h, ui.px(R.dimen.list_row_padding_v), h, ui.px(R.dimen.list_row_padding_v))
            }
            row.addView(ui.label("${n + 1}", TextRole.Pill, R.color.on_accent).apply {
                gravity = android.view.Gravity.CENTER
                includeFontPadding = false
                background = android.graphics.drawable.GradientDrawable().apply {
                    shape = android.graphics.drawable.GradientDrawable.OVAL
                    setColor(getColor(R.color.accent))
                }
                importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
            }, LinearLayout.LayoutParams(ui.px(R.dimen.step_badge), ui.px(R.dimen.step_badge)).apply { marginEnd = ui.px(R.dimen.space_md) })
            row.addView(ui.column().apply {
                addView(ui.label(title, TextRole.RowTitle))
                if (detail.isNotEmpty()) add(this, ui.label(detail, TextRole.Meta), 2)
                if (n == 1) {
                    add(this, stepPhone, 3)
                    addView(clip("Copy phone ID") { savedInstallation?.deviceId }, LinearLayout.LayoutParams(-2, -2).apply { topMargin = dp(8) })
                }
                contentDescription = "Step ${n + 1}. $title. $detail"
            }, LinearLayout.LayoutParams(0, -2, 1f))
            stepsCard.addView(row, LinearLayout.LayoutParams(-1, -2))
        }
        val secret =
            EditText(this).apply {
                id = View.generateViewId()
                inputType =
                    android.text.InputType.TYPE_CLASS_TEXT or
                        android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD
                isSaveEnabled = false
                hint = "Paste Command credential"
                if (Build.VERSION.SDK_INT >= 26)
                    importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
            }
        ui.input(secret)
        enrollmentInput = secret
        val secretLabel =
            ui.label("Private enrollment credential", TextRole.FieldLabel).apply {
                labelFor = secret.id
            }
        val credential = ui.column().apply {
            val h = ui.px(R.dimen.list_row_padding_h)
            setPadding(h, ui.px(R.dimen.space_md), h, ui.px(R.dimen.space_md))
        }
        stepsCard.addView(credential, LinearLayout.LayoutParams(-1, -2))
        add(credential, secretLabel)
        ui.addPx(credential, secret, ui.px(R.dimen.field_label_gap))
        // #89: feedback sits directly under the field. The preview shows public facts only
        // (never the secret) so the operator can confirm a paste before reviewing.
        val credentialPreview = ui.collapsingLabel(TextRole.Caption, R.color.muted)
        val credentialError = ui.collapsingLabel(TextRole.Caption, R.color.danger)
        credential.addView(credentialPreview, LinearLayout.LayoutParams(-1, -2))
        credential.addView(credentialError, LinearLayout.LayoutParams(-1, -2))
        fun showCredentialError(message: String) {
            val repeated = credentialError.text.toString() == message
            credentialPreview.text = ""
            credentialError.text = message
            secret.requestFocus()
            // Keep the field and its message on screen; repeated identical taps are re-announced.
            credential.post {
                credential.requestRectangleOnScreen(android.graphics.Rect(0, 0, credential.width, credential.height))
            }
            @Suppress("DEPRECATION")
            if (repeated) credentialError.announceForAccessibility(message)
        }
        fun credentialProblem(problem: ControlCrypto.CredentialProblem): String =
            when (problem) {
                ControlCrypto.CredentialProblem.EMPTY ->
                    "Paste the private credential from Phone controls first."
                ControlCrypto.CredentialProblem.NOT_CREDENTIAL ->
                    "This is not a Command credential. Command credentials start with gnss1:"
                ControlCrypto.CredentialProblem.UNREADABLE ->
                    "The credential contains characters Command never issues. Copy it again from Phone controls."
                ControlCrypto.CredentialProblem.INCOMPLETE ->
                    "The credential is incomplete. Copy the whole credential again from Phone controls."
                ControlCrypto.CredentialProblem.MALFORMED ->
                    "The credential is damaged or has extra text. Copy it again from Phone controls."
                ControlCrypto.CredentialProblem.OTHER_PHONE ->
                    "This credential is for a different phone. In Phone controls, enroll the phone whose ID starts with ${savedInstallation?.deviceId?.take(8) ?: "this phone's ID"}."
            }
        secret.addTextChangedListener(object : android.text.TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
            override fun afterTextChanged(s: android.text.Editable?) {
                credentialError.text = ""
                val raw = s?.toString().orEmpty()
                val check = ControlCrypto.checkCredential(raw, savedInstallation?.deviceId)
                credentialPreview.text =
                    if (check is ControlCrypto.CredentialCheck.Valid)
                        "Ready to review · for this phone · Command ID ${check.credential.authority.take(8)}…${check.credential.authority.takeLast(4)} · secret hidden" +
                            if (ControlCrypto.normalizeCredential(raw) != raw) " · spaces and line breaks ignored" else ""
                    else ""
            }
        })
        val paste = ui.button("Paste") {
            // Reads the clipboard only on this explicit tap; the clipboard is left unchanged.
            val text = (getSystemService(CLIPBOARD_SERVICE) as android.content.ClipboardManager)
                .primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(this)?.toString()
            if (text.isNullOrBlank()) {
                showCredentialError("The clipboard is empty. Copy the credential in Phone controls first.")
                return@button
            }
            secret.setText(ControlCrypto.normalizeCredential(text))
            secret.setSelection(secret.length())
            val check = ControlCrypto.checkCredential(text, savedInstallation?.deviceId)
            if (check is ControlCrypto.CredentialCheck.Invalid) showCredentialError(credentialProblem(check.problem))
        }.apply { contentDescription = "Paste credential from clipboard" }
        credential.addView(paste, LinearLayout.LayoutParams(-2, -2).apply { topMargin = dp(8) })
        val secretHint = footer(access, "Issued by Command; never exported.")
        val accessError = ui.collapsingLabel(TextRole.Caption, R.color.danger)
        add(access, accessError)
        var checking = false
        val authorize =
            ui.button("Authorize") {
                val state = savedInstallation ?: return@button
                if (checking || enrollmentSecret != null) return@button
                if (state.controlDisabled) return@button
                if (state.controlEnrollment != null) {
                    checking = true
                    v46Refresh?.invoke()
                    scope.launch {
                        try {
                            app.commandControl.recheck()
                        } catch (e: CancellationException) {
                            throw e
                        } catch (_: Exception) {
                            accessError.text = "Recheck unavailable; current contact is unconfirmed"
                        } finally {
                            checking = false
                            v46Refresh?.invoke()
                        }
                    }
                    return@button
                }
                when (val check = ControlCrypto.checkCredential(secret.text.toString(), state.deviceId)) {
                    is ControlCrypto.CredentialCheck.Invalid -> {
                        showCredentialError(credentialProblem(check.problem))
                        return@button
                    }
                    is ControlCrypto.CredentialCheck.Valid -> Unit
                }
                try {
                    val key = ControlCrypto.parseCredential(secret.text.toString())
                    require(key.device == state.deviceId)
                    secret.text.clear()
                    accessError.text = ""
                    credentialError.text = ""
                    enrollmentSecret = key
                    val reviewedGeneration = state.endpointGeneration
                    // Unauthenticated hint only: a mismatch is worth a warning, a match proves nothing.
                    val otherCommand = state.authority?.takeIf { it != key.authority }?.let {
                        "\n\nThe Command at the saved address reported a different Command ID. Check that this credential came from that Command."
                    } ?: ""
                    AlertDialog.Builder(this)
                        .setTitle("Authorize Command?")
                        .setMessage(
                            "This phone UUID\n${state.deviceId}\n\nCommand UUID from credential\n${key.authority}\n\nCompare Command identities before authorizing.$otherCommand"
                        )
                        .setNegativeButton("Cancel", null)
                        .setPositiveButton("Authorize") { _, _ ->
                            val approved = enrollmentSecret
                            enrollmentSecret = null
                            if (approved == null) {
                                showCredentialError(
                                    "Authorization review expired; paste the private credential and compare identities again.")
                            } else
                                app.workScope.launch {
                                    try {
                                        app.commandControl.bind(
                                            approved,
                                            expectedGeneration = reviewedGeneration,
                                        ) {
                                            app.controlKeys.save(approved)
                                        }
                                    } catch (_: Exception) {
                                        withContext(Dispatchers.Main) {
                                            showCredentialError(
                                                "Authorization failed; verify identity and secure storage")
                                        }
                                    }
                                }
                        }
                        .setOnDismissListener { enrollmentSecret = null }
                        .showRefined()
                } catch (_: Exception) {
                    showCredentialError(credentialProblem(ControlCrypto.CredentialProblem.MALFORMED))
                }
            }
        ui.style(authorize, primary = true)
        add(access, authorize, 16)
        val recheck = ui.button("Recheck") { authorize.performClick() }
        add(recheckBox, recheck)
        // Not enrolled: trust facts follow the enrollment steps; once enrolled they join the status group.
        val trustHeader = ui.section(access, "Trust")
        val trustList = ui.list(access)
        var trustInStatus: Boolean? = null
        var accessWasEnrolled: Boolean? = null
        fun placeTrust(inStatus: Boolean) {
            if (trustInStatus == inStatus) return
            trustInStatus = inStatus
            detach(lastVerifiedRow)
            detach(aboutBlock)
            val target = if (inStatus) statusList else trustList
            val at = if (inStatus) statusList.indexOfChild(recheckBox) else trustList.childCount
            target.addView(aboutBlock, at, LinearLayout.LayoutParams(-1, -2))
            target.addView(lastVerifiedRow, at, LinearLayout.LayoutParams(-1, -2))
        }
        placeTrust(false)
        // Enrolled: each identity once, full width, with its own copy action.
        val identityHeader = ui.section(access, "Identity")
        val identityList = ui.list(access)
        val authority = mono(ui.label("", TextRole.Mono))
        fun identityRow(title: String, id: TextView, copyLabel: String, value: () -> String?) {
            identityList.addView(ui.column().apply {
                val h = ui.px(R.dimen.list_row_padding_h)
                setPadding(h, ui.px(R.dimen.space_sm), h, ui.px(R.dimen.list_row_padding_v))
                addView(LinearLayout(this@MainActivity).apply {
                    gravity = android.view.Gravity.CENTER_VERTICAL
                    addView(ui.label(title, TextRole.RowTitle), LinearLayout.LayoutParams(0, -2, 1f))
                    addView(clip("Copy") { value() }.apply { contentDescription = copyLabel }, LinearLayout.LayoutParams(-2, -2))
                })
                add(this, id, 2)
            }, LinearLayout.LayoutParams(-1, -2))
        }
        identityRow("Authorized Command ID", authority, "Copy Command ID") { savedInstallation?.controlAuthority }
        identityRow("This phone ID", phone, "Copy phone ID") { savedInstallation?.deviceId }
        val identityAddress = valueRow(identityList, "Saved Command address", addressValue())
        // Evidence and change access are rendered below once their owners are bound.
        val accessTrust = ui.column()
        add(access, accessTrust)
        val manage = page("Manage Command access", "Command access")
        val managementError = ui.collapsingLabel(TextRole.Caption, R.color.danger, gap = 0)
        add(manage, managementError)
        fun manageOperation(operation: suspend () -> Unit) {
            app.workScope.launch {
                try {
                    operation()
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    withContext(Dispatchers.Main) {
                        managementError.text =
                            "Access change could not be saved; previous authority remains authoritative. Retry after checking storage."
                    }
                }
            }
        }
        val changeAccessHeader = ui.section(manage, "Change access")
        val disableAccess = action(manage, "Disable remote control") {
            AlertDialog.Builder(this)
                .setTitle("Disable remote control?")
                .setMessage(
                    "New instructions will be unavailable; pending results remain retained."
                )
                .setNegativeButton("Cancel", null)
                .setPositiveButton("Disable") { _, _ ->
                    manageOperation { app.commandControl.disable() }
                }
                .showRefined()
        }
        ui.style(disableAccess, danger = true)
        val reenrollAccess = action(manage, "Re-enroll Command") {
            AlertDialog.Builder(this)
                .setTitle("Start re-enrollment?")
                .setMessage("The current authority must not be silently replaced.")
                .setNegativeButton("Cancel", null)
                .setPositiveButton("Continue") { _, _ ->
                    manageOperation {
                        app.commandControl.changeSettings {
                            val state = app.repository.state()
                            app.repository.settings(
                                state.partyId,
                                state.partyName,
                                state.endpoint,
                                state.localInterval,
                                true,
                            )
                        }
                        withContext(Dispatchers.Main) { navigate("Command access") }
                    }
                }
                .showRefined()
        }
        routeParents["Policy details"] = "Tracking policy"
        // The retained More evidence disclosure already mirrors this authoritative source.
        // Keep one presentation rather than exposing the same trust evidence twice.
        detach(commandTrustEvidence)
        val diagnostics = routes.getValue("Diagnostics")
        val healthPanel = healthRows.getValue("GNSS").parent as LinearLayout
        detach(healthPanel)
        rootTitle(diagnostics, "Diagnostics")
        // v3: one Diagnostics page with Health / Activity / Tools segments.
        val segmentBar = LinearLayout(this).apply {
            background = ui.shape(R.color.secondary_surface, R.dimen.radius_button, null)
            ui.px(R.dimen.segment_inset).let { setPadding(it, it, it, it) }
        }
        add(diagnostics, segmentBar, 12)
        val healthSeg = ui.column()
        val activitySeg = ui.column()
        val toolsSeg = ui.column()
        val segments = linkedMapOf("Health" to healthSeg, "Activity" to activitySeg, "Tools" to toolsSeg)
        segments.values.forEach { add(diagnostics, it, 12) }
        val segmentButtons = linkedMapOf<String, Button>()
        fun styleChoice(button: Button, selected: Boolean) {
            ui.quiet(button)
            button.isSelected = selected
            button.gravity = android.view.Gravity.CENTER
            button.minHeight = ui.px(R.dimen.control_height)
            button.setTextColor(getColor(if (selected) R.color.ink else R.color.muted))
            button.setTypeface(null, if (selected) android.graphics.Typeface.BOLD else android.graphics.Typeface.NORMAL)
            button.background = if (selected) ui.shape(R.color.surface, R.dimen.radius_button, R.color.line) else null
        }
        fun selectSegment(name: String) {
            if (diagnosticsSegment == "Tools" && name != "Tools") app.physicalButtonTest.activityPaused()
            diagnosticsSegment = name
            segments.forEach { (key, seg) -> seg.visibility = if (key == name) View.VISIBLE else View.GONE }
            segmentButtons.forEach { (key, button) ->
                styleChoice(button, key == name)
                button.contentDescription = "$key${if (key == name) ", selected" else ""}"
            }
            if (name == "Tools") refreshPhysicalButtonHistory()
        }
        for (name in segments.keys) {
            val button = ui.button(name) { selectSegment(name) }
            segmentButtons[name] = button
            segmentBar.addView(button, LinearLayout.LayoutParams(0, -2, 1f))
        }
        val overviewRows =
            listOf("GNSS", "Storage", "Command", "Sync", "SOS", "Device space", "Remote control").map { healthRows.getValue(it) }
        healthPanel.removeAllViews()
        overviewRows.forEach { detach(it); healthPanel.addView(it) }
        add(healthSeg, healthPanel)
        // Same bordered list surface as every other grouped list; dividers only between peers.
        healthPanel.background = ui.shape(R.color.surface)
        healthPanel.setPadding(dp(4), 0, dp(4), 0)
        healthPanel.showDividers = LinearLayout.SHOW_DIVIDER_MIDDLE
        healthPanel.dividerPadding = dp(10)
        healthPanel.dividerDrawable =
            android.graphics.drawable.GradientDrawable().apply {
                setColor(getColor(R.color.line))
                setSize(1, ui.px(R.dimen.stroke))
            }
        // Activity: type chips over the existing record owners (instructions, alerts, SOS).
        val activityChips = LinearLayout(this)
        // Chips scroll sideways instead of wrapping or shrinking below 48dp at large text.
        val activityChipScroll = android.widget.HorizontalScrollView(this).apply {
            isHorizontalScrollBarEnabled = false
            addView(activityChips)
        }
        val activitySearch =
            EditText(this).apply {
                hint = "Search activity"
                isSingleLine = true
                imeOptions = android.view.inputmethod.EditorInfo.IME_ACTION_SEARCH
                setText(activityQuery)
            }
        ui.input(activitySearch)
        add(activitySeg, activitySearch)
        activitySearch.addTextChangedListener(
            object : android.text.TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) = Unit
                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = Unit
                override fun afterTextChanged(s: android.text.Editable?) {
                    if (activityQuery == s.toString()) return
                    activityQuery = s.toString()
                    refreshActivity?.invoke()
                }
            }
        )
        add(activitySeg, activityChipScroll, 12)
        var openActivityFilter: () -> Unit = {}
        lateinit var activityFilterChip: Button
        val activityBoxes = linkedMapOf("Instructions" to ui.column(), "Alerts" to ui.column(), "SOS" to ui.column())
        activityBoxes.values.forEach { add(activitySeg, it) }
        val chipButtons = linkedMapOf<String, Button>()
        fun selectActivity(kind: String) {
            diagnosticsActivity = kind
            activityBoxes.forEach { (key, box) -> box.visibility = if (kind == "All" || kind == key) View.VISIBLE else View.GONE }
            chipButtons.forEach { (key, chip) ->
                styleChoice(chip, key == kind)
                chip.setPadding(dp(12), 0, dp(12), 0)
                chip.minWidth = ui.px(R.dimen.control_height)
                chip.minimumWidth = ui.px(R.dimen.control_height)
                chip.maxLines = 1
                chip.background = ui.shape(if (key == kind) R.color.positive_surface else R.color.surface, R.dimen.radius_pill, if (key == kind) null else R.color.line)
                chip.setTextColor(getColor(if (key == kind) R.color.accent else R.color.ink))
                chip.contentDescription = "$key${if (key == kind) ", selected" else ""}"
            }
        }
        fun styleFilterChip() {
            val off = 3 - activityOutcomes.size
            styleChoice(activityFilterChip, false)
            activityFilterChip.text = if (off == 0) "Filters" else "Filters · $off off"
            activityFilterChip.setPadding(dp(12), 0, dp(12), 0)
            activityFilterChip.minWidth = ui.px(R.dimen.control_height)
            activityFilterChip.minimumWidth = ui.px(R.dimen.control_height)
            activityFilterChip.maxLines = 1
            activityFilterChip.background = ui.shape(R.color.surface, R.dimen.radius_pill, R.color.line)
            activityFilterChip.setTextColor(getColor(R.color.ink))
            activityFilterChip.contentDescription = "${activityFilterChip.text}. Filter activity by outcome"
        }
        for (kind in listOf("All", "Instructions", "Alerts", "SOS")) {
            val chip = ui.button(kind) { selectActivity(kind) }
            chipButtons[kind] = chip
            activityChips.addView(chip, LinearLayout.LayoutParams(-2, -2).apply { if (kind != "All") marginStart = dp(6) })
        }
        activityFilterChip = ui.button("Filters") { openActivityFilter() }
        activityChips.addView(activityFilterChip, LinearLayout.LayoutParams(-2, -2).apply { marginStart = dp(6) })
        styleFilterChip()
        v3Segment = { target ->
            when (target) {
                "Instructions", "Alerts", "SOS" -> { selectSegment("Activity"); selectActivity(target) }
                else -> selectSegment(target)
            }
        }
        routeParents["SOS event history"] = "Diagnostics"
        // The reference layer's in-page "‹ parent" link and title duplicate the app bar (and
        // named the superseded parent). Keep the two indexed header slots, but hide them.
        for (i in 0 until minOf(2, sosHistoryPage.childCount)) sosHistoryPage.getChildAt(i).visibility = View.GONE
        listOf(sosHistoryPage, sosDetailPage, instructionDetailsPage).forEach { pagePadding(it) }
        // Re-present rows already rendered by the reference layer with the V4.6 spacing.
        while (sosHistoryPage.childCount > 2) sosHistoryPage.removeViewAt(2)
        renderSosHistory(sosRows)
        // Saved data & sync is the single recovery destination: real Room counts, unresolved
        // rows, last durable ACK, Sync All Now, the existing confirmed Retry and export.
        val saved = page("Saved data & sync", "Diagnostics")
        // v3: one grouped list (Waiting on phone, Delivered to Command, Unresolved, Last
        // Command ACK) over the same Room-count owners, then sync progress and actions.
        val savedList = ui.list(saved)
        valueRow(savedList, "Waiting on phone", plainValue(pendingDetail))
        valueRow(savedList, "Delivered to Command", plainValue(deliveredDetail))
        valueRow(savedList, "Unresolved", plainValue(unresolvedDetail))
        valueRow(savedList, "Last Command ACK", plainValue(ackDetail))
        val savedCard = ui.column().apply {
            setPadding(ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.list_row_padding_v), ui.px(R.dimen.list_row_padding_h), ui.px(R.dimen.list_row_padding_v))
        }
        savedList.addView(savedCard, LinearLayout.LayoutParams(-1, -2))
        // Saved-GNSS sync state and progress: the same Room-count based summary/percentage owners.
        val syncState = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        for (v in listOf(historySummary, historyProgressLabel)) {
            detach(v)
            v.setPadding(0, 0, 0, 0)
            v.includeFontPadding = false
        }
        ui.text(historySummary, TextRole.Label)
        ui.text(historyProgressLabel, TextRole.Meta)
        syncState.addView(historySummary, LinearLayout.LayoutParams(0, -2, 1f))
        add(savedCard, syncState)
        // v3: the rows above carry the counts; a 0/0 "Queue clear" bar read as delivered.
        detach(historyProgressBar)
        val savedSync = action(savedCard, "Sync All Now", true) { syncNowButton.performClick() }
        detach(retryButton)
        ui.style(retryButton)
        add(savedCard, retryButton, 8)
        val recoveryFailure =
            ui.label("", TextRole.Caption, R.color.danger).apply {
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
                visibility = View.GONE
            }
        add(savedCard, recoveryFailure, 6)
        export(savedCard, "Export evidence")
        val tools = routes.getValue("Diagnostic tools")
        tools.removeAllViews()
        pagePadding(tools)
        val physicalCard = ui.card(tools, 0)
        val physicalHead = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        physicalHead.addView(ui.label("Physical-key test", TextRole.Heading), LinearLayout.LayoutParams(0, -2, 1f))
        detach(physicalButtonStatus)
        physicalHead.addView(physicalButtonStatus, LinearLayout.LayoutParams(-2, -2).apply { marginStart = dp(8) })
        add(physicalCard, physicalHead)
        add(
            physicalCard,
            ui.label("Volume SOS shortcut pauses during the test", TextRole.Caption),
            6,
        )
        val testActions = LinearLayout(this)
        for (button in listOf(physicalButtonStart, physicalButtonStop)) {
            detach(button)
            ui.style(button)
            testActions.addView(
                button,
                LinearLayout.LayoutParams(0, -2, 1f).apply {
                    if (button === physicalButtonStop) leftMargin = dp(8)
                },
            )
        }
        ui.equalHeights(testActions)
        add(physicalCard, testActions, 12)
        // Results exist only after a real Activity key event; until then nothing is shown.
        val results = ui.column().apply { visibility = View.GONE }
        val observed = LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        observed.addView(ui.label("Detected key events", TextRole.Label), LinearLayout.LayoutParams(0, -2, 1f))
        detach(physicalButtonClear)
        ui.quiet(physicalButtonClear)
        observed.addView(physicalButtonClear, LinearLayout.LayoutParams(-2, -2))
        add(results, observed)
        add(results, physicalButtonSummary, 2)
        ui.text(physicalButtonSummary, TextRole.Meta)
        physicalButtonSummary.setPadding(0, 0, 0, 0)
        add(results, physicalButtonPanel, 8)
        physicalButtonPanel.background = null
        physicalButtonPanel.setPadding(0, 0, 0, 0)
        add(results, ui.button("Export test results") { exportButton.performClick() }.also { ui.style(it) }, 12)
        ui.text(physicalButtonEvents, TextRole.Mono)
        physicalButtonEvents.setLineSpacing(dp(3).toFloat(), 1f)
        add(physicalCard, results, 14)
        physicalResults = results
        // Diagnostic export: one action, one line of context, real success/failure feedback.
        val exportCard = ui.card(tools)
        add(exportCard, ui.label("Diagnostic export", TextRole.Heading))
        detach(exportButton)
        ui.style(exportButton)
        add(exportCard, exportButton, 12)
        detach(exportStatus)
        add(exportCard, exportStatus, 2)
        scope.launch {
            app.operational.collect { op ->
                val status = op.diagnosticExportStatus
                exportStatus.visibility = if (status == null) View.GONE else View.VISIBLE
                exportStatus.setTextColor(getColor(when (status) {
                    getString(R.string.diagnostics_exported) -> R.color.accent
                    getString(R.string.diagnostics_export_failed), getString(R.string.diagnostics_no_picker) -> R.color.danger
                    else -> R.color.muted
                }))
            }
        }
        physicalButtonDetails =
            ui.label("Physical test evidence loading…", 12f, true).also {
                add(routes.getValue("Advanced logs"), it, 12)
            }
        section(tools, "Advanced")
        menu(tools, "Advanced logs", "")
        // Keep the canonical full console as the advanced history workflow.
        val console = routes.getValue("Command Instructions")
        routes["History search & filters"] = console
        routes["Command Instructions"] = ui.column().also { container.addView(it) }
        routeParents["History search & filters"] = "Command Instructions"
        val recentPage = routes.getValue("Command Instructions")
        pagePadding(recentPage)
        // One list surface (no card around the list), then the page action. Activity owns search/filters.
        val recent = ui.column().apply { tag = "v46-records" }
        add(recentPage, recent)
        export(recentPage, "Export sanitized journal")
        // The app bar owns Back/title. Superseded outcome shortcuts must not compete
        // with the approved single transactional Filter history action.
        (console.getChildAt(0) as? Button)
            ?.takeIf { it.text.startsWith("‹") }
            ?.let { console.removeView(it) }
        (console.getChildAt(0) as? TextView)
            ?.takeIf { it.text == "Command Instructions" }
            ?.let { console.removeView(it) }
        (console.getChildAt(0) as? LinearLayout)
            ?.takeIf { row ->
                (0 until row.childCount)
                    .map { row.getChildAt(it) }
                    .filterIsInstance<Button>()
                    .map { it.text.toString() }
                    .toSet() == setOf("All", "Applied", "Blocked", "Pending")
            }
            ?.let { console.removeView(it) }
        // Replace duplicated filter entry buttons with one transactional switch dialog.
        val existingFilters =
            (0 until console.childCount)
                .map { console.getChildAt(it) }
                .filterIsInstance<Button>()
                .filter { it.text == "Filters" }
        existingFilters.forEach { console.removeView(it) }
        fun outcomeFilter(outcomes: MutableSet<String>, onApply: () -> Unit) {
            val inset = ui.px(R.dimen.dialog_padding)
            val body = ui.column().apply { setPadding(inset, dp(4), inset, dp(8)) }
            val switches = linkedMapOf<String, Switch>()
            for ((key, label) in
                listOf(
                    "applied" to "Applied",
                    "unknown" to "Unknown",
                    "rejected" to "Rejected / blocked",
                )) {
                val choice =
                    Switch(this).apply {
                        text = label
                        isChecked = key in outcomes
                    }
                ui.switchRow(choice)
                switches[key] = choice
                body.addView(choice)
            }
            lateinit var filterDialog: AlertDialog
            add(body, ui.button("Canonical categories") {
                filterDialog.dismiss()
                navigate("Instruction filters")
            }.apply {
                ui.quiet(this)
                // A start-aligned text link shares the switch labels' leading edge.
                gravity = android.view.Gravity.START or android.view.Gravity.CENTER_VERTICAL
                setPadding(0, paddingTop, 0, paddingBottom)
            }, 4)
            filterDialog = AlertDialog.Builder(this)
                .setTitle("Filter history")
                .setView(ui.dialogContent(body))
                .setNegativeButton("Cancel", null)
                .setPositiveButton("Apply filters") { _, _ ->
                    outcomes.clear()
                    switches.filterValues { it.isChecked }.keys.forEach { outcomes.add(it) }
                    onApply()
                }
                .showRefined()
        }
        action(console, "Filter history") { outcomeFilter(v46Outcomes) { refreshConsole?.invoke() } }
        openActivityFilter = { outcomeFilter(activityOutcomes) { refreshActivity?.invoke() } }
        ui.input(instructionFilter)
        consoleFilters.values.forEach { ui.selector(it) }
        // Canonical selector captions use the shared form-field label grammar.
        consoleFilters.values.forEach { spinner ->
            val host = spinner.parent as? ViewGroup ?: return@forEach
            (0 until host.childCount).map { host.getChildAt(it) }
                .filterIsInstance<TextView>()
                .filter { it.labelFor == spinner.id }
                .forEach { caption ->
                    ui.text(caption, TextRole.FieldLabel)
                    caption.includeFontPadding = false
                    caption.setPadding(0, if (host.indexOfChild(caption) == 0) 0 else dp(14), 0, dp(6))
                }
        }
        routeParents["Instruction filters"] = "History search & filters"
        val alertsPage = page("Phone Alerts", "Diagnostics")
        val alertCard = ui.card(alertsPage, 0)
        val alertTitle = ui.label("Phone alert", TextRole.Heading)
        val alertBadge = ui.label("Unknown", TextRole.Pill)
        val alertHeading =
            LinearLayout(this).apply { gravity = android.view.Gravity.CENTER_VERTICAL }
        alertHeading.addView(alertTitle, LinearLayout.LayoutParams(0, -2, 1f))
        alertHeading.addView(alertBadge, LinearLayout.LayoutParams(-2, -2).apply { marginStart = dp(8) })
        add(alertCard, alertHeading)
        val alertSummary = ui.label("Reading alert history", TextRole.Caption)
        add(alertCard, alertSummary, 4)
        // Four separate facts: output attempt/stop, recipient ACK and Command custody are
        // independent. An output attempt never claims the alert was heard.
        val alertFacts = ui.column().apply { visibility = View.GONE }
        add(alertCard, alertFacts, 12)
        val alertOutput = ui.fact(alertFacts, "Output", "Unknown")
        val alertAck = ui.fact(alertFacts, "Recipient ACK", "Pending")
        val alertCustody = ui.fact(alertFacts, "Command custody", "Unconfirmed")
        val alertFailure =
            ui.label("", TextRole.Caption, R.color.danger).apply {
                accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
            }
        add(alertCard, alertFailure, 6)
        lateinit var alertAction: Button
        // The alert the card currently asks the recipient to act on; null when filters hide it.
        var cardActiveAlert: CommandRecord? = null
        alertAction =
            action(alertCard, "Acknowledge / Stop Alert", true) {
                val row = cardActiveAlert
                if (row == null) {
                    instructionFilter.setText("")
                    consoleFilters.getValue("Command type").setSelection(6)
                    consoleFilters.getValue("Command outcome").setSelection(0)
                    consoleFilters.getValue("Received time").setSelection(0)
                    v46Outcomes.addAll(listOf("applied", "unknown", "rejected"))
                    instructionPage = 0
                    navigate("History search & filters")
                    return@action
                }
                val spec =
                    runCatching { PhoneAlertSpec.parse(Protocol.parse(row.requested)) }.getOrNull()
                AlertDialog.Builder(this)
                    .setTitle("Urgent phone alert")
                    .setMessage(
                        "${spec?.message.orEmpty()}\n${row.reason}\nActual sound/vibration is unverified."
                    )
                    .setNegativeButton("Close", null)
                    .setPositiveButton("Acknowledge") { _, _ ->
                        app.workScope.launch { app.acknowledgePhoneAlert(row.id) }
                    }
                    .apply {
                        if (row.localOutputStoppedAt == 0L)
                            setNeutralButton("Stop output") { _, _ ->
                                app.workScope.launch { app.stopPhoneAlertOutput(row.id) }
                            }
                    }
                    .showRefined()
            }
        export(alertCard, "Export alert journal")
        val alertNoMatch = ui.label("No matching phone alerts", TextRole.RowTitle, R.color.muted).apply { visibility = View.GONE }
        add(alertsPage, alertNoMatch, 4)
        fun records(all: List<CommandRecord>, force: Boolean = false) {
            if (!force && v46Records == all && recent.childCount > 0) return
            v46Records = all
            val rows = all.filter(::activityMatches)
            recent.removeAllViews()
            recent.background = null
            if (all.isEmpty() || rows.isEmpty()) {
                // Empty state: one quiet card, same surface as a populated list.
                recent.background = ui.shape(R.color.surface)
                val pad = ui.px(R.dimen.card_padding)
                recent.setPadding(pad, pad, pad, pad)
                if (all.isEmpty()) {
                    add(recent, ui.label("No received instructions", TextRole.RowTitle))
                } else {
                    add(recent, ui.label("No matching instructions", TextRole.RowTitle))
                }
            } else recent.setPadding(0, 0, 0, 0)
            val list = if (rows.isEmpty()) null else ui.list(recent)
            rows.take(20).forEach { row ->
                ui.menu(
                        list!!,
                        commandTypeLabel(row.operation),
                        shortCommandTime(row.received),
                        commandStateLabel(row.state) to commandTone(row),
                    ) { showInstruction(row) }
                    .apply {
                        (layoutParams as LinearLayout.LayoutParams).topMargin = 0
                        background = ui.rowRipple()
                        contentDescription =
                            "${commandTypeLabel(row.operation)}. ${commandStateLabel(row.state)}. Open instruction details"
                        setOnClickListener { showInstruction(row) }
                    }
            }
            // The journal lists unconfirmed results first; the card wants the most recently received alert.
            val alerts = all.filter { it.trusted && it.operation == "alert" }.sortedByDescending { it.received }
            val activeAlert =
                alerts.firstOrNull { it.state in listOf("output_attempted", "alert_blocked", "unknown") }
            // Search and outcome filters pick the newest matching alert, preferring the active one.
            val latestAlert =
                activeAlert?.takeIf(::activityMatches) ?: alerts.firstOrNull(::activityMatches)
            val active = activeAlert?.takeIf { it === latestAlert }
            cardActiveAlert = active
            val alertShown = latestAlert != null || (alerts.isEmpty() && activityQuery.isBlank())
            alertCard.visibility = if (alertShown) View.VISIBLE else View.GONE
            alertNoMatch.visibility = if (alertShown) View.GONE else View.VISIBLE
            val latestSpec =
                latestAlert?.let {
                    runCatching { PhoneAlertSpec.parse(Protocol.parse(it.requested)) }.getOrNull()
                }
            alertTitle.text =
                if (latestAlert == null) "Phone alerts"
                else if (latestSpec?.mode == "urgent") "Urgent alert" else "Phone alert"
            // Semantic tone only: amber = needs the recipient; teal = acknowledged; neutral = none/history.
            val (badge, tone) =
                when {
                    active?.state == "alert_blocked" -> "Blocked" to StatusTone.WARNING
                    active != null -> "ACK pending" to StatusTone.WARNING
                    latestAlert?.state == "recipient_acknowledged" -> "Acknowledged" to StatusTone.POSITIVE
                    latestAlert != null -> "History" to StatusTone.NEUTRAL
                    else -> "None" to StatusTone.NEUTRAL
                }
            alertBadge.text = badge
            ui.statusPill(alertBadge, tone)
            alertSummary.text =
                latestSpec?.message?.takeIf { it.isNotBlank() }
                    ?: if (latestAlert == null) "No received phone alerts" else commandStateLabel(latestAlert.state)
            alertFacts.visibility = if (latestAlert == null) View.GONE else View.VISIBLE
            latestAlert?.let { row ->
                alertOutput.text =
                    when {
                        row.state == "alert_blocked" -> "Blocked by Android"
                        row.localOutputStoppedAt > 0 -> "Stopped locally"
                        row.localOutputStopRequestedAt > 0 -> "Stop requested · unconfirmed"
                        row.attempted -> "Attempted · audibility unverified"
                        else -> "Unconfirmed"
                    }
                alertAck.text = if (row.state == "recipient_acknowledged") "Acknowledged" else "Pending"
                alertCustody.text = if (row.confirmed) "Confirmed" else "Unconfirmed"
            }
            alertAction.text =
                if (active != null) "Acknowledge / Stop Alert" else "View alert history"
            // Primary only while the recipient has something to do.
            ui.style(alertAction, primary = active != null)
            alertAction.isEnabled = true
        }
        scope.launch {
            app.repository.dao
                .observeCommands()
                .catch { alertSummary.text = "Alert history unavailable" }
                .collect { records(it) }
        }
        refreshActivity = {
            records(v46Records, force = true)
            while (sosHistoryPage.childCount > 2) sosHistoryPage.removeViewAt(2)
            renderSosHistory(sosAll)
            styleFilterChip()
        }
        for (name in listOf("Policy details", "Storage health", "Identity & verification details", "Advanced logs", "Instruction filters")) {
            val destination = routes.getValue(name)
            (destination.getChildAt(0) as? Button)?.takeIf { it.text.startsWith("‹") }?.let { destination.removeView(it) }
            (destination.getChildAt(0) as? TextView)?.takeIf { it.text == name }?.let { destination.removeView(it) }
            pagePadding(destination)
            (destination.getChildAt(0)?.layoutParams as? LinearLayout.LayoutParams)?.topMargin = 0
        }
        fun structured(view: TextView) {
            val parent = view.parent as? LinearLayout ?: return
            val index = parent.indexOfChild(view)
            val params = view.layoutParams
            val separateGroups = parent.background == null
            if (parent in listOf(routes["Policy details"], routes["Storage health"], routes["Identity & verification details"])) {
                (params as? LinearLayout.LayoutParams)?.topMargin = if (index == 0) 0 else dp(12)
            }
            parent.removeView(view)
            // The existing single-fact card is now supplied by the shared fact presentation.
            if (parent.childCount == 0 && parent.background != null) {
                parent.background = null
                parent.setPadding(0, 0, 0, 0)
            }
            parent.addView(ui.evidence(view, separateGroups), index, params)
        }
        listOf(reportingDetails, reportingPolicy, serviceReadiness, diagnosticsSummary, diagnosticTrust).forEach(::structured)
        val identityPage = routes.getValue("Identity & verification details")
        // Existing identity/contact cards retain their bound sources and copy controls.
        (0 until identityPage.childCount).map { identityPage.getChildAt(it) }
            .filterIsInstance<LinearLayout>().forEach { panel ->
                (0 until panel.childCount).map { panel.getChildAt(it) }.filterIsInstance<TextView>().filter { it.visibility != View.GONE }.forEach(::structured)
            }
        // Command access shows identity and contact as rows of its own; from the retired
        // identity page only the single authoritative evidence disclosure is kept.
        val evidenceList = ui.list(accessTrust, 20)
        // #90: one Evidence & rejection reasons disclosure whose rows are peers of the same
        // list. Identity, address, contact state and last verified response already have
        // their own rows above; this group shows only the facts that live nowhere else.
        identityPage.removeAllViews()
        var evidenceOpen = false
        val evidenceRows = mutableListOf<View>()
        // Footer under the group, like Change access: a note never sits below a divider.
        val evidenceNote = footer(
            accessTrust,
            "Empty authenticated polls update response evidence, not the instruction journal. Wi-Fi and message ACK do not establish remote-control trust.",
        )
        val evidenceTitle = "Evidence & rejection reasons"
        lateinit var evidenceEntry: LinearLayout
        fun evidenceEntryState() {
            ui.expand(evidenceEntry, evidenceOpen)
            (evidenceRows + evidenceNote).forEach { it.visibility = if (evidenceOpen) View.VISIBLE else View.GONE }
        }
        evidenceEntry = ui.menu(evidenceList, evidenceTitle, "Loading…") {
            evidenceOpen = !evidenceOpen
            evidenceEntryState()
        }
        evidenceEntryState()
        var renderedEvidence: Any? = null
        renderAccessEvidence = { history ->
            val state = savedInstallation
            val groups = securityRejections(state, history)
            val lastAuthenticated = lastAuthenticatedEvidence(state, history)
            val signature = listOf(state?.controlEnrollment, groups, lastAuthenticated)
            if (signature != renderedEvidence) {
                renderedEvidence = signature
                evidenceRows.forEach(evidenceList::removeView)
                evidenceRows.clear()
                // A time wraps as one unit rather than splitting "2 Dec · 19:17 UTC".
                fun unbroken(time: String) = time.replace(' ', '\u00A0')
                val total = groups.sumOf { it.records.size }
                val summary =
                    if (total == 0) "No security rejections"
                    else "$total security ${if (total == 1) "rejection" else "rejections"} · latest ${unbroken(shortCommandTime(groups.first().latest.received))}"
                ((evidenceEntry.getChildAt(0) as LinearLayout).getChildAt(1) as TextView).text = summary
                evidenceEntry.contentDescription = "$evidenceTitle. $summary"
                fun added() = evidenceList.getChildAt(evidenceList.childCount - 1).also { evidenceRows += it }
                valueRow(
                    evidenceList,
                    "Last authenticated instruction or result",
                    ui.label(lastAuthenticated?.let(::shortCommandTime) ?: "None", TextRole.Value, R.color.muted)
                        .apply { setTextIsSelectable(true) },
                )
                added()
                if (groups.isEmpty()) {
                    valueRow(evidenceList, "Security rejections", ui.label("None", TextRole.Value, R.color.muted))
                    added()
                }
                // One row per canonical reason, newest first; the record opens the existing
                // Activity detail sheet (reason, explanation, Copy security event ID, Export).
                for (group in groups) {
                    val count = group.records.size
                    ui.menu(
                        evidenceList,
                        commandReasonTitle(group.reason),
                        "${group.reason} · $count ${if (count == 1) "rejection" else "rejections"} · latest ${unbroken(shortCommandTime(group.latest.received))}",
                    ) { showInstruction(group.latest) }
                    added()
                }
            }
            evidenceEntryState()
        }
        // Re-enroll and Disable are rows of one Change access group, shown only when they apply.
        detach(managementError)
        add(accessTrust, managementError, 12)
        detach(changeAccessHeader)
        accessTrust.addView(changeAccessHeader, changeAccessHeader.layoutParams)
        val changeList = ui.list(accessTrust)
        for ((button, ink) in listOf(reenrollAccess to R.color.accent, disableAccess to R.color.danger)) {
            detach(button)
            ui.quiet(button)
            ui.text(button, TextRole.RowTitle, ink)
            button.gravity = android.view.Gravity.START or android.view.Gravity.CENTER_VERTICAL
            button.minHeight = ui.px(R.dimen.list_row_min_height)
            button.setPadding(ui.px(R.dimen.list_row_padding_h), 0, ui.px(R.dimen.list_row_padding_h), 0)
            button.background = ui.rowRipple()
            changeList.addView(button, LinearLayout.LayoutParams(-1, -2))
        }
        val changeFooter = footer(accessTrust, "Saved data stays on this phone in both cases.")
        // v3: Manage access & trust and Policy details are part of their owner pages.
        run {
            manage.removeAllViews()
            val policyPage = routes.getValue("Policy details")
            val details = (0 until policyPage.childCount).map { policyPage.getChildAt(it) }
            policyPage.removeAllViews()
            // Policy details facts are presented by the In effect list on Tracking policy.
            details.forEach { detach(it) }
            // Diagnostics: the existing record/recovery/tool owners render inside segments.
            fun embed(target: LinearLayout, page: LinearLayout, header: String?) {
                detach(page)
                page.setPadding(0, 0, 0, 0)
                page.visibility = View.VISIBLE
                header?.let { section(target, it) }
                add(target, page)
            }
            embed(healthSeg, saved, "Saved data & sync")
            embed(toolsSeg, tools, null)
            embed(activityBoxes.getValue("Instructions"), recentPage, "Command instructions")
            embed(activityBoxes.getValue("Alerts"), alertsPage, "Phone alerts")
            embed(activityBoxes.getValue("SOS"), sosHistoryPage, "SOS records")
            routeParents["History search & filters"] = "Diagnostics"
            selectActivity(diagnosticsActivity)
            selectSegment(diagnosticsSegment)
        }
                fun technical(view: TextView) {
            val parent = view.parent as? LinearLayout ?: return
            val index = parent.indexOfChild(view)
            val params = view.layoutParams
            parent.removeView(view)
            ui.text(view, TextRole.Mono)
            view.setTextIsSelectable(true)
            view.setPadding(dp(12), dp(12), dp(12), dp(12))
            val scroller = ui.dialogContent(ui.column().apply { addView(view, LinearLayout.LayoutParams(-1, -2)) }, 232)
            scroller.background = ui.surface()
            scroller.isNestedScrollingEnabled = true
            parent.addView(scroller, index, params)
        }
        // Advanced logs: the same bound evidence, presented as grouped label/value rows.
        fun facts(view: TextView, order: List<String> = emptyList(), sectionOf: (String, String) -> String) {
            val parent = view.parent as? LinearLayout ?: return
            val index = parent.indexOfChild(view)
            val params = view.layoutParams
            parent.removeView(view)
            // Each later source keeps a section gap above its first heading.
            (params as? LinearLayout.LayoutParams)?.topMargin = if (index == 0) 0 else ui.px(R.dimen.section_top)
            parent.addView(ui.facts(view, order, sectionOf), index, params)
        }
        facts(status, listOf("Attention", "Device", "GNSS", "Storage", "Delivery")) { key, line ->
            when {
                key in setOf("Device", "Battery") || line.startsWith("Tracking ") || line == "Starting…" -> "Device"
                key in setOf("Field setup", "Configuration error", "Attention") -> "Attention"
                key in setOf("Persistence policy", "Boundary candidate in memory", "Storage free", "Persistence") -> "Storage"
                key == "This process" && "payload bytes" in line -> "Delivery"
                key in setOf("This Sender", "GNSS durably ACKed", "Sync retry", "History sync", "Oldest pending envelope capture",
                    "Network", "Transport", "Last ACK age", "Command", "Reporting", "Pending GNSS") ||
                    "last ACK" in line || line.startsWith("Command override") || "need attention" in line || line.startsWith("Sending paused") -> "Delivery"
                else -> "GNSS"
            }
        }
        facts(sosDetails) { _, _ -> "SOS" }
        facts(readiness) { _, _ -> "Readiness" }
        facts(batterySummary) { _, _ -> "Battery" }
        physicalButtonDetails?.let { facts(it) { _, _ -> "Physical keys" } }
        footer(routes.getValue("Advanced logs"), "Values refresh while this page is open. Text is selectable.")
        listOf(settingsFeedback, exportStatus, policyFeedback).forEach(ui::feedback)
        val originalRefresh = refreshTrust
        v46Refresh = {
            val state = savedInstallation
            val op = app.operational.value
            renderSettingsLanding()
            renderSaveBars()
            renderPolicyInEffect?.invoke()
            val enrolled = state?.controlEnrollment != null
            val accessDisabled = state?.controlDisabled == true
            val enrolling = state != null && !enrolled && !accessDisabled
            // A completed enrollment retires any earlier enrollment-attempt message.
            if (enrolled && accessWasEnrolled == false) {
                accessError.text = ""
                credentialError.text = ""
            }
            if (state != null) accessWasEnrolled = enrolled
            for (v in listOf(enrollHeader, stepsCard, secretHint, authorize)) v.visibility = if (enrolling) View.VISIBLE else View.GONE
            contactRow.visibility = if (enrolled || accessDisabled) View.VISIBLE else View.GONE
            statusAddressRow.visibility = if (enrolled) View.GONE else View.VISIBLE
            placeTrust(enrolled)
            trustHeader.visibility = if (enrolled) View.GONE else View.VISIBLE
            trustList.visibility = trustHeader.visibility
            recheckBox.visibility = if (enrolled && !accessDisabled) View.VISIBLE else View.GONE
            recheck.text = if (checking) "Checking…" else "Recheck"
            recheck.isEnabled = !checking
            identityHeader.visibility = if (enrolled) View.VISIBLE else View.GONE
            identityList.visibility = identityHeader.visibility
            (state?.endpoint?.ifBlank { "Not configured" } ?: "Unknown").let { address ->
                statusAddress.text = address
                identityAddress.text = address
            }
            disableAccess.visibility = if (enrolled && !accessDisabled) View.VISIBLE else View.GONE
            reenrollAccess.visibility = if (enrolled || accessDisabled) View.VISIBLE else View.GONE
            changeAccessHeader.visibility =
                if (disableAccess.visibility == View.VISIBLE || reenrollAccess.visibility == View.VISIBLE) View.VISIBLE else View.GONE
            changeList.visibility = changeAccessHeader.visibility
            changeFooter.visibility = changeAccessHeader.visibility
            v46PartyInterval?.isEnabled = interval.isEnabled
            recoveryFailure.text =
                op.error?.takeIf { it.startsWith("Saved delivery retry") }.orEmpty()
            recoveryFailure.visibility =
                if (recoveryFailure.text.isEmpty()) View.GONE else View.VISIBLE
            alertFailure.text = op.error?.takeIf { it.startsWith("Alert ") }.orEmpty()
            alertFailure.visibility = if (alertFailure.text.isEmpty()) View.GONE else View.VISIBLE
            renderReadiness?.invoke()
            val collection = app.observationPersistence.state
            val configured = !state?.endpoint.isNullOrBlank()
            val reachable = app.sender.commandReachable
            val unreachable = configured && reachable == false
            partyLine.updateText(if (configured && state != null) "${state.partyName} · ${state.partyId}" else "")
            partyLine.visibility = if (partyLine.text.isEmpty()) View.GONE else View.VISIBLE
            val intervalSeconds = state?.overrideSeconds ?: state?.localInterval ?: 10
            trackingCopy.updateText(
                when {
                    op.stopping -> "Stopping…"
                    op.starting -> "Starting…"
                    !op.tracking -> ""
                    collection.writeFailures > 0 ||
                        collection.overflow > 0 ||
                        (state?.knownCollectionLoss ?: 0) > 0 ->
                        "Storage needs attention"
                    unreachable -> "Saving on phone · Command unreachable"
                    !configured -> "Saving on phone · no Command address"
                    else -> "Every $intervalSeconds s"
                }
            )
            trackingCopy.visibility = if (trackingCopy.text.isEmpty()) View.GONE else View.VISIBLE
            ui.text(trackingSummary, TextRole.Hero)
            trackingSummary.background = null
            trackingSummary.setPadding(0, 0, 0, 0)
            trackingSummary.updateText(
                when {
                    op.starting -> "Starting tracking"
                    op.stopping -> "Stopping tracking"
                    op.tracking -> "Tracking"
                    else -> "Not tracking"
                }
            )
            statusDot(
                trackingSummary,
                when {
                    !op.tracking || op.starting || op.stopping -> R.color.muted
                    unreachable || !configured || collection.writeFailures > 0 -> R.color.warning
                    else -> R.color.accent
                },
            )
            // Fresh within two reporting intervals (never less than 30 s), so a healthy
            // 60 s phone is not called stale between fixes.
            val freshLimit = maxOf(30_000L, intervalSeconds * 2_000L)
            val fresh = op.tracking && op.gnss == "fix" && op.ageMillis != null && op.ageMillis in 0..freshLimit
            gnssSummary.updateText(
                when {
                    !op.tracking -> "Stopped"
                    fresh -> "Fresh"
                    op.ageMillis != null -> "Stale"
                    else -> "Unavailable"
                }
            )
            ui.text(gnssSummary, TextRole.Tile, if (!op.tracking) null else if (fresh) R.color.accent else R.color.warning)
            fixAccuracy.updateText(
                if (op.tracking)
                    op.accuracy?.let { "±%.1f m".format(java.util.Locale.ROOT, it) } ?: "—"
                else "—"
            )
            fixAge.updateText(if (op.tracking) op.ageMillis?.let { "${it/1000} s ago" } ?: "—" else "—")
            batteryValue.updateText(op.health.battery_percent?.let { "$it%" } ?: "Unavailable")
            batteryCaption.updateText(if (op.health.charging == true) "Battery · Charging" else "Battery")
            // Reachable only after a real Command response; unknown is never "offline".
            val (commandText, commandTone) =
                when {
                    !configured -> "Not set up" to StatusTone.NEUTRAL
                    reachable == true -> "Reachable" to StatusTone.POSITIVE
                    reachable == false -> "Unreachable" to StatusTone.WARNING
                    else -> "Not checked yet" to StatusTone.NEUTRAL
                }
            commandSummary.updateText(commandText)
            commandSummary.setCompoundDrawablesRelative(null, null, null, null)
            ui.statusPill(commandSummary, commandTone)
            commandSummary.contentDescription =
                "Command, $commandText" + if (unreachable) "; saved data retries automatically" else ""
            lastAckValue.updateText(
                when {
                    (currentQueueCounts?.blocked ?: 0) > 0 || state?.deliveryPaused == true ->
                        "Delivery needs attention · see Saved data"
                    unreachable && (currentQueueCounts?.gnss ?: 0) > 0 -> "Sends automatically when reachable"
                    state?.lastAck != null -> "Last ACK ${shortUtcTime(state.lastAck)}"
                    else -> "No ACK yet"
                }
            )
            renderSosCard()
            val setup = preflight.snapshot()
            val sosBlocked = sosCard.visibility == View.VISIBLE &&
                latestSos.maxByOrNull { it.capturedMillis }?.let { it.deliveredAt == null && (it.quarantined || state?.deliveryPaused == true) } == true
            val attention =
                when {
                    sosBlocked -> Triple("SOS not delivered", "Delivery needs attention. Open Saved data & sync.", "Saved data & sync")
                    !configured -> Triple("Add a Command address", "Required to start tracking", "Party & Command")
                    !setup.precise -> Triple("Precise location required", "Allow precise location so fixes are accurate.", "Field readiness")
                    setup.gps == false -> Triple("Location (GPS) is off", "Turn on location to collect GNSS fixes.", "Field readiness")
                    setup.notifications != true -> Triple("Notifications blocked", "Tracking and phone alerts need notifications.", "Field readiness")
                    setup.powerSave == true -> Triple("Battery Saver is on", "Turn it off for field tracking.", "Field readiness")
                    setup.optimizationExemption != true -> Triple("Background activity may be limited", "Android may pause tracking with the screen off.", "Field readiness")
                    else -> null
                }
            // During SOS only actions that unblock its delivery stay visible.
            val showAttention = attention != null && (sosCard.visibility != View.VISIBLE || sosBlocked || !configured)
            if (attention != attentionShown) {
                attentionShown = attention
                attentionList.removeAllViews()
                attention?.let { (title, detail, route) ->
                    ui.menu(attentionList, title, detail, "Fix" to StatusTone.WARNING) { navigate(route) }
                }
            }
            attentionList.visibility = if (showAttention) View.VISIBLE else View.GONE
            val label =
                commandContactLabel(state, app.commandControl.contact, SystemClock.elapsedMillis())
            contact.text = label
            ui.statusPill(contact, when (label) {
                "Contact verified" -> StatusTone.POSITIVE
                "Contact unavailable", "Authentication failed" -> StatusTone.WARNING
                else -> StatusTone.NEUTRAL
            })
            phone.text = state?.deviceId ?: "Reading identity…"
            stepPhone.text = phone.text
            authority.text = state?.controlAuthority ?: "Not enrolled"
            // Monospace is for identifiers only; a "Not enrolled" placeholder stays sans.
            enrollmentState.text =
                when {
                    state == null -> "Loading"
                    state.controlDisabled -> "Disabled"
                    state.controlEnrollment != null -> "Enrolled"
                    else -> "Not enrolled"
                }
            ui.statusPill(enrollmentState, when {
                state?.controlEnrollment != null && !state.controlDisabled -> StatusTone.POSITIVE
                state?.controlDisabled == true -> StatusTone.WARNING
                else -> StatusTone.NEUTRAL
            })
            authorize.text =
                when {
                    checking -> "Checking…"
                    state?.controlDisabled == true -> "Disabled"
                    state?.controlEnrollment != null -> "Recheck"
                    else -> "Review & authorize"
                }
            authorize.isEnabled = state != null && !state.controlDisabled && !checking
            syncNowButton.isEnabled =
                initialized && (currentQueueCounts?.gnss ?: 0) > 0 && !op.drainStarting
            syncRow.visibility = if ((currentQueueCounts?.gnss ?: 0) > 0) View.VISIBLE else View.GONE
            savedSync.isEnabled = syncNowButton.isEnabled
        }
        refreshTrust = {
            originalRefresh?.invoke()
            v46Refresh?.invoke()
        }
        // Same dock and gesture, globally available; no second emergency engine.
        val dockViews = nativeViewsForV46(emergencyDock)
        val sosButton = dockViews.filterIsInstance<Button>().firstOrNull()
        if (sosButton != null) {
            val progress = dockViews.filterIsInstance<ProgressBar>().firstOrNull()
            val previousDockParent = emergencyDock.parent as ViewGroup
            detach(emergencyDock)
            if (previousDockParent !== root) root.removeView(previousDockParent)
            root.addView(
                emergencyDock,
                root.indexOfChild(navigation),
                LinearLayout.LayoutParams(-1, -2),
            )
            detach(trackingActions)
            emergencyDock.removeAllViews()
            emergencyDock.setPadding(dp(12), dp(8), dp(12), dp(4))
            val dock = ui.card(emergencyDock, 0, R.color.emergency_surface)
            // V4.6 `.sosbox`: borderless burgundy wash, 12dp radius, compact caption row.
            dock.background = ui.shape(R.color.emergency_surface, R.dimen.radius_dock, null)
            dock.setPadding(dp(9), dp(7), dp(9), dp(7))
            sosStatus.minHeight = 0
            sosStatus.minLines = 1
            // Safety caption wraps at large text instead of truncating ("Release to can…").
            sosStatus.maxLines = 2
            ui.text(sosStatus, TextRole.Micro, R.color.danger)
            sosStatus.setPadding(0, 0, 0, 0)
            sosStatus.ellipsize = null
            peerRow(dock, "Emergency SOS", sosStatus)
            (dock.getChildAt(0).layoutParams as LinearLayout.LayoutParams).topMargin = 0
            ((dock.getChildAt(0) as LinearLayout).getChildAt(0) as TextView).let {
                ui.text(it, TextRole.Micro, R.color.danger)
                it.typeface = android.graphics.Typeface.DEFAULT_BOLD
            }
            ui.style(sosButton)
            ui.text(sosButton, TextRole.Button, android.R.color.white)
            sosButton.typeface = android.graphics.Typeface.DEFAULT_BOLD
            // V4.6 `.sos-progress`: hold progress fills the button from the start edge; the
            // separate 3dp track under the button is removed (operator correction).
            val holdFill = android.graphics.drawable.ClipDrawable(
                ui.shape(R.color.sos_progress, R.dimen.radius_sos, null),
                android.view.Gravity.START, android.graphics.drawable.ClipDrawable.HORIZONTAL,
            )
            sosButton.background = android.graphics.drawable.LayerDrawable(
                arrayOf(ui.shape(R.color.emergency_action, R.dimen.radius_sos, null), holdFill)
            )
            (progress as? HoldProgressBar)?.onProgress = { value ->
                // Resolve the layer from the current background (state refreshes may rebuild it).
                ((sosButton.background as? android.graphics.drawable.LayerDrawable)
                    ?.takeIf { it.numberOfLayers > 1 }?.getDrawable(1) ?: holdFill)
                    .level = value.coerceIn(0, 100) * 100
                sosButton.invalidate()
            }
            add(dock, sosButton, 6)
            progress?.let {
                add(dock, it)
                // Progress owner stays in the hierarchy for SosHoldGesture; it is not drawn.
                it.visibility = View.GONE
            }
            if (resources.configuration.orientation == android.content.res.Configuration.ORIENTATION_LANDSCAPE) {
                navigation.setPadding(dp(12), dp(2), dp(12), dp(2))
                emergencyDock.setPadding(dp(12), dp(4), dp(12), dp(2))
                // Documented compact landscape footer: caption beside the same protected
                // button, so the short viewport keeps room for content. Same views/gesture.
                val caption = dock.getChildAt(0) as LinearLayout
                listOfNotNull(caption, sosButton, progress).forEach(::detach)
                caption.orientation = LinearLayout.VERTICAL
                caption.gravity = android.view.Gravity.CENTER_VERTICAL
                (0 until caption.childCount).map { caption.getChildAt(it) }.forEach {
                    it.layoutParams = LinearLayout.LayoutParams(-1, -2)
                    (it as? TextView)?.gravity = android.view.Gravity.START
                }
                dock.orientation = LinearLayout.HORIZONTAL
                dock.gravity = android.view.Gravity.CENTER_VERTICAL
                dock.addView(caption, LinearLayout.LayoutParams(0, -2, 1f).apply { rightMargin = dp(10) })
                dock.addView(
                    ui.column().apply {
                        ui.add(this, sosButton)
                        progress?.let { ui.add(this, it); it.visibility = View.GONE }
                    },
                    LinearLayout.LayoutParams(0, -2, 1.4f),
                )
            }
        }
        tabs.forEach { (name, tab) ->
            tab.text = name
            tab.setTextSize(android.util.TypedValue.COMPLEX_UNIT_PX, resources.getDimension(R.dimen.text_micro))
            tab.minHeight = ui.px(R.dimen.nav_height)
            tab.setPadding(dp(4), dp(5), dp(4), dp(5))
            tab.stateListAnimator = null
            // V4.6 `.navbutton.current`: borderless teal wash; unselected tabs are transparent.
            tab.background =
                android.graphics.drawable.StateListDrawable().apply {
                    addState(
                        intArrayOf(android.R.attr.state_selected),
                        android.graphics.drawable.RippleDrawable(
                            android.content.res.ColorStateList.valueOf(getColor(R.color.ripple)),
                            ui.shape(R.color.positive_surface, R.dimen.radius_nav, null),
                            null,
                        ),
                    )
                    addState(
                        intArrayOf(),
                        android.graphics.drawable.RippleDrawable(
                            android.content.res.ColorStateList.valueOf(getColor(R.color.ripple)),
                            null,
                            ui.shape(R.color.surface, R.dimen.radius_nav, null),
                        ),
                    )
                }
            tab.setCompoundDrawablesWithIntrinsicBounds(
                0,
                when (name) {
                    "Tracking" -> R.drawable.ic_tracking
                    "Settings" -> R.drawable.ic_settings
                    else -> R.drawable.ic_diagnostics
                },
                0,
                0,
            )
            tab.compoundDrawablePadding = dp(2)
            tab.compoundDrawableTintList =
                android.content.res.ColorStateList(
                    arrayOf(intArrayOf(android.R.attr.state_selected), intArrayOf()),
                    intArrayOf(getColor(R.color.accent), getColor(R.color.muted)),
                )
        }
        // Superseded hosts are removed after their controls have moved. No duplicate UI
        // or legacy enrollment workflow remains reachable through restored navigation.
        for (obsolete in
            listOf(
                "Edit connection",
                "Tracking & GNSS",
                "Reporting interval",
                "Appearance & SOS",
                "Advanced settings",
                "Compare this phone",
                "Enter credential",
                "Review authorization",
                "Change trusted Command",
                "Command trust",
                "Physical Button Test",
                // Retired by the 20 Nov 2026 consolidation; content moved or intentionally dropped.
                "Identity & verification details",
                "Transfer recovery",
                "Storage health",
                "GNSS details",
                "Command contact",
            )) {
            routes.remove(obsolete)?.let { container.removeView(it) }
            routeParents.remove(obsolete)
        }
        v46Refresh?.invoke()
    }

    private fun nativeViewsForV46(v: View): List<View> =
        listOf(v) +
            (if (v is ViewGroup)
                (0 until v.childCount).flatMap { nativeViewsForV46(v.getChildAt(it)) }
            else emptyList())

    private fun refreshTrackingBanners() {
        if (!::trackingContext.isInitialized || !::trackingAlerts.isInitialized) return
        val showAlert = destination == "Tracking" && activePhoneAlerts
        trackingAlerts.visibility = if (showAlert) View.VISIBLE else View.GONE
        // One contextual priority; all retained details remain available in Diagnostics.
        trackingError.visibility =
            if (!showAlert && trackingError.text.isNotEmpty()) View.VISIBLE else View.GONE
        trackingContext.visibility =
            if (!showAlert && trackingError.text.isEmpty() && trackingContext.text.isNotEmpty())
                View.VISIBLE
            else View.GONE
    }

    @Suppress("DEPRECATION")
    override fun onBackPressed() {
        routeParents[route]?.let { parent ->
            navigateTo?.invoke(parent)
            return
        }
        if (destination != "Tracking") {
            navigateTo?.invoke("Tracking")
            return
        }
        val saved = savedInstallation
        val dirty =
            settingsDraftLoaded &&
                (saved == null ||
                    partyId.text.toString() != saved.partyId ||
                    partyName.text.toString() != saved.partyName ||
                    endpoint.text.toString() != saved.endpoint ||
                    interval.text.toString() != saved.localInterval.toString())
        if (dirty) {
            AlertDialog.Builder(this)
                .setTitle("Unsaved settings")
                .setMessage(
                    "Keep editing to Save settings, or discard these local form edits and close. Applied policy and saved observations are retained."
                )
                .setNegativeButton("Keep editing", null)
                .setPositiveButton("Discard edits") { _, _ -> super.onBackPressed() }
                .showRefined()
        } else super.onBackPressed()
    }

    private fun restoreSettings(state: Installation?, draft: Bundle? = null) {
        partyId.setText(draft?.getString("partyId") ?: state?.partyId.orEmpty())
        partyName.setText(draft?.getString("partyName") ?: state?.partyName.orEmpty())
        endpoint.setText(draft?.getString("endpoint") ?: state?.endpoint.orEmpty())
        interval.setText(draft?.getString("interval") ?: state?.localInterval?.toString().orEmpty())
        listOf(partyId, partyName, endpoint, interval).forEach { it.isEnabled = true }
        if (draft != null) {
            for ((name, field) in
                listOf(
                    "partyId" to partyId,
                    "partyName" to partyName,
                    "endpoint" to endpoint,
                    "interval" to interval,
                )) {
                field.setSelection(
                    draft.getInt("${name}Selection", field.length()).coerceIn(0, field.length())
                )
                if (draft.getString("focus") == name) field.requestFocus()
            }
        }
    }

    private fun stopTracking() {
        AlertDialog.Builder(this)
            .setTitle("Stop tracking on this phone?")
            .setMessage(
                "Location collection will stop. Saved pending messages remain on this phone and can synchronize while the app is open, without restarting GNSS."
            )
            .setNegativeButton("Keep tracking", null)
            .setPositiveButton("Stop Tracking") { _, _ ->
                startSave?.cancel()
                pendingStart = false
                savingStart = false
                app.operational.update {
                    it.copy(
                        starting = false,
                        stopping = true,
                        error = if (it.starting) null else it.error,
                    )
                }
                // Stop acquisition immediately; finish accepted session metadata
                // before ending it. A later Start cannot race this explicit Stop.
                stopService(trackingIntent)
                app.finishTracking()
            }
            .showRefined()
    }

    private fun save(
        start: Boolean = false,
        reenroll: Boolean = false,
        policyOnly: Boolean = false,
        partyOnly: Boolean = false,
    ) {
        if (!initialized && !start) {
            settingsFeedback.text = "Settings not saved · storage unavailable"
            return
        }
        if (!initialized) {
            app.operational.update {
                it.copy(error = "Settings are still loading. Start becomes available when ready.")
            }
            return
        }
        if (start) {
            if (pendingStart || app.operational.value.starting || app.operational.value.tracking)
                return
            pendingStart = true
            savingStart = true
            app.operational.update { it.copy(starting = true, error = null) }
            updateStartControls()
        }
        val id = partyId.text.toString().trim()
        val name = partyName.text.toString().trim()
        val url = endpoint.text.toString().trim()
        val seconds =
            if (partyOnly) savedInstallation?.localInterval else interval.text.toString().toIntOrNull()
        val saveJob =
            scope.launch {
                try {
                    require(seconds != null) { "Enter a whole number of seconds" }
                    if (start)
                        require(url.isNotEmpty()) { "Configure a Command URL before tracking" }
                    if (!start) settingsFeedback.text = "Saving locally…"
                    withContext(Dispatchers.IO) {
                        app.commandControl.changeSettings {
                            val current = if (policyOnly) app.repository.state() else null
                            app.repository.settings(
                                current?.partyId ?: id,
                                current?.partyName ?: name,
                                current?.endpoint ?: url,
                                seconds,
                                reenroll,
                            )
                        }
                    }
                    if (start) {
                        savingStart = false
                        attemptStart()
                    } else {
                        settingsFeedback.text = "Settings saved · local only"
                        Toast.makeText(this@MainActivity, "Settings saved", Toast.LENGTH_SHORT)
                            .show()
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    if (start) {
                        pendingStart = false
                        savingStart = false
                        app.operational.update { it.copy(starting = false, error = e.message) }
                        updateStartControls()
                    }
                    settingsFeedback.text =
                        "Settings not saved · ${e.message ?: "Check the entered values"}"
                    if (!resumed) return@launch
                    AlertDialog.Builder(this@MainActivity)
                        .setTitle("Check settings")
                        .setMessage(e.message)
                        .setPositiveButton("OK", null)
                        .showRefined()
                }
            }
        if (start) startSave = saveJob
    }

    private fun updateStartControls(op: Operational = app.operational.value) {
        if (!::startButton.isInitialized) return
        startButton.isEnabled = initialized && !pendingStart && !op.starting && !op.stopping
        cancelStartButton.visibility = if (pendingStart || op.starting) View.VISIBLE else View.GONE
        startButton.setCompoundDrawablesWithIntrinsicBounds(0, 0, 0, 0)
        if (v46Layout && op.tracking) NativeUi(this).stopStyle(startButton)
        else NativeUi(this).style(startButton, primary = !op.tracking, danger = op.tracking)
        startButton.minHeight = dp(48)
        startButton.updateText(
            when {
                !initialized -> "Loading settings…"
                op.stopping -> "Stopping…"
                op.tracking -> "Stop Tracking"
                pendingStart || op.starting -> "Starting…"
                else -> "Start Tracking"
            }
        )
        if (v46Layout && op.tracking && !op.stopping) NativeUi(this).centeredActionIcon(startButton, R.drawable.ic_stop)
    }

    private fun refreshPreflight(): FieldReadiness {
        val state = preflight.snapshot()
        // A later revocation must be requestable again. A denial remains explained
        // without repeatedly reopening the same permission dialog on each resume.
        if (state.precise) askedLocation = false
        if (state.notificationPermission) askedNotifications = false
        readiness.text =
            "Location · ${if (state.precise) "Precise" else "Permission needed"}\n" +
                "GPS · ${if (state.gps == true) "On" else "Off / unknown"}\n" +
                "Notifications · ${if (state.notifications == true) "Allowed" else "Blocked / unknown"}\n" +
                "Battery saver · ${if (state.powerSave == false) "Off" else "On / unknown"}\n" +
                "Background · ${if (state.optimizationExemption == true) "Exempt; OEM limits may apply" else "Battery limits may apply"}"
        if (::locationReadiness.isInitialized) {
            locationReadiness.text =
                "${if (state.precise) "Precise permission" else "Permission needed"} · ${if (state.gps == true) "Location on" else "Location off / unknown"}"
            notificationReadiness.text =
                if (state.notifications == true) "Allowed" else "Blocked / unknown"
            batteryReadiness.text =
                "${if (state.powerSave == false) "Battery saver off" else "Battery saver on / unknown"} · ${if (state.optimizationExemption == true) "Exempt; OEM limits may apply" else "Background limits may apply"}"
        }
        renderReadiness?.invoke()
        locationAction.visibility = if (state.precise) View.GONE else View.VISIBLE
        gpsAction.visibility = View.VISIBLE
        notificationAction.visibility = View.VISIBLE
        notificationAction.text =
            if (state.notifications == true) "Notification settings" else "Allow notifications"
        saverAction.visibility = if (state.powerSave == false) View.GONE else View.VISIBLE
        // Keep app settings available even when Android's allowlist is present:
        // OEM background/autostart controls still need human verification.
        return state
    }

    private fun askPermission(code: Int) {
        if (!visible || !resumed || permissionInFlight != null) return
        permissionInFlight = code
        if (code == 1) {
            askedLocation = true
            requestPermissions(
                arrayOf(
                    Manifest.permission.ACCESS_FINE_LOCATION,
                    Manifest.permission.ACCESS_COARSE_LOCATION,
                ),
                code,
            )
        } else if (Build.VERSION.SDK_INT >= 33) {
            askedNotifications = true
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), code)
        } else permissionInFlight = null
    }

    private fun promptMissingPermissions() {
        if (!resumed || !visible || permissionInFlight != null) return
        val state = refreshPreflight()
        if (!state.precise && !askedLocation) askPermission(1)
        else if (
            Build.VERSION.SDK_INT >= 33 && !state.notificationPermission && !askedNotifications
        )
            askPermission(2)
    }

    private fun attemptStart() {
        if (!pendingStart || savingStart || !initialized) return
        if (!visible || !resumed || permissionInFlight != null) {
            app.operational.update {
                it.copy(error = "Starting is waiting for the visible app and permission result.")
            }
            return
        }
        val state = refreshPreflight()
        val missing =
            when {
                !state.precise -> "Allow precise location to continue starting."
                state.gps != true -> "Enable System Location/GPS in Settings to continue starting."
                state.notifications != true -> "Allow tracking notifications to continue starting."
                state.powerSave == true ->
                    "Battery Saver is ON — turn it OFF for field tracking, then return to continue starting."
                else -> null
            }
        if (missing != null) {
            app.operational.update { it.copy(error = missing) }
            promptMissingPermissions()
            return
        }
        requestStart()
    }

    private fun openSettings(intent: Intent) {
        try {
            startActivity(intent)
        } catch (e: android.content.ActivityNotFoundException) {
            try {
                startActivity(Intent(Settings.ACTION_SETTINGS))
            } catch (e: android.content.ActivityNotFoundException) {
                app.operational.update {
                    it.copy(error = "Open Android Settings manually to resolve field setup.")
                }
            }
        }
    }

    private fun requestStart() {
        // Settings/permission work can finish after Home/lock hides this Activity.
        // Only a preserved explicit Start may continue on resume. Never create a
        // background location FGS or start tracking just because the app opens.
        if (!visible || isFinishing || isDestroyed) {
            app.operational.update {
                it.copy(error = "Settings saved. Tap Start Tracking while the app is visible.")
            }
            return
        }
        if (!resumed || permissionInFlight != null || app.operational.value.stopping) return
        if (app.operational.value.tracking || (app.operational.value.starting && !pendingStart))
            return
        pendingStart = false // Hand off once; service owns all subsequent startup state.
        app.operational.update { it.copy(starting = true, error = null) }
        updateStartControls()
        try {
            startForegroundService(trackingIntent)
        } catch (e: Exception) {
            app.operational.update {
                it.copy(starting = false, error = "Cannot start tracking: ${e.message}")
            }
            updateStartControls()
        }
    }

    override fun onRequestPermissionsResult(
        requestCode: Int,
        permissions: Array<out String>,
        grantResults: IntArray,
    ) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (requestCode == 1 || requestCode == 2) {
            permissionInFlight = null
            refreshPreflight()
            // The result can precede onResume. Preserve the explicit Start; dispatch
            // only after the Activity is resumed, never while permission UI hides it.
            scope.launch {
                yield()
                promptMissingPermissions()
                attemptStart()
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        consumedNotificationAction = false
        setIntent(intent)
        dispatchNotificationAction()
    }

    private fun dispatchNotificationAction() {
        if (!resumed || !initialized) return
        val action = intent.action
        if (
            action !in
                listOf(
                    TrackingNotification.SYNC,
                    TrackingNotification.STOP,
                    "org.gnss.tracking.OPEN_PHONE_ALERTS",
                )
        )
            return
        // Consume before dispatch so rotation/resume never repeats the action.
        setIntent(Intent(intent).setAction(null))
        consumedNotificationAction = true
        if (action == "org.gnss.tracking.OPEN_PHONE_ALERTS") {
            navigateTo?.invoke("Phone Alerts")
            return
        }
        showTracking?.invoke()
        if (action == TrackingNotification.SYNC) syncNowButton.performClick()
        else if (app.operational.value.tracking || app.operational.value.starting) stopTracking()
        else Toast.makeText(this, "Tracking is already stopped", Toast.LENGTH_SHORT).show()
    }

    override fun onResume() {
        super.onResume()
        resumed = true
        // #91: a success saved while this screen was being recreated is delivered here, once.
        app.sosSuccessListener = sosSuccessListener
        deliverSosSuccess()
        v46Refresh?.invoke()
        app.physicalButtonTest.activityResumed()
        if (::physicalButtonPanel.isInitialized && physicalButtonPanel.visibility == View.VISIBLE)
            refreshPhysicalButtonHistory()
        app.recorder.event(
            DiagnosticEvent.ACTIVITY_RESUMED,
            app.diagnostics.value?.serviceGeneration,
        )
        // Re-evaluate elapsed time after sleep even if the UI deadline could not run.
        refreshTrust?.invoke()
        refreshPreflight()
        promptMissingPermissions()
        dispatchNotificationAction()
        attemptStart()
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!hasFocus && ::sosHold.isInitialized) sosHold.cancel()
    }

    override fun onPause() {
        sosHold.cancel()
        enrollmentSecret = null
        enrollmentInput?.text?.clear()
        app.physicalButtonTest.activityPaused()
        resumed = false
        if (app.sosSuccessListener === sosSuccessListener) app.sosSuccessListener = null
        volumePattern.reset()
        renderPhysicalButtonStatus()
        super.onPause()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        outState.putBoolean("consumedNotificationAction", consumedNotificationAction)
        outState.putBoolean("customIntervalChoice", v46IntervalPicker?.selectedItemPosition == 4)
        outState.putBoolean("partyCustomIntervalChoice", v46PartyIntervalPicker?.let { it.indexOfChild(it.findViewById<View>(it.checkedRadioButtonId)) == 4 } == true)
        outState.putStringArrayList("v46Outcomes", ArrayList(v46Outcomes))
        outState.putStringArrayList("activityOutcomes", ArrayList(activityOutcomes))
        outState.putString("activityQuery", activityQuery)
        outState.putString("diagnosticsSegment", diagnosticsSegment)
        outState.putString("diagnosticsActivity", diagnosticsActivity)
        mainScroll?.let { routeScrolls[route] = it.scrollY }
        outState.putBundle(
            "routeScrolls",
            Bundle().apply { routeScrolls.forEach { (key, value) -> putInt(key, value) } },
        )
        outState.putString("destination", destination)
        outState.putString("route", route)
        outState.putString("selectedSos", selectedSos)
        outState.putInt("sosPage", sosPage)
        outState.putString("selectedInstruction", selectedInstruction)
        outState.putBoolean("instructionFullExpanded", instructionFullExpanded)
        outState.putBundle(
            "settingsDraft",
            Bundle().apply {
                for ((name, field) in
                    listOf(
                        "partyId" to partyId,
                        "partyName" to partyName,
                        "endpoint" to endpoint,
                        "interval" to interval,
                    )) {
                    putInt(
                        "${name}Selection",
                        if (name == "interval" && v46PartyInterval?.hasFocus() == true)
                            v46PartyInterval!!.selectionStart
                        else field.selectionStart,
                    )
                    if (
                        field.hasFocus() ||
                            (name == "interval" && v46PartyInterval?.hasFocus() == true)
                    )
                        putString("focus", name)
                }
                putString("partyId", partyId.text.toString())
                putString("partyName", partyName.text.toString())
                putString("endpoint", endpoint.text.toString())
                putString("interval", interval.text.toString())
            },
        )
        consoleFilters.forEach { (label, choice) ->
            outState.putInt(label, choice.selectedItemPosition)
        }
        outState.putString("instructionFilter", instructionFilter.text.toString())
        outState.putInt("instructionPage", instructionPage)
        outState.putBoolean("pendingStart", pendingStart && !savingStart)
        outState.putBoolean("canceledSave", pendingStart && savingStart)
        outState.putBoolean("askedLocation", askedLocation)
        outState.putBoolean("askedNotifications", askedNotifications)
        outState.putInt("permissionInFlight", permissionInFlight ?: 0)
        historyProgressStartDelivered?.let { outState.putLong("historyProgressStartDelivered", it) }
        if (!settingsDraftLoaded) outState.putBundle("settingsDraft", draftState)
        super.onSaveInstanceState(outState)
    }

    override fun onStart() {
        super.onStart()
        visible = true
        app.activityVisible = true
        app.recorder.event(
            DiagnosticEvent.ACTIVITY_VISIBLE,
            app.diagnostics.value?.serviceGeneration,
        )
    }

    override fun onStop() {
        visible = false
        app.activityVisible = false
        app.recorder.event(
            DiagnosticEvent.ACTIVITY_BACKGROUND,
            app.diagnostics.value?.serviceGeneration,
        )
        super.onStop()
    }

    @Deprecated("Platform document result")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != EXPORT_DIAGNOSTICS || app.operational.value.diagnosticExporting) return
        val uri = data?.data
        if (resultCode != RESULT_OK || uri == null) {
            app.operational.update {
                it.copy(
                    diagnosticExportSelecting = false,
                    diagnosticExportStatus = "Export cancelled before writing",
                )
            }
            return
        }
        app.exportDiagnostics(uri)
    }

    companion object {
        internal const val EXPORT_DIAGNOSTICS = 40
        /** Test-only fixed free space so visual baselines do not follow the host disk. */
        internal var freeSpaceForTests: Long? = null
    }

    /**
     * Shared success path for the on-screen hold and the volume-up shortcut (#91). Runs once,
     * after the SOS engine durably created a new local SOS; not for coalesced repeats, failed
     * saves or Command receipt. Returns to this app's Tracking home with the SOS status visible.
     */
    private val sosSuccessListener: () -> Unit = { deliverSosSuccess() }

    private fun deliverSosSuccess() {
        if (resumed && !isFinishing && !isDestroyed && app.takeSosSuccess()) sosSavedLocally()
    }

    private fun sosSavedLocally() {
        if (isFinishing || isDestroyed) return
        SosSuccessFeedback.perform(window.decorView)
        shownDialogs.forEach { dialog -> runCatching { if (dialog.isShowing) dialog.dismiss() } }
        shownDialogs.clear()
        currentFocus?.let { focused ->
            getSystemService(android.view.inputmethod.InputMethodManager::class.java)
                .hideSoftInputFromWindow(focused.windowToken, 0)
        }
        // Same as the Tracking tab: unsaved Settings fields stay in their views.
        if (route != "Tracking") showTracking?.invoke()
    }

    override fun dispatchTouchEvent(event: android.view.MotionEvent): Boolean {
        if (::sosHold.isInitialized) sosHold.onWindowTouch(event)
        return super.dispatchTouchEvent(event)
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (
            ::sosHold.isInitialized &&
                event.action == KeyEvent.ACTION_DOWN &&
                event.keyCode in
                    listOf(
                        KeyEvent.KEYCODE_TAB,
                        KeyEvent.KEYCODE_DPAD_UP,
                        KeyEvent.KEYCODE_DPAD_DOWN,
                        KeyEvent.KEYCODE_DPAD_LEFT,
                        KeyEvent.KEYCODE_DPAD_RIGHT,
                        KeyEvent.KEYCODE_BACK,
                        KeyEvent.KEYCODE_ESCAPE,
                    )
        )
            sosHold.cancel()
        if (resumed && app.physicalButtonTest.listening) {
            val interactive =
                runCatching { getSystemService(android.os.PowerManager::class.java).isInteractive }
                    .getOrNull()
            val locked =
                runCatching {
                        getSystemService(android.app.KeyguardManager::class.java).isKeyguardLocked
                    }
                    .getOrNull()
            app.physicalButtonTest.observeActivityKey(
                event.keyCode,
                event.action,
                event.repeatCount,
                appForeground = resumed,
                screenInteractive = interactive,
                keyguardLocked = locked,
            )
            schedulePhysicalButtonRefresh()
            // The experiment only observes; Android still receives normal key handling.
        } else if (
            resumed &&
                ::keyOption.isInitialized &&
                keyOption.isChecked &&
                event.action in listOf(KeyEvent.ACTION_DOWN, KeyEvent.ACTION_UP)
        ) {
            if (
                volumePattern.key(
                    event.keyCode == KeyEvent.KEYCODE_VOLUME_UP,
                    event.action == KeyEvent.ACTION_DOWN,
                    event.repeatCount,
                    event.eventTime,
                    event.isCanceled,
                )
            )
                app.activateSos(SosTrigger.VOLUME_UP)
        }
        return super.dispatchKeyEvent(event)
    }

    private fun renderPhysicalButtonStatus(history: PhysicalButtonHistory? = null) {
        if (!::physicalButtonStatus.isInitialized) return
        val active = app.physicalButtonTest.listening && resumed
        physicalButtonStatus.text =
            when {
                active -> "Listening"
                history?.activityWasInterrupted == true -> "Interrupted · SOS shortcut restored"
                else -> "Test inactive"
            }
        if (v46Layout) NativeUi(this).statusPill(
            physicalButtonStatus,
            when {
                active -> StatusTone.POSITIVE
                history?.activityWasInterrupted == true -> StatusTone.WARNING
                else -> StatusTone.NEUTRAL
            },
        )
        physicalButtonStart.visibility = View.VISIBLE
        physicalButtonStop.visibility = View.VISIBLE
        physicalButtonStart.isEnabled = !app.physicalButtonTest.listening
        physicalButtonStop.isEnabled = app.physicalButtonTest.listening
        if (history == null) return
        if (::physicalButtonClear.isInitialized)
            physicalButtonClear.isEnabled = history.retainedEvents.isNotEmpty()
        physicalButtonDetails?.text =
            "Device: ${history.manufacturer?:"Unknown manufacturer"} ${history.model?:"Unknown model"}\nAndroid: ${history.androidVersion?:"Unknown"} / API ${history.androidApi?:"Unknown"}\nKey events: ${history.activityResult} · ${history.activityReason}\nInterrupted: ${history.activityWasInterrupted} · writer failures ${history.writerIoFailures} · queue dropped ${history.diagnosticQueueDroppedTotal}\nBackground listener: ${PhysicalButtonTestController.BACKGROUND_STATUS}\nLocked or screen-off: ${PhysicalButtonTestController.LOCKED_SCREEN_STATUS}\nMedia buttons: ${PhysicalButtonTestController.MEDIA_SESSION_STATUS}"
        val last = history.retainedEvents.lastOrNull()
        val localTime = { value: String? ->
            value?.let {
                runCatching {
                        java.time.Instant.parse(it)
                            .atZone(java.time.ZoneId.systemDefault())
                            .format(java.time.format.DateTimeFormatter.ofPattern("HH:mm:ss"))
                    }
                    .getOrDefault("unavailable")
            } ?: "None"
        }
        physicalButtonSummary.text =
            "${history.totalPresses} key presses · Last ${last?.evidence?.keyName ?: "None"}\n${localTime(last?.at)} · ${history.activityResult}"
        physicalResults?.visibility = if (history.retainedEvents.isEmpty()) View.GONE else View.VISIBLE
        (physicalButtonEvents.parent as? ScrollView)?.let { viewport ->
            viewport.layoutParams = viewport.layoutParams.apply {
                // V4.6 lists a few events at natural height; longer journals stay bounded.
                height =
                    if (v46Layout && history.retainedEvents.size <= 6) ViewGroup.LayoutParams.WRAP_CONTENT
                    else dp(if (history.retainedEvents.isEmpty()) 64 else 176)
            }
        }
        physicalButtonEvents.text = buildString {
            for (event in history.retainedEvents) {
                append(localTime(event.at))
                append("  ${event.evidence.keyName} ${event.evidence.action}  Activity")
                if (event.evidence.repeatCount > 0) append(" repeat=${event.evidence.repeatCount}")
                append("  screen=")
                append(
                    when {
                        event.evidence.screenInteractive == false -> "off"
                        event.evidence.screenInteractive == true -> "on"
                        else -> "unknown"
                    }
                )
                append(" locked=${event.evidence.keyguardLocked ?: "unknown"}")
                appendLine()
            }
            if (history.olderEventsOmitted)
                appendLine(
                    "Showing the latest ${PhysicalButtonTestController.MAX_DISPLAY_EVENTS} events."
                )
            if (isEmpty()) append("No key events recorded yet.")
        }
    }

    private fun refreshPhysicalButtonHistory() {
        if (!::physicalButtonPanel.isInitialized || physicalButtonPanel.visibility != View.VISIBLE)
            return
        renderPhysicalButtonStatus()
        schedulePhysicalButtonRefresh()
    }

    private fun schedulePhysicalButtonRefresh() {
        if (!::physicalButtonPanel.isInitialized || physicalButtonPanel.visibility != View.VISIBLE)
            return
        physicalButtonRefresh?.cancel()
        physicalButtonRefresh =
            scope.launch {
                delay(125)
                try {
                    val history =
                        withContext(Dispatchers.IO) { app.recorder.physicalButtonHistory() }
                    renderPhysicalButtonStatus(history)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    physicalButtonSummary.text = getString(R.string.physical_button_read_failed)
                    physicalButtonEvents.text = "No additional result can be verified."
                }
            }
    }

    override fun onDestroy() {
        resumed = false
        if (::sosHold.isInitialized) sosHold.dispose()
        sosCardTimer.removeCallbacksAndMessages(null)
        recordSheet?.dismiss()
        if (pendingStart && (!isChangingConfigurations || savingStart))
            app.operational.update { it.copy(starting = false) }
        physicalButtonRefresh?.cancel()
        scope.cancel()
        super.onDestroy()
    }
}
