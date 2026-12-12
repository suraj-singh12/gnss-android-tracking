package org.gnss.tracking

import com.google.gson.Gson
import com.google.gson.JsonObject
import java.nio.ByteBuffer
import java.util.Base64
import java.util.Locale
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.TimeoutCancellationException

internal object PairingNative {
    init {
        val host = System.getProperty("gnss.pairing.test.library")
        if (host != null && System.getProperty("java.vm.name") != "Dalvik") {
            System.load(host)
        } else {
            System.loadLibrary("gnss_pairing")
        }
    }

    external fun begin(authority: ByteArray, session: ByteArray, code: ByteArray): ByteArray?
    external fun finish(handle: Long, response: ByteArray): ByteArray?
    external fun abort(handle: Long)
    external fun crypt(
        seal: Boolean, key: ByteArray, authority: ByteArray, session: ByteArray,
        device: ByteArray, generation: ByteArray, label: ByteArray, data: ByteArray,
    ): ByteArray?
}

internal data class PendingPairing(
    val credential: ControlCredential,
    val session: String,
    val endpoint: String,
    val previousGeneration: Long,
)

internal data class PairingReview(
    val pending: PendingPairing,
    val command: String,
)

internal class PairingProblem(message: String) : Exception(message)

internal class PairingClient(
    private val transport: suspend (endpoint: String, path: String, json: String?) -> Response,
) {
    companion object {
        fun validCode(value: String): Boolean {
            val code = value.trim().uppercase(Locale.ROOT)
            return code.length == 8 && code.all { it in "23456789ABCDEFGHJKMNPQRSTUVWXYZ" }
        }
    }

    private val gson = Gson()
    private val base64 = Base64.getEncoder()
    private val decoder = Base64.getDecoder()

    private fun encode(bytes: ByteArray) = base64.encodeToString(bytes)
    private fun get(obj: JsonObject, name: String) = obj.get(name)?.asString.orEmpty()
    private fun json(vararg fields: Pair<String, String>): String =
        JsonObject().apply { fields.forEach { (key, value) -> addProperty(key, value) } }.toString()

    private fun blob(obj: JsonObject, name: String): ByteArray =
        runCatching { decoder.decode(get(obj, name)) }.getOrElse { throw failed() }

    private fun failed() = PairingProblem("Pairing could not be verified. Check the code and Command address.")

    private suspend fun request(endpoint: String, suffix: String, payload: String? = null): Response =
        transport(endpoint, "/api/v1/pair$suffix", payload)

    private fun parse(response: Response): JsonObject {
        if (response.code == 429) throw PairingProblem("Too many attempts. Wait a minute and try again.")
        if (response.code == 409) throw PairingProblem("Pairing is unavailable or expired. Create a new code in Command.")
        if (response.code != 200 || !response.json) throw failed()
        return runCatching { gson.fromJson(response.body, JsonObject::class.java) }.getOrNull()
            ?: throw failed()
    }

    private fun transform(
        seal: Boolean, key: ByteArray, authority: String, session: String,
        label: String, data: ByteArray, device: String = "", generation: String = "",
    ): ByteArray = PairingNative.crypt(
        seal, key, authority.toByteArray(), session.toByteArray(), device.toByteArray(),
        generation.toByteArray(), label.toByteArray(), data,
    ) ?: throw failed()

    suspend fun begin(state: Installation, code: String, waitingForCommand: () -> Unit): PairingReview {
        val normalized = code.trim().uppercase(Locale.ROOT)
        if (!validCode(normalized)) {
            throw PairingProblem("Enter the eight characters shown in Command.")
        }
        if (state.endpoint.isBlank()) throw PairingProblem("Set the Command address in Party & Command first.")
        val discover = request(state.endpoint, "")
        if (discover.code == 404) throw PairingProblem("This Command version does not support pairing codes.")
        val offer = parse(discover)
        val authority = get(offer, "authority")
        val session = get(offer, "session")
        if (!ControlCrypto.uuid(authority) || !ControlCrypto.uuid(session)) throw failed()
        val secret = normalized.toByteArray()
        val start = try {
            PairingNative.begin(authority.toByteArray(), session.toByteArray(), secret) ?: throw failed()
        } finally {
            secret.fill(0)
        }
        if (start.size != 104) throw failed()
        val handle = ByteBuffer.wrap(start).long
        val finish = try {
            val hello = parse(request(state.endpoint, "/hello", json(
                "session" to session, "data" to encode(start.copyOfRange(8, start.size)),
            )))
            val attempt = get(hello, "attempt")
            if (get(hello, "session") != session || !ControlCrypto.uuid(attempt)) throw failed()
            attempt to (PairingNative.finish(handle, blob(hello, "data")) ?: throw failed())
        } finally {
            PairingNative.abort(handle)
        }
        val (attempt, material) = finish
        if (material.size != 128) throw failed()
        val key = material.copyOfRange(64, 128)
        try {
            val claim = json("device" to state.deviceId, "phone" to state.partyName.ifBlank { state.partyId })
            val claimProof = transform(true, key, authority, session, "phone/1/claim", claim.toByteArray())
            val claimed = request(state.endpoint, "/claim", json(
                "session" to session, "attempt" to attempt, "data" to encode(material.copyOfRange(0, 64)),
                "proof" to encode(claimProof),
            ))
            if (claimed.code != 202) {
                parse(claimed)
                throw failed()
            }
            waitingForCommand()
            val packet = try {
                withTimeout(120_000L) {
                    var waiting = request(state.endpoint, "/grant?attempt=$attempt")
                    while (waiting.code == 202) {
                        delay(750)
                        waiting = request(state.endpoint, "/grant?attempt=$attempt")
                    }
                    blob(parse(waiting), "data")
                }
            } catch (_: TimeoutCancellationException) {
                throw PairingProblem("The review expired. Create a new code in Command.")
            }
            val cleartext = transform(false, key, authority, session, "command/1/grant", packet)
            try {
                val grant = gson.fromJson(String(cleartext, Charsets.UTF_8), JsonObject::class.java)
                    ?: throw failed()
                val generation = get(grant, "generation")
                val controlKey = get(grant, "key")
                if (get(grant, "session") != session || get(grant, "authority") != authority ||
                    get(grant, "device") != state.deviceId || !ControlCrypto.uuid(generation) ||
                    !controlKey.matches(Regex("[0-9a-f]{64}"))
                ) throw failed()
                return PairingReview(
                    PendingPairing(ControlCredential(authority, state.deviceId, generation, controlKey),
                        session, state.endpoint, state.endpointGeneration),
                    get(grant, "command").ifBlank { "Command" },
                )
            } finally {
                cleartext.fill(0)
            }
        } finally {
            material.fill(0)
            key.fill(0)
        }
    }

    suspend fun commit(pending: PendingPairing) {
        val credential = pending.credential
        val key = ByteArray(32) { credential.key.substring(it * 2, it * 2 + 2).toInt(16).toByte() }
        try {
            val proof = transform(true, key, credential.authority, pending.session,
                "phone/2/commit", "authorize".toByteArray(), credential.device, credential.enrollment)
            val reply = parse(request(pending.endpoint, "/commit", json(
                "session" to pending.session, "device" to credential.device,
                "generation" to credential.enrollment, "proof" to encode(proof),
            )))
            val receipt = transform(false, key, credential.authority, pending.session, "command/2/receipt",
                blob(reply, "data"), credential.device, credential.enrollment)
            if (!receipt.contentEquals("committed".toByteArray())) throw failed()
        } finally {
            key.fill(0)
        }
    }
}
