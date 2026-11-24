package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** The channel rail's entries (views.md "Channel rail"). */
class ChannelRailTest {
    private val whatsapp = Account("whatsapp:1", "chat", "whatsapp")
    private val signal = Account("signal:abc", "chat", "signal")
    private val discord = Account("discord:9", "chat", "discord")
    private val reddit = Account("reddit:7", "chat", "reddit")

    @Test
    fun everyChatAccountGetsAnEntryKnownNetworksFirst() {
        val keys = railChannels(listOf(reddit, discord, signal, whatsapp)).map { it.key }
        assertEquals(listOf("net:whatsapp", "net:signal", "net:discord", "net:reddit"), keys)
        assertEquals("Discord", networkLabel("discord"))
    }

    @Test
    fun instagramSitsWithTheMetaNetworks() {
        val instagram = Account("instagram:1784", "chat", "instagram")
        val messenger = Account("messenger:1000", "chat", "messenger")
        val telegram = Account("telegram:5", "chat", "telegram")
        val keys = railChannels(listOf(reddit, telegram, instagram, messenger, whatsapp)).map { it.key }
        assertEquals(listOf("net:whatsapp", "net:messenger", "net:instagram", "net:telegram", "net:reddit"), keys)
        assertEquals("Instagram", networkLabel("instagram"))
        assertEquals(BrandMarks.Instagram, networkGlyph("instagram"))
    }

    @Test
    fun aProfilesOwnAccountShowsBeforeItHasConversations() {
        val channels = railChannels(listOf(whatsapp, signal))
        val work = Profile("p1", "Work", members = listOf(ProfileMember(mode = "include", accountId = "whatsapp:1")))
        // No threads at all: a freshly linked Signal account has no conversation with messages yet.
        assertEquals(listOf("net:signal"), profileRailChannels(channels, emptyList(), GlobalProfileId, null, listOf(whatsapp, signal), listOf(work)).map { it.key })
        assertEquals(listOf("net:whatsapp"), profileRailChannels(channels, emptyList(), "p1", null, listOf(whatsapp, signal), listOf(work)).map { it.key })
    }
}
