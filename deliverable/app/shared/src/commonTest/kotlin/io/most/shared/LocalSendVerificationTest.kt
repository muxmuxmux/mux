package io.most.shared

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class LocalSendVerificationTest {
    @Test
    fun comparisonUsesExactFingerprintsInTheirLocalSendAccount() {
        val alice = "A".repeat(64)
        val bob = "B".repeat(64)
        val expires = 1_800_000_000L
        val contents = buildJsonObject {
            put("msgtype", "io.mux.localsend.verification-request")
            put("sender_fingerprint", alice)
            put("receiver_fingerprint", bob)
            put("expires", expires)
        }
        val incoming = Item(id = 1, accountId = "localsend:" + bob.take(16), payload = contents)
        val outgoing = incoming.copy(accountId = "localsend:" + alice.take(16), fromMe = true)
        assertEquals(LocalSendVerificationCard(1, 0, bob, alice, expires, sent = false), incoming.localSendVerificationCard())
        assertEquals(LocalSendVerificationCard(1, 0, alice, bob, expires, sent = true), outgoing.localSendVerificationCard())
        assertNull(incoming.copy(accountId = "localsend:" + "C".repeat(16)).localSendVerificationCard())
        assertNull(incoming.copy(accountId = "telegram:example").localSendVerificationCard())
        assertNull(incoming.copy(redacted = true).localSendVerificationCard())
    }
}
