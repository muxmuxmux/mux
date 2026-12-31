package io.most.app

import java.nio.charset.StandardCharsets
import java.security.AlgorithmParameters
import java.security.KeyFactory
import java.security.MessageDigest
import java.security.PublicKey
import java.security.SecureRandom
import java.security.Signature
import java.security.interfaces.ECPublicKey
import java.security.spec.ECGenParameterSpec
import java.security.spec.ECParameterSpec
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import kotlinx.serialization.Serializable

internal const val MANAGED_CUTOVER_PROTOCOL = "mux-cutover-v1"
internal const val MANAGED_CUTOVER_PREFIX = "MUX_CUTOVER_V1 "
internal const val MANAGED_CUTOVER_REQUEST_SECONDS = 45L
internal const val MANAGED_CUTOVER_COMMIT_SECONDS = 30L
internal const val MANAGED_CUTOVER_READBACK_SECONDS = 600L

internal val cutoverHexPattern = Regex("[0-9a-f]{64}")
private val cutoverDecimal = Regex("[1-9][0-9]{0,18}")
private val cutoverBase64 = Regex("[A-Za-z0-9_-]+")

internal enum class ManagedCutoverVerb(val wire: String) {
    Preflight("preflight"), Grant("grant"), Postflight("postflight"), Cancel("cancel"),
}

@Serializable
internal data class CutoverApk(val code: Long, val sha256: String)

@Serializable
internal data class CutoverTarget(val operation: String, val prior: CutoverApk, val candidate: CutoverApk)

internal data class CutoverRequest(
    val verb: ManagedCutoverVerb,
    val epoch: String,
    val enrollment: String,
    val target: CutoverTarget,
    val nonce: String,
    val issued: Long,
    private val payload: ByteArray,
    private val signature: ByteArray,
) {
    fun signedBy(key: PublicKey): Boolean = runCatching {
        Signature.getInstance("SHA256withECDSA").run {
            initVerify(key)
            update(payload)
            verify(signature)
        }
    }.getOrDefault(false)

    fun fresh(now: Long): Boolean = now > MANAGED_CUTOVER_REQUEST_SECONDS &&
        issued in (now - MANAGED_CUTOVER_REQUEST_SECONDS)..(now + 5)

    companion object {
        fun parse(payloadText: String, signatureText: String): CutoverRequest? {
            val payload = decodeCutoverBase64(payloadText, 768) ?: return null
            val signature = decodeCutoverBase64(signatureText, 110) ?: return null
            if (signature.size !in 64..80) return null
            if (payload.any { it.toInt() != 10 && it.toInt() !in 32..126 }) return null
            val fields = String(payload, StandardCharsets.US_ASCII).split('\n')
            if (fields.size != 12 || fields.last().isNotEmpty() || fields[0] != MANAGED_CUTOVER_PROTOCOL) return null
            val verb = ManagedCutoverVerb.entries.find { it.wire == fields[1] } ?: return null
            if (listOf(2, 3, 4, 5, 8, 10).any { !cutoverHexPattern.matches(fields[it]) }) return null
            val issued = decimal(fields[6]) ?: return null
            val prior = decimal(fields[7]) ?: return null
            val candidate = decimal(fields[9]) ?: return null
            if (candidate <= prior || fields[8] == fields[10]) return null
            val target = CutoverTarget(fields[4], CutoverApk(prior, fields[8]), CutoverApk(candidate, fields[10]))
            return CutoverRequest(verb, fields[2], fields[3], target, fields[5], issued, payload, signature)
        }

        private fun decimal(value: String): Long? = value.takeIf(cutoverDecimal::matches)?.toLongOrNull()
    }
}

internal fun decodeCutoverBase64(value: String, limit: Int): ByteArray? {
    if (value.length > limit || !cutoverBase64.matches(value)) return null
    val decoded = runCatching { Base64.getUrlDecoder().decode(value) }.getOrNull() ?: return null
    return decoded.takeIf { Base64.getUrlEncoder().withoutPadding().encodeToString(it) == value }
}

internal fun cutoverPublicKey(value: String): PublicKey? {
    val encoded = decodeCutoverBase64(value, 180) ?: return null
    return runCatching {
        val key = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(encoded)) as ECPublicKey
        val expected = AlgorithmParameters.getInstance("EC").run {
            init(ECGenParameterSpec("secp256r1"))
            getParameterSpec(ECParameterSpec::class.java)
        }
        val actual = key.params ?: return null
        key.takeIf {
            actual.curve == expected.curve && actual.generator == expected.generator &&
                actual.order == expected.order && actual.cofactor == expected.cofactor &&
                it.encoded.contentEquals(encoded)
        }
    }.getOrNull()
}

internal fun cutoverHex(bytes: ByteArray): String = bytes.joinToString("") { "%02x".format(it) }
internal fun cutoverFingerprint(key: PublicKey): String = cutoverHex(MessageDigest.getInstance("SHA-256").digest(key.encoded))
internal fun newCutoverNonce(): String = cutoverHex(ByteArray(32).also { SecureRandom().nextBytes(it) })

@Serializable
internal data class ManagedCutoverSample(
    val store: Int,
    val graph: Int,
    val unsettled: Int,
    val in_flight: Int,
    val configured: String,
    val connected_bridges: List<String>,
    val connected_mail: List<String>,
    val bridge_faults: List<String>,
    val startup_recovered: Boolean,
) {
    fun valid(): Boolean = store > 0 && graph > 0 && unsettled >= 0 && in_flight >= 0 &&
        cutoverHexPattern.matches(configured) && validTags(connected_bridges, 1) &&
        validTags(connected_mail, 1) && validTags(bridge_faults, 0)

    private fun validTags(tags: List<String>, minSize: Int): Boolean = tags.size in minSize..256 &&
        tags.all(cutoverHexPattern::matches) && tags.distinct().size == tags.size

    fun preserves(prior: ManagedCutoverSample): Boolean =
        store == prior.store && graph == prior.graph && configured == prior.configured &&
            connected_bridges.containsAll(prior.connected_bridges) && connected_mail.containsAll(prior.connected_mail) &&
            prior.bridge_faults.containsAll(bridge_faults)
}

/** Bounded replay state for a single live service epoch. Access is serialized by the endpoint. */
internal class CutoverNonces(private val capacity: Int = 64) {
    private val used = mutableMapOf<String, Long>()

    fun available(nonce: String, now: Long): Boolean {
        used.entries.removeAll { (_, issued) -> issued < now - MANAGED_CUTOVER_REQUEST_SECONDS }
        return nonce !in used && used.size < capacity
    }

    fun claim(request: CutoverRequest, now: Long): Boolean {
        if (!request.fresh(now) || !available(request.nonce, now)) return false
        used[request.nonce] = request.issued
        return true
    }
}

@Serializable
internal data class CutoverReply(
    val status: String,
    val nonce: String,
    val reason: String? = null,
    val store: Int? = null,
    val graph: Int? = null,
    val connected_bridges: Int? = null,
    val connected_mail: Int? = null,
    val commit_before: Long? = null,
)

/** A read-only retry after transport loss. Never re-enters cutover or refreshes the receipt. */
internal class CutoverVerifiedReceipt(
    private val request: CutoverRequest,
    private val payload: String,
    private val signature: String,
    private val reply: CutoverReply,
) {
    init {
        require(request.verb == ManagedCutoverVerb.Postflight && reply.status == "verified" && reply.nonce == request.nonce)
    }

    fun fresh(now: Long): Boolean = request.fresh(now)

    fun replay(now: Long, epoch: String, owner: String, payload: String, signature: String): CutoverReply? =
        reply.takeIf { fresh(now) && request.epoch == epoch && request.enrollment == owner &&
            this.payload == payload && this.signature == signature }
}
