package io.most.shared

import kotlinx.serialization.json.Json
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Chat info (views.md "Chat info"). */
class ChatInfoTest {
    private val json = Json { ignoreUnknownKeys = true }

    @Test
    fun messageEncryptionIsVisibleWithoutOtherRoomState() {
        val st = json.decodeFromString<ChatState>("""{"encryption":"end_to_end","pinned":[]}""")
        assertFalse(st.isEmpty)
        assertEquals("End-to-end encrypted", messageEncryptionLabel(st.encryption))
        assertEquals("Encryption unconfirmed", messageEncryptionLabel("unconfirmed"))
        assertTrue(ChatState(encryption = "unknown-version").isEmpty)
    }

    @Test
    fun timerLabels() {
        assertEquals("1 week", disappearingTimerLabel(604_800_000))
        assertEquals("8 hours", disappearingTimerLabel(8 * 3_600_000L))
        assertEquals("90 seconds", disappearingTimerLabel(90_000))
        assertEquals("Off", disappearingLabel(null))
        assertEquals("1 day after sending", disappearingLabel(ChatDisappearing("after_send", 86_400_000)))
        assertEquals("1 day after reading", disappearingLabel(ChatDisappearing("after_read", 86_400_000)))
    }

    @Test
    fun decodesCoreState() {
        val empty = json.decodeFromString<ChatState>("""{"pinned":[]}""")
        assertTrue(empty.isEmpty)
        val direct = json.decodeFromString<ChatState>("""{"pinned":[],"local_expiry":{"duration_ms":0,"effective_since_ms":0}}""")
        assertFalse(direct.isEmpty)
        assertEquals(0L, direct.localExpiry?.durationMs)
        assertFalse(direct.networkTimerKnown)
        val providerOff = json.decodeFromString<ChatState>("""{"pinned":[],"network_timer_known":true}""")
        assertFalse(providerOff.isEmpty)
        assertTrue(providerOff.networkTimerKnown)
        val st = json.decodeFromString<ChatState>(
            """{"topic":"Weekend plans","disappearing":{"type":"after_send","timer_ms":3600000},"admins_only":true,
               "pinned":[{"event_id":"${'$'}a","item_id":4,"sender_name":"Bob","summary":"Meet at 9"},{"event_id":"${'$'}b"}]}""")
        assertFalse(st.isEmpty)
        assertEquals("Weekend plans", st.topic)
        assertTrue(st.adminsOnly)
        assertEquals(3_600_000, st.disappearing?.timerMs)
        assertEquals(listOf(4L, 0L), st.pinned.map { it.itemId })
    }
}
