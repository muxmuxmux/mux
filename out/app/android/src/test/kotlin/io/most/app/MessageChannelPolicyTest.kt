package io.most.app

import io.most.shared.MessageChannelPrefix
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class MessageChannelPolicyTest {
    private data class Channel(val id: String, val muted: Boolean, val bypass: Boolean)

    private fun read(load: () -> List<Channel>) =
        readMessageChannelPolicy(load, Channel::id, Channel::muted, Channel::bypass)

    @Test
    fun oneSnapshotSuppliesBypassAndOrderedMutedChannels() {
        var reads = 0
        val state = read {
            reads++
            listOf(
                Channel("calls", muted = true, bypass = true),
                Channel(MessageChannelPrefix + "telegram", muted = true, bypass = true),
                Channel(MessageChannelPrefix + "discord", muted = false, bypass = false),
                Channel(MessageChannelPrefix + "mail", muted = false, bypass = true),
                Channel(MessageChannelPrefix + "gmail:local", muted = true, bypass = false),
            )
        }
        assertEquals(1, reads)
        assertEquals(MessageChannelPolicy(true, listOf("telegram", "gmail:local")), state)
    }

    @Test
    fun mutedAndNonMessageChannelsCannotBypassDnd() {
        val state = read {
            listOf(
                Channel("calls", muted = false, bypass = true),
                Channel(MessageChannelPrefix + "discord", muted = true, bypass = true),
            )
        }
        assertFalse(state.dndBypass)
        assertEquals(listOf("discord"), state.mutedChannels)
    }

    @Test
    fun unavailableSnapshotUsesTheReportingDefaults() {
        assertEquals(MessageChannelPolicy(), read { emptyList() })
        assertEquals(MessageChannelPolicy(), read { error("channel list unavailable") })
    }
}
