package org.gnss.tracking

import com.google.gson.JsonObject

/**
 * Issue #87: Command's authenticated notice that an operator acknowledged an SOS.
 *
 * Command stays the acknowledgement authority. The phone only records and displays
 * the notice. A transport ACK ("Received by Command") is never an operator
 * acknowledgement, and an applied notice proves that Command recorded a human
 * acknowledgement, not that anyone on this phone read it.
 */
object SosAcknowledgement {
    const val OPERATION = "sos_acknowledged"

    data class Notice(val eventId: String, val acknowledgedAt: String)

    /** Operation version 1 payload: exactly `{event_id, acknowledged_at}`. */
    fun parse(payload: JsonObject): Notice {
        require(payload.keySet() == setOf("event_id", "acknowledged_at"))
        val event = Protocol.str(payload, "event_id")
        require(Protocol.isUuid(event))
        return Notice(event, Protocol.stamp(payload, "acknowledged_at"))
    }

    /** Stored in [CommandRecord.requested]; the raw payload is never journaled. */
    fun requested(notice: Notice) =
        "event_id=${notice.eventId}; acknowledged_at=${notice.acknowledgedAt}"

    private val requestedPattern =
        Regex("event_id=([0-9a-f-]{36}); acknowledged_at=([0-9T:.\\-]+Z)")

    fun fromRecord(row: CommandRecord): Notice? {
        if (!row.trusted || row.operation != OPERATION || row.state != "applied") return null
        val match = requestedPattern.matchEntire(row.requested) ?: return null
        return Notice(match.groupValues[1], match.groupValues[2])
    }

    /** Event ID → earliest proven operator acknowledgement time. */
    fun byEvent(rows: List<CommandRecord>): Map<String, String> =
        rows.mapNotNull(::fromRecord)
            .groupBy { it.eventId }
            .mapValues { (_, notices) -> notices.minOf { it.acknowledgedAt } }

    /**
     * The incident the Tracking banner keeps showing: the newest SOS without a durably
     * applied operator acknowledgement for that exact event. Send, sync and Command
     * receipt never resolve it. A phone that cannot learn the acknowledgement (not
     * enrolled) keeps a received SOS only for [unlearnableWindowMillis].
     */
    fun unresolved(
        rows: List<Outbound>,
        acknowledgements: Map<String, String>,
        canLearnAck: Boolean,
        nowMillis: Long,
        unlearnableWindowMillis: Long,
    ): Outbound? =
        rows
            .filter {
                it.messageId !in acknowledgements &&
                    (it.deliveredAt == null ||
                        canLearnAck ||
                        nowMillis - it.capturedMillis < unlearnableWindowMillis)
            }
            .maxByOrNull { it.capturedMillis }

    enum class Step {
        ACKNOWLEDGED,
        AWAITING_RECEIPT,
        AWAITING_OPERATOR,
        NOT_ENROLLED,
    }

    fun step(delivered: Boolean, acknowledgedAt: String?, enrolled: Boolean): Step =
        when {
            acknowledgedAt != null -> Step.ACKNOWLEDGED
            !delivered -> Step.AWAITING_RECEIPT
            !enrolled -> Step.NOT_ENROLLED
            else -> Step.AWAITING_OPERATOR
        }

    /** Detail line for the "Acknowledged by an operator" SOS step. */
    fun stepDetail(step: Step, acknowledgedAt: String?): String =
        when (step) {
            Step.ACKNOWLEDGED -> "${shortUtcTime(acknowledgedAt!!)} · confirmed by Command"
            Step.AWAITING_RECEIPT -> "Waiting until Command receives the SOS"
            Step.NOT_ENROLLED ->
                "Not shown on this phone — enroll this phone in Command access to receive it"
            Step.AWAITING_OPERATOR ->
                "Not yet — Command has not reported an operator acknowledgement"
        }

    /**
     * One-line status under the SOS dock once every saved SOS was received. The phone
     * cannot know Command's current state, so "awaiting" never claims that nobody
     * acknowledged; it only says this phone has no proof yet.
     */
    fun dockStatus(step: Step) =
        when (step) {
            Step.ACKNOWLEDGED -> "SOS acknowledged by an operator"
            Step.NOT_ENROLLED -> "SOS received · ACK not shown on phone"
            else -> "SOS received · awaiting operator ACK"
        }

    /** Short value for compact rows (Diagnostics health row and SOS facts). */
    fun shortValue(step: Step, acknowledgedAt: String?): String =
        when (step) {
            Step.ACKNOWLEDGED -> shortUtcTime(acknowledgedAt!!)
            Step.AWAITING_RECEIPT,
            Step.AWAITING_OPERATOR -> "Not yet"
            Step.NOT_ENROLLED -> "Not available"
        }

    fun enrolled(state: Installation?) =
        state?.controlEnrollment != null && !state.controlDisabled
}
