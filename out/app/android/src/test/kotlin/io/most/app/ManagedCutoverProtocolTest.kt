package io.most.app

import java.security.KeyPairGenerator
import java.security.Signature
import java.security.spec.ECGenParameterSpec
import java.util.Base64
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ManagedCutoverProtocolTest {
    private val now = 1_800_000_000L
    private val fields = listOf(MANAGED_CUTOVER_PROTOCOL, "grant", hex('1'), hex('2'), hex('3'), hex('4'),
        now.toString(), "13", hex('5'), "14", hex('6'))
    private val keyPair = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()

    private fun hex(value: Char) = value.toString().repeat(64)
    private fun encoded(value: ByteArray) = Base64.getUrlEncoder().withoutPadding().encodeToString(value)
    private fun payload(parts: List<String> = fields) = parts.joinToString("\n", postfix = "\n").encodeToByteArray()
    private fun sign(value: ByteArray): ByteArray = Signature.getInstance("SHA256withECDSA").run {
        initSign(keyPair.private)
        update(value)
        sign()
    }
    private fun parse(parts: List<String>): CutoverRequest? = payload(parts).let { CutoverRequest.parse(encoded(it), encoded(sign(it))) }

    @Test fun strictSignedWireBindsEveryFieldToTheEnrolledP256Computer() {
        val public = cutoverPublicKey(encoded(keyPair.public.encoded))!!
        val request = parse(fields)!!
        assertTrue(request.signedBy(public))
        assertEquals(ManagedCutoverVerb.Grant, request.verb)
        assertEquals(CutoverApk(14, hex('6')), request.target.candidate)
        for ((index, changed) in listOf(1 to "preflight", 2 to hex('a'), 3 to hex('b'), 4 to hex('c'),
            5 to hex('d'), 6 to (now - 1).toString(), 7 to "12", 8 to hex('e'), 9 to "15", 10 to hex('f'))) {
            val different = payload(fields.toMutableList().apply { this[index] = changed })
            val parsed = CutoverRequest.parse(encoded(different), encoded(sign(payload())))!!
            assertFalse("field $index must be signed", parsed.signedBy(public))
        }
        val wrong = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp256r1")) }.generateKeyPair()
        assertFalse(request.signedBy(wrong.public))
        val p384 = KeyPairGenerator.getInstance("EC").apply { initialize(ECGenParameterSpec("secp384r1")) }.generateKeyPair()
        assertNull(cutoverPublicKey(encoded(p384.public.encoded)))
    }

    @Test fun canonicalFormRejectsMalformedReplayAndDowngrades() {
        val body = payload()
        val signature = encoded(sign(body))
        assertNotNull(CutoverRequest.parse(encoded(body), signature))
        assertNull(CutoverRequest.parse(encoded(body) + "=", signature))
        assertNull(CutoverRequest.parse(encoded(body.copyOf(body.size - 1)), signature))
        for ((position, replacement) in listOf(1 to "install", 2 to hex('A'), 9 to "13", 9 to "12", 9 to "014",
            9 to "9223372036854775808", 10 to hex('5'))) {
            assertNull(parse(fields.toMutableList().apply { this[position] = replacement }))
        }
        val request = parse(fields)!!
        assertTrue(request.fresh(now + 45))
        assertFalse(request.fresh(now + 46))
        assertFalse(request.fresh(now - 6))
        val used = CutoverNonces(capacity = 1)
        assertTrue(used.claim(request, now))
        assertFalse(used.claim(request, now + 1))
        val distinct = parse(fields.toMutableList().apply { this[5] = hex('a') })!!
        assertFalse(used.claim(distinct, now + 1))
        assertFalse(used.claim(request, now + 46))
        val fresh = parse(fields.toMutableList().apply { this[5] = hex('a'); this[6] = (now + 46).toString() })!!
        assertTrue(used.claim(fresh, now + 46))
    }

    @Test fun lostVerifiedResponseCanBeRereadWithoutAuthorizingAnotherEffect() {
        val postflight = fields.toMutableList().apply { this[1] = "postflight" }
        val body = payload(postflight)
        val payloadText = encoded(body)
        val signature = encoded(sign(body))
        val request = CutoverRequest.parse(payloadText, signature)!!
        val nonces = CutoverNonces()
        assertTrue(nonces.claim(request, now))
        val final = CutoverReply("verified", request.nonce, store = 79, graph = 4, connected_bridges = 1, connected_mail = 1)
        val receipt = CutoverVerifiedReceipt(request, payloadText, signature, final)
        assertEquals(final, receipt.replay(now + 1, request.epoch, request.enrollment, payloadText, signature))
        assertFalse(nonces.claim(request, now + 1))
        assertNull(receipt.replay(now + 46, request.epoch, request.enrollment, payloadText, signature))
        assertNull(receipt.replay(now + 1, hex('a'), request.enrollment, payloadText, signature))
        assertNull(receipt.replay(now + 1, request.epoch, hex('b'), payloadText, signature))
        assertNull(receipt.replay(now + 1, request.epoch, request.enrollment, payloadText, signature + "A"))
        assertTrue(runCatching { CutoverVerifiedReceipt(request, payloadText, signature, final.copy(status = "granted")) }.isFailure)
    }

    @Test fun exactMembershipAndExistingFaultsAreVerifiedIndependentlyOfCounts() {
        val prior = ManagedCutoverSample(79, 4, 0, 0, hex('1'), listOf(hex('a')), listOf(hex('b')), listOf(hex('c')), false)
        assertTrue(prior.valid())
        assertTrue(prior.copy(connected_bridges = listOf(hex('a'), hex('d')), bridge_faults = emptyList()).preserves(prior))
        assertFalse(prior.copy(connected_bridges = listOf(hex('d'))).preserves(prior))
        assertFalse(prior.copy(connected_mail = listOf(hex('d'))).preserves(prior))
        assertFalse(prior.copy(bridge_faults = listOf(hex('d'))).preserves(prior))
        assertFalse(prior.copy(configured = hex('2')).preserves(prior))
        assertFalse(prior.copy(graph = 5).preserves(prior))
        assertFalse(prior.copy(connected_mail = emptyList()).valid())
    }
}
