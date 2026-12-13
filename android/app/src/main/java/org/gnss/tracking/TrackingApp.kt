package org.gnss.tracking

import kotlinx.coroutines.sync.withLock

import android.app.Application
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

data class Operational(
    val tracking: Boolean = false,
    val gnss: String = "unknown",
    // UI metadata from the last real observation, even after it becomes stale.
    val accuracy: Double? = null,
    val ageMillis: Long? = null,
    val health: Health = Health(),
    val link: String = "Awaiting Command",
    val error: String? = null,
    val warning: String? = null,
    val starting: Boolean = false,
    val stopping: Boolean = false,
    val historyPaused: Boolean = false,
    val transferActive: Boolean = false,
    val drainStarting: Boolean = false,
    val diagnosticExportSelecting: Boolean = false,
    val diagnosticExporting: Boolean = false,
    val diagnosticExportStatus: String? = null,
)

class TrackingApp : Application() {
    internal var drainWork: Job? = null
        private set
    private val drainGeneration = java.util.concurrent.atomic.AtomicLong()
    private val durableWork =
        kotlinx.coroutines.CoroutineScope(
            kotlinx.coroutines.SupervisorJob() + kotlinx.coroutines.Dispatchers.IO
        )

    private var stopWork: kotlinx.coroutines.Job? = null

    private val collectionLoss = mutableMapOf<kotlinx.coroutines.Deferred<TrackingSession>, Long>()
    private var lossWork: kotlinx.coroutines.Job? = null

    // Aggregate loss metadata, not observations. A service Stop cannot cancel its
    // persistence and disk failure cannot create an unbounded job per callback.
    @Synchronized
    fun recordCollectionLoss(session: kotlinx.coroutines.Deferred<TrackingSession>) {
        collectionLoss[session] = (collectionLoss[session] ?: 0) + 1
        if (lossWork?.isActive == true) return
        lossWork =
            durableWork.launch {
                while (kotlinx.coroutines.currentCoroutineContext().isActive) {
                    val entry =
                        synchronized(this@TrackingApp) {
                            collectionLoss.entries
                                .firstOrNull()
                                ?.let { it.key to it.value }
                                .also { if (it == null) lossWork = null }
                        } ?: break
                    try {
                        repository.noteCollectionLoss(entry.first, entry.second)
                        synchronized(this@TrackingApp) {
                            val remaining = (collectionLoss[entry.first] ?: 0) - entry.second
                            if (remaining == 0L) collectionLoss.remove(entry.first)
                            else collectionLoss[entry.first] = remaining
                        }
                    } catch (e: kotlinx.coroutines.CancellationException) {
                        throw e
                    } catch (_: Exception) {
                        kotlinx.coroutines.delay(1000)
                    }
                }
            }
    }

    @Synchronized
    fun finishTracking(): kotlinx.coroutines.Job {
        stopWork
            ?.takeIf { it.isActive }
            ?.let {
                return it
            }
        val startup = sessionStartup
        return durableWork
            .launch {
                startup?.join()
                var failed = false
                while (kotlinx.coroutines.currentCoroutineContext().isActive) {
                    try {
                        repository.endTracking()
                        operational.update {
                            it.copy(
                                tracking = false,
                                stopping = false,
                                error = if (failed) null else it.error,
                            )
                        }
                        break
                    } catch (e: kotlinx.coroutines.CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        if (!failed) recorder.event(DiagnosticEvent.LOOP_FAILURE)
                        failed = true
                        operational.update {
                            it.copy(error = "Cannot save Stop; waiting for session storage")
                        }
                        kotlinx.coroutines.delay(1000)
                    }
                }
            }
            .also { stopWork = it }
    }

    var sessionReady = kotlinx.coroutines.CompletableDeferred<TrackingSession>()
    @Volatile var sessionStartup: kotlinx.coroutines.Job? = null
    val repository by lazy { Repository(TrackingDatabase.open(this)) }
    val persistencePolicy by lazy {
        LocalPersistencePolicy(getSharedPreferences("gnss-persistence", MODE_PRIVATE))
    }
    val observationPersistence by lazy {
        ObservationPersistence(
            { value -> repository.saveObservation(value) },
            scope = durableWork,
            policy = { persistencePolicy.state },
            onOverflow = { value -> value.session?.let { recordCollectionLoss(it) } },
            onSaved = { value, row ->
                recorder.event(
                    DiagnosticEvent.SNAPSHOT_SAVED,
                    value.generation,
                    report =
                        ReportEvidence(
                            reportReference(row.messageId),
                            row.type,
                            row.sequence,
                            utc(value.capturedMillis),
                            value.fix.observed_at,
                        ),
                )
            },
            onFailure = {
                recorder.event(DiagnosticEvent.LOOP_FAILURE)
                operational.update {
                    it.copy(
                        error =
                            "GNSS capture policy or persistence failed. Dense fallback is active. Check Diagnostics and storage; uncommitted history is not yet durable."
                    )
                }
            },
        )
    }
    val operational = MutableStateFlow(Operational())
    val recorder by lazy {
        DiagnosticRecorder(DiagnosticJournal(java.io.File(filesDir, "diagnostics")))
    }
    // Process-local opt-in. It defaults off on cold start and writes only to Diagnostics.
    val physicalButtonTest by lazy {
        PhysicalButtonTestController(record = recorder::physicalButton)
    }
    val diagnostics = MutableStateFlow<GnssDiagnostic?>(null)
    val latest = LatestLocation(SystemClock)
    val health by lazy { DeviceHealth(this, latest) }
    private val recoveryReady = CompletableDeferred<Unit>()
    val sos by lazy {
        SosEngine(
            repository,
            latest,
            health::snapshot,
            evidence = recorder::sos,
            beforeSave = {
                observationPersistence.retainBoundary("sos_boundary")
                recoveryReady.await()
            },
        )
    }
    val sosNotice = MutableStateFlow<String?>(null)
    // Request metadata only: persistencePolicy remains the sole policy authority.
    val adaptiveRequests = MutableStateFlow(0L)
    private var policyWrite: Job? = null
    private var policyRequest = 0L
    @Volatile
    var pendingAdaptive: Boolean? = null
        private set

    @Volatile
    var adaptiveSaveFailed = false
        private set

    @Synchronized
    fun requestAdaptive(enabled: Boolean): Job {
        val request = ++policyRequest
        val previous = policyWrite
        pendingAdaptive = enabled
        adaptiveSaveFailed = false
        adaptiveRequests.value++
        return durableWork
            .launch {
                previous?.join()
                val result = runCatching {
                    persistencePolicy.setEnabled(enabled, utc(SystemClock.wallMillis()))
                }
                recorder.event(
                    if (result.isSuccess) DiagnosticEvent.PERSISTENCE_POLICY_CHANGED
                    else DiagnosticEvent.PERSISTENCE_POLICY_FAILED,
                    persistencePolicy = persistencePolicy.state,
                )
                synchronized(this@TrackingApp) {
                    if (request == policyRequest) {
                        adaptiveSaveFailed = result.isFailure
                        pendingAdaptive = null
                        adaptiveRequests.value++
                    }
                }
            }
            .also { policyWrite = it }
    }

    val workScope = durableWork
    @Volatile var activityVisible = false
    @Volatile var lastCaptureElapsed = 0L
    val transport by lazy { LanTransport(health::wifiNetwork) }
    val controlKeys by lazy { ControlKeyStore(this) }
    internal val pairing by lazy { PairingClient(LanTransport(health::wifiNetwork)::pair) }
    private val pairingCommit = kotlinx.coroutines.sync.Mutex()
    val commandControl: CommandControl by lazy {
        CommandControl(
            repository,
            transport,
            controlKeys::load,
            adaptive = { enabled, at -> persistencePolicy.setEnabled(enabled, at) },
            adaptiveFallback = { observationPersistence.samplingState.fallback },
            sync = {
                operational.update { it.copy(historyPaused = false) }
                sender.requestDrain()
            },
            tracking = { start -> executeRemoteTracking(start) },
            alertOutput = NotificationPhoneAlertOutput(this),
            stagedCredential = { controlKeys.pendingPairing()?.credential },
            alertRuntimeAllowed = {
                activityVisible || operational.value.tracking || operational.value.transferActive
            },
        )
    }

    internal suspend fun authorizePairing(pending: PendingPairing) = pairingCommit.withLock {
        val state = repository.state()
        if (state.endpoint != pending.endpoint || state.endpointGeneration != pending.previousGeneration ||
            state.deviceId != pending.credential.device
        ) throw PairingProblem("Command settings changed. Start pairing again.")
        if (controlKeys.hasPendingPairing()) throw PairingProblem("Check the pending pairing first.")
        // The phone's approval is durable before any commit can reach Command.
        controlKeys.stagePairing(pending)
        finishPairing(pending)
    }

    internal suspend fun resumePairing() = pairingCommit.withLock {
        finishPairing(controlKeys.pendingPairing() ?: throw PairingProblem("No readable pending pairing."))
    }

    internal suspend fun discardPairing() = pairingCommit.withLock {
        val pending = controlKeys.pendingPairing()
        if (pending != null && repository.state().controlEnrollment == pending.credential.enrollment) {
            controlKeys.save(pending.credential)
        }
        controlKeys.clearPairing()
    }

    private suspend fun finishPairing(pending: PendingPairing) {
        val state = repository.state()
        val credential = pending.credential
        if (state.deviceId != credential.device || state.endpoint != pending.endpoint) {
            throw PairingProblem("Open the saved Command address to check this pairing.")
        }
        // After a process crash, Room may already point to the staged key. In
        // that case only finalising the Keystore preference is still required.
        if (state.controlEnrollment != credential.enrollment) {
            if (state.endpointGeneration != pending.previousGeneration)
                throw PairingProblem("Access changed after pairing started. Review the current enrollment.")
            pairing.commit(pending)
            commandControl.bind(credential, expectedGeneration = pending.previousGeneration) {}
        }
        controlKeys.save(credential)
        controlKeys.clearPairing()
    }

    /**
     * Same recorder/document operation, app-owned so Activity/theme recreation cannot cancel it.
     */
    @Synchronized
    fun exportDiagnostics(uri: android.net.Uri) {
        if (operational.value.diagnosticExporting) return
        operational.update {
            it.copy(
                diagnosticExportSelecting = false,
                diagnosticExporting = true,
                diagnosticExportStatus = getString(R.string.diagnostics_exporting),
            )
        }
        workScope.launch {
            var temporary: java.io.File? = null
            try {
                val file = java.io.File.createTempFile("gnss-export-", ".zip", cacheDir)
                temporary = file
                val info = packageManager.getPackageInfo(packageName, 0)
                val version =
                    if (android.os.Build.VERSION.SDK_INT >= 28) info.longVersionCode
                    else {
                        @Suppress("DEPRECATION") info.versionCode.toLong()
                    }
                recorder.export(
                    file,
                    DiagnosticBuild(
                        info.versionName ?: "unknown",
                        version,
                        android.os.Build.VERSION.SDK_INT,
                        BuildConfig.SOURCE_REVISION,
                    ),
                    repository.dao.commandHistory(),
                )
                contentResolver.openOutputStream(uri, "wt")?.use { out ->
                    file.inputStream().use { it.copyTo(out) }
                } ?: error("Cannot open selected document")
                operational.update {
                    it.copy(diagnosticExportStatus = getString(R.string.diagnostics_exported))
                }
            } catch (e: CancellationException) {
                operational.update {
                    it.copy(diagnosticExportStatus = getString(R.string.diagnostics_export_failed))
                }
                throw e
            } catch (_: Exception) {
                operational.update {
                    it.copy(diagnosticExportStatus = getString(R.string.diagnostics_export_failed))
                }
            } finally {
                withContext(NonCancellable + Dispatchers.IO) { temporary?.delete() }
                operational.update { it.copy(diagnosticExporting = false) }
            }
        }
    }

    suspend fun stopPhoneAlertOutput(id: String) {
        try {
            commandControl.stopAlertOutput(id)
            operational.update {
                if (it.error?.startsWith("Alert output stop") == true) it.copy(error = null) else it
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            operational.update {
                it.copy(
                    error =
                        "Alert output stop could not be confirmed. Retry from alert details; recipient acknowledgement is a separate recorded action."
                )
            }
        }
    }

    suspend fun acknowledgePhoneAlert(id: String) {
        try {
            commandControl.acknowledgeAlert(id)
            operational.update {
                if (
                    it.error?.startsWith("Alert acknowledgement") == true ||
                        it.error?.startsWith("Alert output stop") == true
                )
                    it.copy(error = null)
                else it
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            operational.update {
                it.copy(
                    error =
                        "Alert acknowledgement could not be saved or output stopped. Reopen the alert and retry; check the retained acknowledgement and delivery status."
                )
            }
        }
    }

    internal suspend fun executeRemoteTracking(start: Boolean): Pair<String, String> {
        if (start) {
            if (operational.value.tracking && repository.state().tracking)
                return "applied" to "Tracking already active"
            if (!activityVisible)
                return "blocked" to
                    "OS background restriction: open Android app to permit remote Start"
            val ready = FieldPreflight(this).snapshot()
            if (
                !ready.precise ||
                    ready.gps != true ||
                    ready.notifications != true ||
                    ready.powerSave != false
            )
                return "blocked" to
                    "Needs user interaction: precise location, GPS, notifications and Battery Saver preflight required"
            return try {
                withContext(Dispatchers.Main) {
                    if (!activityVisible) throw IllegalStateException("Activity hidden")
                    startForegroundService(
                        android.content.Intent(this@TrackingApp, TrackingService::class.java)
                    )
                }
                val active =
                    withTimeoutOrNull(3000) {
                        while (!operational.value.tracking) {
                            if (operational.value.error != null) break
                            delay(25)
                        }
                        operational.value.tracking
                    }
                if (active == true && repository.state().tracking)
                    "applied" to "Tracking active: service and durable session verified"
                else
                    "unknown" to
                        "Start attempted; actual service activation not confirmed; inspect Android"
            } catch (_: Exception) {
                "blocked" to
                    "OS denied foreground location service; open Android and use local Start"
            }
        }
        withContext(Dispatchers.Main) {
            stopService(android.content.Intent(this@TrackingApp, TrackingService::class.java))
        }
        val stopped =
            withTimeoutOrNull(3000) {
                while (operational.value.tracking || operational.value.starting) delay(25)
                finishTracking().join()
                !repository.state().tracking
            }
        return if (stopped == true)
            "applied" to "Tracking stopped: collection service and durable session verified"
        else "unknown" to "Stop attempted; service/session teardown not confirmed"
    }

    val sender: Sender by lazy {
        Sender(
            repository,
            transport,
            SystemClock,
            evidence = recorder::sos,
            controlStep = { withContext(NonCancellable) { commandControl.step() } },
            prepareLive = {
                // Promote the actual latest candidate at a LIVE opportunity without
                // waiting for SQLite or delaying SOS. Retry selection on the next
                // sender iteration once the shared writer has committed it.
                !persistencePolicy.state.enabled || observationPersistence.prepareLive()
            },
            deliveryEvidence = { kind, report ->
                recorder.event(kind, diagnostics.value?.serviceGeneration, report = report)
            },
        ) {
            capture()
        }
    }

    suspend fun capture(): Outbound {
        val row = repository.snapshot(SystemClock.wallMillis(), null, health.snapshot())
        runCatching {
            val message = Protocol.decodeMessage(row.json)
            recorder.event(
                DiagnosticEvent.SNAPSHOT_SAVED,
                diagnostics.value?.serviceGeneration,
                report =
                    ReportEvidence(
                        reportReference(row.messageId),
                        row.type,
                        row.sequence,
                        message.captured_at,
                        null,
                    ),
            )
        }
        lastCaptureElapsed = SystemClock.elapsedMillis()
        return row
    }

    /**
     * #91: success feedback for a newly saved SOS, held by the app rather than the Activity that
     * triggered it, so screen recreation between trigger and save cannot lose it. At most one
     * pending success exists; [takeSosSuccess] consumes it once, on the main thread.
     */
    private var pendingSosSuccessAt: Long? = null

    /** Set by the resumed Activity; null while no Activity is resumed. Main thread only. */
    var sosSuccessListener: (() -> Unit)? = null

    /**
     * Returns true exactly once per newly saved SOS, if it was saved at most
     * [SOS_SUCCESS_WINDOW_MS] ago (a return to the app later must not replay old feedback).
     */
    fun takeSosSuccess(now: Long = SystemClock.elapsedMillis()): Boolean {
        val at = pendingSosSuccessAt ?: return false
        pendingSosSuccessAt = null
        return now - at in 0..SOS_SUCCESS_WINDOW_MS
    }

    // App-owned activation survives Activity destruction. The tracking FGS keeps the process
    // available in the field; without it, sending is best effort only while this process lives.
    // Success feedback is offered only after a new SOS is durably saved locally: never for a
    // coalesced repeat or a failed save, and never after Command receipt (#91).
    fun activateSos(trigger: SosTrigger) {
        sosNotice.value = "SOS trigger detected — saving on phone…"
        val detectedAt = SystemClock.wallMillis()
        val detectedElapsed = SystemClock.elapsedMillis()
        workScope.launch {
            try {
                val result = sos.activate(trigger, detectedAt, detectedElapsed)
                sosNotice.value =
                    if (result.created) "SOS saved on phone"
                    else "Repeated trigger ignored — existing SOS retained"
                if (result.created) {
                    val savedAt = SystemClock.elapsedMillis()
                    android.os.Handler(android.os.Looper.getMainLooper()).post {
                        pendingSosSuccessAt = savedAt
                        sosSuccessListener?.invoke()
                    }
                }
            } catch (e: Exception) {
                sosNotice.value =
                    "SOS NOT SAVED — storage unavailable. Retry activation; use another emergency path."
            }
        }
    }

    fun syncAllNow() {
        if (
            !operational.value.historyPaused &&
                (sender.aggressive || operational.value.drainStarting)
        )
            return
        val token = drainGeneration.incrementAndGet()
        operational.update { it.copy(historyPaused = false, drainStarting = true) }
        drainWork =
            workScope.launch {
                try {
                    if (!operational.value.historyPaused) sender.requestDrain()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    operational.update {
                        it.copy(error = "Cannot resume saved delivery — check storage")
                    }
                } finally {
                    if (drainGeneration.get() == token)
                        operational.update { it.copy(drainStarting = false) }
                }
            }
    }

    fun pauseHistory() {
        drainGeneration.incrementAndGet()
        drainWork?.cancel()
        operational.update { it.copy(historyPaused = true, drainStarting = false) }
        sender.pauseDrain()
    }

    override fun onCreate() {
        super.onCreate()
        workScope.launch {
            try {
                repository.dao.sosHistory().forEach {
                    recorder.sos(
                        DiagnosticEvent.SOS_RESTORED,
                        SosEvidence(sosReference(it.messageId)),
                    )
                }
            } catch (e: Exception) {
                sosNotice.value = "Cannot restore saved SOS — open app and check storage"
            } finally {
                recoveryReady.complete(Unit)
            }
            // Policy diagnostics must never gate SOS recovery or activation.
            runCatching {
                recorder.event(
                    DiagnosticEvent.PERSISTENCE_POLICY_RESTORED,
                    persistencePolicy = persistencePolicy.state,
                )
            }
        }
        workScope.launch {
            var visibleWifi: android.net.Network? = null
            while (isActive) {
                runCatching { commandControl.tickAlerts() }
                if (
                    (activityVisible || operational.value.transferActive) &&
                        !operational.value.tracking
                ) {
                    try {
                        val wifi = health.wifiNetwork()
                        if (wifi != visibleWifi) {
                            visibleWifi = wifi
                            transport.invalidate()
                            if (wifi != null) sender.connectivityRestored()
                        }
                        val snapshot = health.snapshot()
                        operational.update { it.copy(health = snapshot) }
                        sender.step(
                            retainedOnly = true,
                            pauseHistory = operational.value.historyPaused,
                        )
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        sosNotice.value = "Saved delivery unavailable — check storage and receiver"
                    }
                }
                if (
                    (!activityVisible && !operational.value.transferActive) ||
                        operational.value.tracking
                )
                    visibleWifi = null
                delay(
                    if (
                        (activityVisible || operational.value.transferActive) &&
                            !operational.value.tracking &&
                            sender.attemptedLastStep
                    )
                        1
                    else 250
                )
            }
        }
    }

    internal suspend fun finishForTests() {
        workScope.coroutineContext[Job]?.cancelAndJoin()
        recorder.finish()
    }
}

/** How long a saved SOS's success feedback may wait for a resumed screen (#91). */
const val SOS_SUCCESS_WINDOW_MS = 10_000L
