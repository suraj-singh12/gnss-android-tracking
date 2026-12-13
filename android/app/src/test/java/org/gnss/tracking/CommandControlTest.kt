package org.gnss.tracking

import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import com.google.gson.Gson
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.*
import org.junit.Assert.*
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [28], application = android.app.Application::class)
class CommandControlTest {
    private lateinit var db: TrackingDatabase
    private lateinit var repository: Repository
    private lateinit var key: ControlCredential
    private lateinit var engine: CommandControl
    private val clock = FakeClock(1791288000000)
    private val gson = Gson()
    private var instructions = emptyList<Map<String, Any?>>()
    private var forged = false
    private var syncCount = 0
    private var adaptiveCount = 0
    private var trackingCalls = 0
    private var failAdaptive = false
    private var storedResults = 0
    private var capturedRequest = ""
    private var capturedResponse = ""
    private var replay = false
    private var responseDelayMillis = 0L
    private var alertAttempts = 0
    private var alertStops = 0
    private var failOutputStop = false
    private var outputBlocked = false
    private val output =
        object : PhoneAlertOutput {
            override fun attempt(
                row: CommandRecord,
                spec: PhoneAlertSpec,
                remaining: Long,
            ): Pair<String, String> {
                assertTrue(runBlocking { repository.dao.command(row.id)?.attempted == true })
                alertAttempts++
                return if (outputBlocked) "alert_blocked" to "Notification permission denied"
                else
                    "output_attempted" to
                        "Notification/sound/vibration attempted; actual output unknown"
            }

            override fun stop(id: String) {
                if (failOutputStop) error("injected OS cancellation failure")
                alertStops++
            }
        }

    private val transport =
        object : Transport {
            override suspend fun post(endpoint: String, immutableJson: String) = error("unused")

            override suspend fun control(endpoint: String, json: String): Response {
                capturedRequest = json
                val request = gson.fromJson(json, ControlEnvelope::class.java)
                assertEquals(
                    ControlCrypto.mac(key.key, "phone", key.device, key.enrollment, request.data),
                    request.mac,
                )
                val body =
                    Protocol.parse(String(java.util.Base64.getDecoder().decode(request.data)))
                val confirmations = mutableMapOf<String, String>()
                for (result in body["results"].asJsonArray) {
                    storedResults++
                    confirmations[result.asJsonObject["id"].asString] =
                        ControlCrypto.hash(result.toString())
                }
                val raw =
                    gson.toJson(
                        mapOf(
                            "version" to 1,
                            "authority" to key.authority,
                            "nonce" to body["nonce"].asString,
                            "at" to clock.now,
                            "commands" to
                                (if (body["results_only"]?.asBoolean == true)
                                    emptyList<Map<String, Any?>>()
                                else instructions),
                            "confirmed" to confirmations,
                        )
                    )
                val data = java.util.Base64.getEncoder().encodeToString(raw.toByteArray())
                val value =
                    gson.toJson(
                        ControlEnvelope(
                            key.device,
                            key.enrollment,
                            data,
                            if (forged) "invalid"
                            else
                                ControlCrypto.mac(
                                    key.key,
                                    "command",
                                    key.device,
                                    key.enrollment,
                                    data,
                                ),
                        )
                    )
                if (replay) return Response(200, capturedResponse)
                capturedResponse = value
                clock.now += responseDelayMillis
                responseDelayMillis = 0
                return Response(200, value)
            }
        }

    @Before
    fun setup() = runBlocking {
        val context: Context = ApplicationProvider.getApplicationContext()
        db = Room.inMemoryDatabaseBuilder(context, TrackingDatabase::class.java).build()
        repository = Repository(db, clock)
        repository.settings("test", "test", "http://192.168.1.2:8080", 10)
        key =
            ControlCredential(
                Protocol.newId(),
                repository.state().deviceId,
                Protocol.newId(),
                "01".repeat(32),
            )
        engine =
            CommandControl(
                repository,
                transport,
                { key },
                adaptive = { enabled, at ->
                    adaptiveCount++
                    if (failAdaptive) error("storage failure")
                    PersistencePolicy(enabled = enabled, effectiveAt = at)
                },
                sync = { syncCount++ },
                tracking = { start ->
                    trackingCalls++
                    if (start) "blocked" to "OS background restriction"
                    else "applied" to "Tracking stopped and verified"
                },
                clock = clock,
                alertOutput = output,
            )
        engine.bind(key) {}
    }

    @After
    fun cleanup() {
        db.close()
    }

    @Test
    fun staleEnrollmentReviewCannotReplaceBindingOrWritePrivateKeys() = runBlocking {
        val before = repository.state()
        var stored = false
        assertTrue(
            runCatching {
                    engine.bind(key, expectedGeneration = before.endpointGeneration - 1) {
                        stored = true
                    }
                }
                .isFailure
        )
        assertFalse(stored)
        assertEquals(before, repository.state())
    }

    @Test
    fun emptyAuthenticatedPollPersistsHistoryButRestartRequiresFreshContact() = runBlocking {
        engine.step()
        val state = repository.state()
        assertEquals(clock.now, state.controlLastSuccess)
        assertEquals(state.endpointGeneration, state.controlLastGeneration)
        assertTrue(engine.contactFresh(state))
        assertEquals("Contact verified", commandContactLabel(state, engine.contact, clock.now))
        assertEquals(
            "Contact unavailable",
            commandContactLabel(state, engine.contact, clock.now + 30_000),
        )
        assertEquals("Contact unavailable", commandContactLabel(state, null, clock.now))
        clock.now += 5000
        forged = true
        engine.step()
        assertFalse(engine.contactFresh(repository.state()))
        assertEquals(
            "Authentication failed",
            commandContactLabel(repository.state(), engine.contact, clock.now),
        )
        assertEquals(state.controlLastSuccess, repository.state().controlLastSuccess)
        forged = false
        clock.now += 31000
        engine.step()
        assertTrue(engine.contactFresh(repository.state()))
        repository.settings("test", "test", "http://192.168.1.3:8080", 10)
        assertFalse(engine.contactFresh(repository.state()))
        engine.disable()
        assertEquals(
            "Disabled on this phone",
            commandContactLabel(repository.state(), engine.contact, clock.now),
        )
        engine.bind(key) {}
        assertEquals(
            "Credential enrolled",
            commandContactLabel(repository.state(), engine.contact, clock.now),
        )
        assertNotNull(repository.state().controlLastSuccess)
        assertNotEquals(
            repository.state().endpointGeneration,
            repository.state().controlLastGeneration,
        )
    }

    @Test
    fun mismatchedLocalCredentialIsAuthenticationFailureWithoutAnExchange() = runBlocking {
        key = key.copy(authority = Protocol.newId())
        engine.step()
        assertEquals(
            "Authentication failed",
            commandContactLabel(repository.state(), engine.contact, clock.now),
        )
        assertTrue(capturedRequest.isEmpty())
        assertEquals(ContactFailure.AUTHENTICATION, engine.contactUpdates.value?.failure)
        assertNull(repository.state().controlLastSuccess)
    }

    @Test
    fun contactFreshnessIsMonotonicAndCannotCrossBindings() {
        val state =
            Installation(
                controlAuthority = "authority",
                controlEnrollment = "enrollment",
                endpointGeneration = 4,
            )
        val evidence = AuthenticatedContact(4, "authority", "enrollment", 100000, 5000)
        assertTrue(evidence.fresh(state, 34999))
        assertFalse(evidence.fresh(state, 35000))
        assertFalse(evidence.fresh(state, 4999))
        assertTrue(evidence.copy(receivedUtc = -1000000).fresh(state, 5001))
        assertFalse(evidence.fresh(state.copy(controlAuthority = "other"), 5001))
        assertFalse(evidence.fresh(state.copy(controlEnrollment = "other"), 5001))
        assertFalse(evidence.fresh(state.copy(endpointGeneration = 5), 5001))
        assertFalse(evidence.copy(failure = ContactFailure.TRANSPORT).fresh(state, 5001))
    }

    private fun ins(
        op: String = "adaptive",
        order: Long = 1,
        version: Int = 1,
        expires: Long = clock.now + 300000,
        payload: Map<String, Any?> = mapOf("enabled" to true),
        disposition: String = "queued",
    ) =
        mapOf(
            "id" to Protocol.newId(),
            "authority" to key.authority,
            "device" to key.device,
            "enrollment" to key.enrollment,
            "operation" to op,
            "ordering" to order,
            "version" to version,
            "created" to clock.now,
            "expires" to expires,
            "payload" to payload,
            "disposition" to disposition,
        )

    private suspend fun poll() {
        clock.now += 6000
        engine.step()
    }

    private fun alert(
        mode: String = "urgent",
        expires: Long = clock.now + 300000,
        disposition: String = "queued",
    ) =
        ins(
            "alert",
            1,
            expires = expires,
            payload =
                mapOf(
                    "mode" to mode,
                    "message" to "Check in",
                    "duration_s" to if (mode == "normal") 5 else 60,
                    "repeat_s" to if (mode == "normal") 5 else 10,
                ),
            disposition = disposition,
        )

    @Test
    fun alertLocalButtonPersistsOnceAndStopsDuplicateReplay() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        poll()
        val id = command["id"] as String
        assertEquals("output_attempted", repository.dao.command(id)!!.state)
        assertEquals(1, alertAttempts)
        engine.acknowledgeAlert(id)
        engine.acknowledgeAlert(id)
        val ack = repository.dao.command(id)!!
        assertEquals("recipient_acknowledged", ack.state)
        val revision = ack.revision
        assertEquals(1, ack.events.lines().count { it.contains("recipient_acknowledged") })
        repeat(4) { poll() }
        assertEquals(1, alertAttempts)
        assertEquals(revision, repository.dao.command(id)!!.revision)
        assertTrue(repository.dao.command(id)!!.confirmed)
    }

    @Test
    fun stopOnlyIsDurableIdempotentAndStillAllowsExplicitAck() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        poll()
        val id = command["id"] as String
        engine.stopAlertOutput(id)
        val stopped = repository.dao.command(id)!!
        assertEquals("unknown", stopped.state)
        assertTrue(stopped.localOutputStoppedAt > 0)
        assertFalse(stopped.confirmed)
        engine.stopAlertOutput(id)
        assertEquals(stopped.revision, repository.dao.command(id)!!.revision)
        engine =
            CommandControl(
                repository,
                transport,
                { key },
                { _, _ -> PersistencePolicy() },
                {},
                { "blocked" to "test" },
                clock = clock,
                alertOutput = output,
            )
        engine.tickAlerts()
        assertEquals(
            stopped.localOutputStoppedAt,
            repository.dao.command(id)!!.localOutputStoppedAt,
        )
        repeat(3) { poll() }
        assertEquals(1, alertAttempts)
        assertTrue(repository.dao.command(id)!!.confirmed)
        assertEquals(1, repository.dao.unresolvedCommands())
        engine.acknowledgeAlert(id)
        assertEquals("recipient_acknowledged", repository.dao.command(id)!!.state)
        assertEquals(
            stopped.localOutputStoppedAt,
            repository.dao.command(id)!!.localOutputStoppedAt,
        )
    }

    @Test
    fun failedOutputCancellationRetainsIntentWithoutClaimingCompletedStopOrAck() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        poll()
        val id = command["id"] as String
        failOutputStop = true
        assertTrue(runCatching { engine.stopAlertOutput(id) }.isFailure)
        val requested = repository.dao.command(id)!!
        assertTrue(requested.localOutputStopRequestedAt > 0)
        assertEquals(0L, requested.localOutputStoppedAt)
        assertEquals("unknown", requested.state)
        repeat(3) { poll() }
        assertEquals(1, alertAttempts)
        val sealed = repository.dao.command(id)!!.result()
        failOutputStop = false
        engine.stopAlertOutput(id)
        assertEquals(sealed, repository.dao.command(id)!!.result())
        assertTrue(repository.dao.command(id)!!.localOutputStoppedAt > 0)
        assertEquals("unknown", repository.dao.command(id)!!.state)
        engine.acknowledgeAlert(id)
        assertEquals("recipient_acknowledged", repository.dao.command(id)!!.state)
    }

    @Test
    fun concurrentLocalStopAndAcknowledgementCannotDowngradeHumanAck() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        poll()
        val id = command["id"] as String
        kotlinx.coroutines.coroutineScope {
            launch { engine.stopAlertOutput(id) }
            launch { engine.acknowledgeAlert(id) }
        }
        assertEquals("recipient_acknowledged", repository.dao.command(id)!!.state)
        engine.stopAlertOutput(id)
        assertEquals("recipient_acknowledged", repository.dao.command(id)!!.state)
    }

    @Test
    fun stopOnlyStorageFailureDoesNotInventAckOrSavedStop() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        poll()
        val id = command["id"] as String
        db.openHelper.writableDatabase.execSQL(
            "CREATE TRIGGER fail_stop BEFORE UPDATE ON command_journal WHEN NEW.localOutputStopRequestedAt>0 BEGIN SELECT RAISE(ABORT, 'injected stop failure'); END"
        )
        assertTrue(runCatching { engine.stopAlertOutput(id) }.isFailure)
        assertEquals("output_attempted", repository.dao.command(id)!!.state)
        assertEquals(0L, repository.dao.command(id)!!.localOutputStoppedAt)
        db.openHelper.writableDatabase.execSQL("DROP TRIGGER fail_stop")
        engine.stopAlertOutput(id)
        assertEquals("unknown", repository.dao.command(id)!!.state)
    }

    @Test
    fun urgentRepeatsBoundedActualExpiryAndAuthenticatedCancel() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        poll()
        clock.now += 10001
        engine.tickAlerts()
        assertEquals(2, alertAttempts)
        instructions = listOf(command + ("disposition" to "cancel_requested_unknown"))
        poll()
        assertEquals("cancelled", repository.dao.command(command["id"] as String)!!.state)
        clock.now += 100000
        engine.tickAlerts()
        assertEquals(2, alertAttempts)
        assertTrue(alertStops > 0)
    }

    @Test
    fun normalOneAttemptBlockedLocalAckAndLateExpiry() = runBlocking {
        val normal = alert("normal")
        instructions = listOf(normal)
        poll()
        repeat(3) {
            clock.now += 10000
            engine.tickAlerts()
        }
        assertEquals(1, alertAttempts)
        assertEquals("output_attempted", repository.dao.command(normal["id"] as String)!!.state)
        engine.acknowledgeAlert(normal["id"] as String)
        outputBlocked = true
        val blocked = alert().toMutableMap().apply { this["ordering"] = 2 }
        instructions = listOf(blocked)
        poll()
        assertEquals("alert_blocked", repository.dao.command(blocked["id"] as String)!!.state)
        engine.acknowledgeAlert(blocked["id"] as String)
        assertEquals(
            "recipient_acknowledged",
            repository.dao.command(blocked["id"] as String)!!.state,
        )
        val expired = alert(expires = clock.now)
        instructions = listOf(expired)
        poll()
        assertEquals("expired", repository.dao.command(expired["id"] as String)!!.state)
        assertEquals(2, alertAttempts)
    }

    @Test
    fun processRestartNeverRestartsOutputAndDurationIsAuthoritative() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        poll()
        clock.now += 60001
        engine.tickAlerts()
        assertEquals("expired", repository.dao.command(command["id"] as String)!!.state)
        assertEquals(1, alertAttempts)
        val active = alert().toMutableMap().apply { this["ordering"] = 2 }
        instructions = listOf(active)
        poll()
        engine =
            CommandControl(
                repository,
                transport,
                { key },
                { _, _ -> PersistencePolicy() },
                {},
                { "blocked" to "test" },
                clock = clock,
                alertOutput = output,
            )
        engine.tickAlerts()
        assertEquals("unknown", repository.dao.command(active["id"] as String)!!.state)
        poll()
        assertEquals(2, alertAttempts)
        val recovered = repository.dao.command(active["id"] as String)!!
        assertTrue(recovered.confirmed)
        assertEquals(0L, recovered.localOutputStopRequestedAt)
        engine.stopAlertOutput(recovered.id)
        val stopped = repository.dao.command(recovered.id)!!
        assertEquals(recovered.result(), stopped.result())
        assertTrue(stopped.confirmed)
        assertTrue(stopped.localOutputStopRequestedAt > 0 && stopped.localOutputStoppedAt > 0)
        assertEquals(1, repository.dao.unresolvedCommands())
        engine.acknowledgeAlert(recovered.id)
        assertEquals("recipient_acknowledged", repository.dao.command(recovered.id)!!.state)
    }

    @Test
    fun alertAuthenticationTargetReplayAndLocalRevocation() = runBlocking {
        val command = alert()
        instructions = listOf(command)
        forged = true
        poll()
        assertEquals(0, alertAttempts)
        forged = false
        instructions = listOf(command + ("device" to Protocol.newId()))
        poll()
        assertEquals(0, alertAttempts)
        instructions = listOf(command)
        poll()
        assertEquals(1, alertAttempts)
        replay = true
        poll()
        assertEquals(1, alertAttempts)
        engine.disable()
        assertEquals("unknown", repository.dao.command(command["id"] as String)!!.state)
        assertTrue(alertStops > 0)
    }

    @Test
    fun skewedWallClockAndSuspendedResponseCannotStartExpiredAlert() = runBlocking {
        val skewed =
            object : Clock {
                override fun wallMillis() = clock.now - 45000

                override fun elapsedMillis() = clock.now
            }
        for (mode in listOf("normal", "urgent")) {
            val command = alert(mode, expires = clock.now + 5000)
            instructions = listOf(command)
            responseDelayMillis =
                10000 // Signed at t0, processed ten seconds later; wall time is behind.
            val delayed =
                CommandControl(
                    repository,
                    transport,
                    { key },
                    { _, _ -> PersistencePolicy() },
                    {},
                    { "blocked" to "test" },
                    clock = skewed,
                    alertOutput = output,
                )
            delayed.step()
            val row = repository.dao.command(command["id"] as String)!!
            assertEquals("expired", row.state)
            assertFalse(row.attempted)
            assertEquals(0, alertAttempts)
        }
    }

    @Test
    fun malformedAlertModeIsDurablyRejectedWithoutOutput() = runBlocking {
        val command =
            ins(
                "alert",
                payload =
                    mapOf(
                        "mode" to mapOf("invalid" to true),
                        "message" to "",
                        "duration_s" to 60,
                        "repeat_s" to 10,
                    ),
            )
        instructions = listOf(command)
        poll()
        val row = repository.dao.command(command["id"] as String)!!
        assertEquals("rejected", row.state)
        assertFalse(row.attempted)
        assertEquals(0, alertAttempts)
    }

    @Test
    fun sharedAlertPayloadFixtures() {
        val fixture =
            Protocol.parse(
                javaClass.classLoader!!.getResource("control-v1/alerts.json")!!.readText()
            )
        assertEquals("normal", PhoneAlertSpec.parse(fixture["normal"].asJsonObject).mode)
        assertEquals(60, PhoneAlertSpec.parse(fixture["urgent"].asJsonObject).duration_s)
        assertTrue(
            runCatching { PhoneAlertSpec.parse(fixture["invalid_duration"].asJsonObject) }.isFailure
        )
    }

    @Test
    fun roomFiveToSixMigrationPreservesInstallationAndOriginalRows() = runBlocking {
        val context: Context = ApplicationProvider.getApplicationContext()
        val name = "command-migration-${Protocol.newId()}.db"
        val file = context.getDatabasePath(name)
        file.parentFile!!.mkdirs()
        val schema =
            Protocol.parse(
                    javaClass.classLoader!!
                        .getResource("org.gnss.tracking.TrackingDatabase/5.json")!!
                        .readText(),
                    maximumBytes = 200000,
                )["database"]
                .asJsonObject
        android.database.sqlite.SQLiteDatabase.openOrCreateDatabase(file, null).use { old ->
            for (entity in schema["entities"].asJsonArray) {
                val value = entity.asJsonObject
                old.execSQL(
                    value["createSql"]
                        .asString
                        .replace("${'$'}{TABLE_NAME}", value["tableName"].asString)
                )
                for (index in (value["indices"]?.asJsonArray ?: com.google.gson.JsonArray())) old
                    .execSQL(
                        index.asJsonObject["createSql"]
                            .asString
                            .replace("${'$'}{TABLE_NAME}", value["tableName"].asString)
                    )
            }
            old.execSQL(
                "INSERT INTO installation (`key`,deviceId,sequence,partyId,partyName,endpoint,localInterval,version,tracking,endpointGeneration,deliveryPaused) VALUES(1,?,1,'legacy','legacy','http://192.168.1.2',15,0,0,0,0)",
                arrayOf(key.device),
            )
            old.execSQL(
                "INSERT INTO outbox (sequence,messageId,type,capturedMillis,json,quarantined,attempts,nextAttemptMillis,historical) VALUES(1,?,'status',1,'immutable original',0,0,0,0)",
                arrayOf(Protocol.newId()),
            )
            old.version = 5
        }
        val migrated =
            Room.databaseBuilder(context, TrackingDatabase::class.java, name)
                .addMigrations(
                    TrackingDatabase.MIGRATION_5_6,
                    TrackingDatabase.MIGRATION_6_7,
                    TrackingDatabase.MIGRATION_7_8,
                )
                .build()
        try {
            val restored = Repository(migrated, clock)
            assertEquals(key.device, restored.state().deviceId)
            assertEquals(15, restored.state().localInterval)
            assertTrue(restored.state().controlRequired)
            assertEquals("immutable original", restored.dao.row(1)!!.json)
            assertTrue(restored.dao.commandHistory().isEmpty())
        } finally {
            migrated.close()
            context.deleteDatabase(name)
        }
    }

    @Test
    fun remoteStopFlushesResultBeforeTheSendingLifetimeEnds() = runBlocking {
        val stop = ins("tracking_stop", 1, payload = emptyMap())
        instructions = listOf(stop)
        poll()
        val row = repository.dao.command(stop["id"] as String)!!
        assertEquals("applied", row.state)
        assertEquals(1, trackingCalls)
        assertTrue("Stop result must reconcile without another scheduler iteration", row.confirmed)
        assertTrue(row.confirmedAt > 0)
    }

    @Test
    fun sharedAuthenticationVector() {
        val vector =
            Protocol.parse(
                javaClass.classLoader!!
                    .getResource("control-v1/authentication-vector.json")!!
                    .readText()
            )
        assertEquals(
            vector["mac"].asString,
            ControlCrypto.mac(
                vector["test_only_key"].asString,
                vector["direction"].asString,
                vector["device"].asString,
                vector["enrollment"].asString,
                vector["data"].asString,
            ),
        )
    }

    @Test
    fun durableDuplicateOrderingExpiryBlockedAndLostCustody() = runBlocking {
        val command = ins()
        instructions = listOf(command)
        poll()
        assertEquals(1, adaptiveCount)
        val id = command["id"] as String
        assertEquals("applied", repository.dao.command(id)!!.state)
        poll()
        assertEquals(1, adaptiveCount)
        assertTrue(repository.dao.command(id)!!.confirmed)
        assertTrue(repository.dao.command(id)!!.events.contains("Duplicate ignored"))
        instructions = listOf(ins(order = 3))
        poll()
        assertEquals(2, adaptiveCount)
        val stale = ins(order = 2)
        instructions = listOf(stale)
        poll()
        assertEquals("superseded", repository.dao.command(stale["id"] as String)!!.state)
        assertEquals(2, adaptiveCount)
        val expired = ins(order = 4, expires = clock.now)
        instructions = listOf(expired)
        poll()
        assertEquals("expired", repository.dao.command(expired["id"] as String)!!.state)
        val unsupported = ins(order = 5, version = 2)
        instructions = listOf(unsupported)
        poll()
        assertEquals("unsupported", repository.dao.command(unsupported["id"] as String)!!.state)
        val cancelled = ins(order = 6, disposition = "cancel_requested_unknown")
        instructions = listOf(cancelled)
        poll()
        assertEquals("cancelled", repository.dao.command(cancelled["id"] as String)!!.state)
        val blocked = ins("tracking_start", 7, payload = emptyMap())
        instructions = listOf(blocked)
        poll()
        assertEquals("blocked", repository.dao.command(blocked["id"] as String)!!.state)
        failAdaptive = true
        val failed = ins(order = 8)
        instructions = listOf(failed)
        poll()
        assertEquals("failed", repository.dao.command(failed["id"] as String)!!.state)
        assertTrue(repository.dao.commandHistory().all { it.events.contains("Received durably") })
    }

    @Test
    fun authenticatedWrongTargetAndInvalidPayloadAreDenied() = runBlocking {
        val wrong = ins().toMutableMap().apply { this["authority"] = Protocol.newId() }
        instructions = listOf(wrong)
        poll()
        assertEquals(0, adaptiveCount)
        assertTrue(
            repository.dao.commandHistory().any { it.reason == "invalid_authority_or_target" }
        )
        val invalid = ins(order = 2, payload = mapOf("enabled" to "not boolean"))
        instructions = listOf(invalid)
        poll()
        assertEquals("rejected", repository.dao.command(invalid["id"] as String)!!.state)
        assertFalse(repository.dao.command(invalid["id"] as String)!!.attempted)
        assertEquals(0, adaptiveCount)
    }

    @Test
    fun forgedCommandAndResponseReplayHaveZeroEffectsAndSanitizedAudit() = runBlocking {
        instructions = listOf(ins())
        forged = true
        poll()
        assertEquals(0, adaptiveCount)
        assertTrue(repository.dao.commandHistory().all { !it.trusted && it.state == "rejected" })
        forged = false
        poll()
        assertEquals(1, adaptiveCount)
        instructions = listOf(ins(order = 2))
        replay = true
        poll()
        assertEquals(1, adaptiveCount)
        val directory = java.nio.file.Files.createTempDirectory("control-diagnostics").toFile()
        try {
            val output = java.io.ByteArrayOutputStream()
            DiagnosticJournal(directory)
                .export(
                    output,
                    DiagnosticBuild("test", 1, 28, "source"),
                    commands = repository.dao.commandHistory(),
                )
            val contents =
                java.util.zip.ZipInputStream(output.toByteArray().inputStream()).use { zip ->
                    buildString {
                        while (true) {
                            val entry = zip.nextEntry ?: break
                            append(entry.name)
                            append(String(zip.readBytes()))
                        }
                    }
                }
            assertTrue(contents.contains("command-instructions.json"))
            assertTrue(contents.contains("rejected"))
            assertFalse(contents.contains(key.key))
            assertFalse(contents.contains(capturedRequest))
            assertFalse(contents.contains("gnss1:"))
        } finally {
            directory.deleteRecursively()
        }
    }

    @Test
    fun firstContactCannotCaptureAuthorityOrReportingSettings() = runBlocking {
        val context: Context = ApplicationProvider.getApplicationContext()
        val fresh = Room.inMemoryDatabaseBuilder(context, TrackingDatabase::class.java).build()
        try {
            val phone = Repository(fresh, clock)
            assertTrue(phone.state().controlRequired)
            val row = phone.snapshot(clock.now, null, Health())
            phone.accept(
                row,
                Receipt(
                    phone.state().deviceId,
                    row.messageId,
                    row.sequence,
                    utc(clock.now),
                    RemoteConfig(Protocol.newId(), 1, 5),
                    null,
                ),
                0,
            )
            assertNull(phone.state().authority)
            assertEquals(0L, phone.state().version)
            assertEquals(10, phone.state().config().effective_reporting_interval_s)
            assertNotNull(phone.dao.row(row.sequence)!!.deliveredAt)
        } finally {
            fresh.close()
        }
    }

    @Test
    fun secureEnrollmentCannotDowngradeViaLegacyAckOrLocalDisable() = runBlocking {
        val row = repository.snapshot(clock.now, null, Health())
        val msg = Protocol.decodeMessage(row.json)
        val ack =
            """{"protocol_version":1,"device_id":"${key.device}","message_id":"${row.messageId}","sequence":${row.sequence},"result":"stored","received_at":"${utc(clock.now)}","config":{"authority_id":"${key.authority}","version":999,"reporting_interval_override_s":5}}"""
        repository.accept(row, Protocol.receipt(ack, msg), repository.state().endpointGeneration)
        assertEquals(10, repository.state().config().effective_reporting_interval_s)
        assertEquals(0L, repository.state().version)
        repository.edit { it.copy(controlAuthority = null, controlEnrollment = null) }
        assertTrue(repository.state().controlRequired)
    }

    @Test
    fun receivedWithoutAttemptResumesOnceEvenAfterReceiptCustody() = runBlocking {
        val command = ins("sync", 1, payload = emptyMap(), disposition = "received")
        val id = command["id"] as String
        repository.dao.insertCommand(
            CommandRecord(
                id,
                key.authority,
                key.device,
                key.enrollment,
                "sync",
                1,
                clock.now,
                confirmed = true,
            )
        )
        instructions = listOf(command)
        poll()
        assertEquals(1, syncCount)
        assertTrue(repository.dao.command(id)!!.attempted)
        assertEquals("sync_started", repository.dao.command(id)!!.state)
        assertFalse(repository.dao.command(id)!!.confirmed)
        poll()
        assertEquals(1, syncCount)
    }

    @Test
    fun interruptedAttemptRemainsUnknownAndDoesNotRepeatEffect() = runBlocking {
        val command = ins("sync", 1, payload = emptyMap())
        val id = command["id"] as String
        repository.dao.insertCommand(
            CommandRecord(
                id,
                key.authority,
                key.device,
                key.enrollment,
                "sync",
                1,
                clock.now,
                attempted = true,
            )
        )
        instructions = listOf(command)
        poll()
        assertEquals(0, syncCount)
        assertEquals("unknown", repository.dao.command(id)!!.state)
    }

    // #87 SOS acknowledgement notice (operation version 1).
    private fun sosAck(event: String, order: Long, at: String = "2026-10-06T12:01:00.000Z") =
        ins(
            SosAcknowledgement.OPERATION,
            order,
            expires = clock.now + 30L * 24 * 3600 * 1000,
            payload = mapOf("event_id" to event, "acknowledged_at" to at),
        )

    @Test
    fun sosAcknowledgementNoticeAppliesWithoutEffectsAndDedupes() = runBlocking {
        val sos =
            repository.saveSos(Protocol.newId(), clock.now, clock.now, null, Health()).row
        // Control exchange waits while an SOS is pending; Command received this one.
        repository.dao.updateRow(sos.copy(deliveredAt = "2026-10-06T12:00:01.000Z"))
        val before = repository.dao.sosHistory()
        val command = sosAck(sos.messageId, 7)
        instructions = listOf(command)
        poll()
        val row = repository.dao.command(command["id"] as String)!!
        assertEquals("applied", row.state)
        assertTrue(row.attempted)
        assertEquals("Operator acknowledgement recorded on this phone", row.reason)
        assertEquals("Operator acknowledged at 2026-10-06T12:01:00.000Z", row.effective)
        assertEquals(
            "event_id=${sos.messageId}; acknowledged_at=2026-10-06T12:01:00.000Z",
            row.requested,
        )
        assertEquals(
            mapOf(sos.messageId to "2026-10-06T12:01:00.000Z"),
            SosAcknowledgement.byEvent(repository.dao.commandHistory()),
        )
        // No effect: SOS outbox rows, delivery state and other controls are untouched.
        assertEquals(before, repository.dao.sosHistory())
        assertEquals(0, syncCount + adaptiveCount + trackingCalls + alertAttempts)
        // Duplicate delivery of the same instruction never repeats or rewrites it.
        poll()
        poll()
        val again = repository.dao.command(command["id"] as String)!!
        assertEquals(row.copy(confirmed = again.confirmed, confirmedAt = again.confirmedAt, events = again.events), again)
        assertTrue(again.confirmed)
    }

    @Test
    fun forgedOrMisaddressedSosAcknowledgementIsNeverShownAsAcknowledged() = runBlocking {
        val sos =
            repository.saveSos(Protocol.newId(), clock.now, clock.now, null, Health()).row
        repository.dao.updateRow(sos.copy(deliveredAt = "2026-10-06T12:00:01.000Z"))
        // Unauthenticated response (bad MAC): rejected, untrusted, no acknowledgement.
        instructions = listOf(sosAck(sos.messageId, 2))
        forged = true
        poll()
        forged = false
        assertTrue(repository.dao.commandHistory().none { it.trusted })
        assertTrue(SosAcknowledgement.byEvent(repository.dao.commandHistory()).isEmpty())
        // Authenticated but addressed to another phone: rejected before execution.
        instructions = listOf(sosAck(sos.messageId, 3) + ("device" to Protocol.newId()))
        poll()
        assertTrue(SosAcknowledgement.byEvent(repository.dao.commandHistory()).isEmpty())
        // The genuine notice for this phone and event is applied.
        instructions = listOf(sosAck(sos.messageId, 4))
        poll()
        assertEquals(
            setOf(sos.messageId),
            SosAcknowledgement.byEvent(repository.dao.commandHistory()).keys,
        )
    }

    @Test
    fun sosAcknowledgementForUnknownEventIsStillRecorded() = runBlocking {
        val event = Protocol.newId()
        val command = sosAck(event, 3)
        instructions = listOf(command)
        poll()
        val row = repository.dao.command(command["id"] as String)!!
        assertEquals("applied", row.state)
        assertEquals("Operator acknowledgement recorded; event not on this phone", row.reason)
        assertEquals(listOf(row.id), repository.dao.observeSosAcknowledgements().first().map { it.id })
    }

    @Test
    fun sosAcknowledgementsForDifferentEventsAreNeverSuperseded() = runBlocking {
        val newer = sosAck(Protocol.newId(), 9)
        val older = sosAck(Protocol.newId(), 4)
        instructions = listOf(newer)
        poll()
        instructions = listOf(older)
        poll()
        assertEquals("applied", repository.dao.command(newer["id"] as String)!!.state)
        assertEquals("applied", repository.dao.command(older["id"] as String)!!.state)
        // A stale notice for the same event is superseded, but the event stays acknowledged.
        val event = (newer["payload"] as Map<*, *>)["event_id"] as String
        val stale = sosAck(event, 2)
        instructions = listOf(stale)
        poll()
        assertEquals("superseded", repository.dao.command(stale["id"] as String)!!.state)
        assertEquals(2, SosAcknowledgement.byEvent(repository.dao.commandHistory()).size)
    }

    @Test
    fun invalidSosAcknowledgementPayloadsAreRejectedWithoutRecording() = runBlocking {
        val fixture =
            Protocol.parse(
                javaClass.classLoader!!.getResource("control-v1/sos-acknowledged.json")!!.readText()
            )
        var order = 1L
        for ((name, payload) in fixture["invalid"].asJsonObject.entrySet()) {
            val command =
                ins(
                    SosAcknowledgement.OPERATION,
                    order++,
                    payload = gson.fromJson(payload, Map::class.java) as Map<String, Any?>,
                )
            instructions = listOf(command)
            poll()
            val row = repository.dao.command(command["id"] as String)!!
            assertEquals(name, "rejected", row.state)
            assertFalse(name, row.attempted)
        }
        assertTrue(SosAcknowledgement.byEvent(repository.dao.commandHistory()).isEmpty())
    }

    @Test
    fun sharedSosAcknowledgementFixtures() {
        val fixture =
            Protocol.parse(
                javaClass.classLoader!!.getResource("control-v1/sos-acknowledged.json")!!.readText()
            )
        val valid = SosAcknowledgement.parse(fixture["valid"].asJsonObject)
        assertEquals("55555555-5555-4555-8555-555555555555", valid.eventId)
        assertEquals("2026-10-06T12:01:00.000Z", valid.acknowledgedAt)
        val invalid = fixture["invalid"].asJsonObject.entrySet()
        assertTrue(invalid.size >= 5)
        for ((name, payload) in invalid)
            assertTrue(name, runCatching { SosAcknowledgement.parse(payload.asJsonObject) }.isFailure)
        val result = fixture["applied_result"].asJsonObject
        assertEquals("applied", result["state"].asString)
        assertTrue(result["attempted"].asBoolean)
    }

    @Test
    fun appliedSosAcknowledgementSurvivesHistoryPruning() = runBlocking {
        val command = sosAck(Protocol.newId(), 1)
        instructions = listOf(command)
        poll()
        poll()
        assertTrue(repository.dao.command(command["id"] as String)!!.confirmed)
        for (i in 0 until 600)
            repository.dao.insertCommand(
                CommandRecord(
                    Protocol.newId(),
                    key.authority,
                    key.device,
                    key.enrollment,
                    "sync",
                    100L + i,
                    clock.now + 1 + i,
                    state = "applied",
                    attempted = true,
                    confirmed = true,
                )
            )
        repository.dao.pruneCommands()
        assertNotNull(repository.dao.command(command["id"] as String))
        assertEquals(1, repository.dao.observeSosAcknowledgements().first().size)
    }

    @Test
    fun sosAcknowledgementStepWordingNeverImpliesUnprovenAcknowledgement() {
        val at = "2026-10-06T12:01:00.000Z"
        val acked = SosAcknowledgement.step(true, at, enrolled = true)
        assertEquals(SosAcknowledgement.Step.ACKNOWLEDGED, acked)
        assertEquals("6 Oct · 12:01 UTC · confirmed by Command", SosAcknowledgement.stepDetail(acked, at))
        assertEquals("SOS acknowledged by an operator", SosAcknowledgement.dockStatus(acked))
        val waiting = SosAcknowledgement.step(true, null, enrolled = true)
        assertEquals(
            "Not yet — Command has not reported an operator acknowledgement",
            SosAcknowledgement.stepDetail(waiting, null),
        )
        assertEquals("SOS received · awaiting operator ACK", SosAcknowledgement.dockStatus(waiting))
        val unenrolled = SosAcknowledgement.step(true, null, enrolled = false)
        assertEquals(
            "Not shown on this phone — enroll this phone in Command access to receive it",
            SosAcknowledgement.stepDetail(unenrolled, null),
        )
        assertEquals("SOS received · ACK not shown on phone", SosAcknowledgement.dockStatus(unenrolled))
        assertEquals(
            "Waiting until Command receives the SOS",
            SosAcknowledgement.stepDetail(SosAcknowledgement.step(false, null, true), null),
        )
        // Untrusted or non-applied notices are never proof.
        val row =
            CommandRecord(
                Protocol.newId(), "a", "d", "e", SosAcknowledgement.OPERATION, 1, 1,
                state = "received",
                requested = "event_id=${Protocol.newId()}; acknowledged_at=$at",
            )
        assertTrue(SosAcknowledgement.byEvent(listOf(row, row.copy(state = "applied", trusted = false))).isEmpty())
        assertEquals(1, SosAcknowledgement.byEvent(listOf(row.copy(state = "applied"))).size)
    }
}
