package org.gnss.tracking

// Presentation only: preserve the canonical outcome/reason alongside its explanation.
internal fun commandOutcomeExplanation(state: String): String =
    when (state) {
        "received" -> "Received durably; execution is pending or unconfirmed."
        "applied" -> "The recorded setting or operation was applied."
        "rejected" -> "Not applied. Review the recorded reason and requested values."
        "blocked" -> "Could not execute. Review permissions, foreground readiness and the reason."
        "expired" -> "Validity ended; this outcome does not prove an earlier output was observed."
        "duplicate" -> "Already recorded; duplicate receipt does not prove a second execution."
        "output_attempted" ->
            "Notification/sound/vibration output attempted; hearing, feeling and human acknowledgement are unconfirmed."
        "alert_blocked" ->
            "Android blocked output; check notification permission and alert channel settings. No human acknowledgement is implied."
        "recipient_acknowledged" ->
            "A local recipient acknowledgement was recorded; Command result custody is separate."
        "cancel_pending" -> "Cancellation requested; stopping output is not yet confirmed."
        "cancelled" -> "Cancellation recorded; review stages for confirmed stopping of output."
        "unknown" -> "The actual effect is unconfirmed. Do not assume success or repeat execution."
        else -> "Review the canonical reason and stages; no additional outcome is inferred."
    }

internal fun commandInstructionDetails(row: CommandRecord): String = buildString {
    appendLine("${if (row.trusted) "Instruction ID" else "Security event ID"}: ${row.id}")
    appendLine("Type: ${row.operation} · outcome: ${row.state}")
    appendLine("${if (row.trusted) "Authorized" else "Unverified"} Command ID: ${row.authority}")
    appendLine("Phone: ${row.device}")
    appendLine("Received: ${utc(row.received)}")
    appendLine(
        "Verification: ${if (row.trusted) "Authenticated" else "Failed or unverified; see reason"}"
    )
    appendLine(
        "Execution: ${if (row.attempted) "Attempt recorded" else "No execution attempt recorded"}"
    )
    appendLine("Reason: ${row.reason}")
    if (row.localOutputStopRequestedAt > 0)
        appendLine("Local output stop requested: ${utc(row.localOutputStopRequestedAt)}")
    if (row.localOutputStoppedAt > 0)
        appendLine(
            "Local output stopped: ${utc(row.localOutputStoppedAt)} · recipient ACK is separate"
        )
    commandReasonExplanation(row.reason)?.let { appendLine(it) }
    appendLine(commandOutcomeExplanation(row.state))
    appendLine("Created: ${row.created.takeIf { it > 0 }?.let(::utc) ?: "Unknown"}")
    appendLine("Expires: ${row.expires.takeIf { it > 0 }?.let(::utc) ?: "Unknown"}")
    appendLine("Attempt: ${row.attemptedAt.takeIf { it > 0 }?.let(::utc) ?: "Unconfirmed"}")
    appendLine("Result: ${row.completedAt.takeIf { it > 0 }?.let(::utc) ?: "Pending or unknown"}")
    appendLine("Requested: ${row.requested.ifEmpty { "Unknown" }}")
    appendLine("Effective: ${row.effective.ifEmpty { "Unconfirmed" }}")
    appendLine(
        "Result delivery: ${if (row.confirmed) "Authenticated custody confirmed" else "Pending or unknown delivery"}"
    )
    appendLine("Custody: ${row.confirmedAt.takeIf { it > 0 }?.let(::utc) ?: "Unconfirmed"}")
    appendLine(
        "Result revision: ${row.revision} · protocol: ${row.version} · priority: ${row.priority}"
    )
    append(row.events)
}

/** Latest retained authenticated instruction/result time for the current binding. */
internal fun lastAuthenticatedEvidence(state: Installation?, rows: List<CommandRecord>): Long? =
    rows
        .asSequence()
        .filter {
            it.trusted &&
                state != null &&
                it.enrollment == state.controlEnrollment &&
                it.authority == state.controlAuthority
        }
        .maxOfOrNull { maxOf(it.received, it.confirmedAt) }

/** Retained security rejections of one canonical reason code; [records] newest first. */
internal data class RejectionGroup(val reason: String, val records: List<CommandRecord>) {
    val latest: CommandRecord get() = records.first()
}

/**
 * Security rejections retained for the current enrollment, grouped by canonical reason and
 * ordered by their latest record. Presentation only: the same rows the trust summary reads.
 */
internal fun securityRejections(state: Installation?, rows: List<CommandRecord>): List<RejectionGroup> =
    rows
        .filter { !it.trusted && it.enrollment == state?.controlEnrollment }
        .sortedByDescending { it.received }
        .groupBy { it.reason }
        .map { (reason, records) -> RejectionGroup(reason, records) }

/** Plain-language title for a canonical rejection reason; the code itself stays visible. */
internal fun commandReasonTitle(reason: String): String =
    when (reason) {
        "invalid_signature" -> "Signature not verified"
        "authority_or_freshness_mismatch" -> "Command identity or clock mismatch"
        "invalid_authority_or_target" -> "Wrong Command, phone or enrollment"
        "command_storage_pressure" -> "Too many unresolved instructions"
        "malformed_instruction_metadata",
        "invalid_instruction_metadata",
        "invalid_or_untrusted_control_response" -> "Unsupported or unverifiable response"
        else -> commandStateLabel(reason)
    }

internal fun commandTrustDescription(
    state: Installation?,
    rows: List<CommandRecord>,
    availability: String,
    contact: AuthenticatedContact? = null,
): String {
    val lastEvidence = lastAuthenticatedEvidence(state, rows)
    val lastResponse =
        state?.let { st ->
            contact?.takeIf { it.matches(st) }?.receivedUtc
                ?: st.controlLastSuccess?.takeIf {
                    st.controlLastGeneration == st.endpointGeneration
                }
        }
    return buildString {
        appendLine(
            if (state == null) "Enrollment unknown · loading local storage"
            else if (state.controlEnrollment == null) "Unenrolled · remote instructions unavailable"
            else "Authority bound: ${state.controlAuthority}"
        )
        appendLine("Saved endpoint: ${state?.endpoint?.ifEmpty { "Not configured" } ?: "Unknown"}")
        appendLine(availability)
        rows
            .firstOrNull { !it.trusted && it.enrollment == state?.controlEnrollment }
            ?.let {
                appendLine(
                    "Last security rejection (${utc(it.received)}): ${it.reason} · ${commandReasonExplanation(it.reason) ?: "Review Command Instructions"}"
                )
            }
        appendLine(
            "Last verified response: ${lastResponse?.let(::utc) ?: "Unknown; current connection is unconfirmed"}"
        )
        append(
            "Last retained authenticated instruction/result evidence: ${lastEvidence?.let(::utc) ?: "None"}. Empty authenticated polls update response evidence, not the instruction journal. Wi-Fi and message ACK do not establish remote-control trust."
        )
    }
}

internal fun reportingPolicyDescription(state: Installation, rows: List<CommandRecord>): String {
    val requested =
        rows.firstOrNull {
            it.trusted && it.operation == "reporting" && it.enrollment == state.controlEnrollment
        }
    return buildString {
        appendLine("Configured local: ${state.localInterval} s")
        appendLine(
            "Command-requested: ${requested?.let { "${it.requested} · ${it.state} · ${it.reason}" } ?: "Unknown / no retained instruction for this enrollment"}"
        )
        appendLine("Active Command override: ${state.overrideSeconds?.let { "$it s" } ?: "None"}")
        appendLine(
            "Actually applied: ${state.config().effective_reporting_interval_s} s · revision ${state.version}"
        )
        append(
            state.configError
                ?: "Local Save does not prove Command requested or applied a change. Inspect Command Instructions for pending/rejected requests."
        )
    }
}

internal fun commandReasonExplanation(reason: String): String? =
    when (reason) {
        "invalid_signature" ->
            "Verification failed. Verify the enrolled Command and private provisioning; do not trust this response."
        "authority_or_freshness_mismatch" ->
            "Command identity, response correlation or clock freshness did not match. Verify Command identity and clocks."
        "invalid_authority_or_target" ->
            "Instruction authority, phone identity or enrollment did not match this installation."
        "command_storage_pressure" ->
            "Too many unresolved instructions. Restore authenticated result delivery before receiving more."
        "malformed_instruction_metadata",
        "invalid_instruction_metadata",
        "invalid_or_untrusted_control_response" ->
            "The response could not be verified as a supported instruction. Check Command compatibility and enrollment."
        else -> null
    }

internal fun commandTypeLabel(operation: String): String =
    when (operation) {
        "reporting" -> "Reporting interval"
        "adaptive" -> "GNSS policy"
        "tracking_start" -> "Start tracking"
        "tracking_stop" -> "Stop tracking"
        "sync" -> "Sync history"
        "alert" -> "Phone alert"
        "security_denied" -> "Security event"
        else -> operation.replace('_', ' ')
    }

internal fun commandStateLabel(state: String): String =
    state.replace('_', ' ').replaceFirstChar { it.uppercase() }

internal fun shortCommandTime(at: Long): String =
    java.time.format.DateTimeFormatter.ofPattern("d MMM · HH:mm 'UTC'", java.util.Locale.ROOT)
        .withZone(java.time.ZoneOffset.UTC)
        .format(java.time.Instant.ofEpochMilli(at))

internal fun shortUtcTime(at: String): String =
    runCatching { shortCommandTime(java.time.Instant.parse(at).toEpochMilli()) }
        .getOrDefault("Unknown")

internal fun reportingRequestSummary(state: Installation, rows: List<CommandRecord>): String {
    val row =
        rows.firstOrNull {
            it.trusted && it.operation == "reporting" && it.enrollment == state.controlEnrollment
        } ?: return "Unknown"
    val request =
        runCatching {
                val value = Protocol.parse(row.requested)["seconds"]
                if (value == null) "Unknown"
                else if (value.isJsonNull) "Local interval" else "${value.asInt} s"
            }
            .getOrDefault("Unknown")
    return "$request · ${commandStateLabel(row.state)}"
}

internal fun commandContactLabel(
    state: Installation?,
    contact: AuthenticatedContact?,
    elapsed: Long,
): String =
    when {
        state == null -> "Loading…"
        state.controlDisabled -> "Disabled on this phone"
        state.controlEnrollment == null -> "Not enrolled"
        contact?.takeIf { it.matches(state) }?.failure == ContactFailure.AUTHENTICATION ->
            "Authentication failed"
        contact?.fresh(state, elapsed) == true -> "Contact verified"
        contact?.takeIf { it.matches(state) }?.failure != null ||
            contact?.takeIf { it.matches(state) }?.receivedUtc != null ||
            (state.controlLastGeneration == state.endpointGeneration &&
                state.controlLastSuccess != null) -> "Contact unavailable"
        else -> "Credential enrolled"
    }
