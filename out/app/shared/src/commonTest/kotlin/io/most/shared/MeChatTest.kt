package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MeChatTest {
    @Test
    fun nearbyOpenAndSingleFilteredDeviceKeepTheirCanonicalPersonChat() {
        val nearby = Conversation(15, network = "muxchat", kind = "dm", threadKind = "person", threadPersonId = 7)
        assertEquals(7L, nearby.nearbyContactChat())
        assertNull(nearby.copy(archiveReadOnly = true).nearbyContactChat())
        assertNull(nearby.copy(threadPersonId = null).nearbyContactChat())
        assertNull(nearby.copy(kind = "group").nearbyContactChat())
        val device = Thread("p:7", kind = "person", personId = 7, networks = listOf("applefindmy"),
            conversationId = 15, conversationIds = listOf(15), title = "Fixture device")
        assertEquals(Screen.Person(7), threadScreen(device.copy(finderUsesPersonChat = true)))
        assertEquals(Screen.Channel(15, "Fixture device"), threadScreen(device))
    }

    @Test
    fun messageFromProfileOpensOneUnfilteredChatWithTheOriginalSendTarget() {
        val me = 7L
        val stack = BackStack(Screen.Hub, Screen.Person(me, listOf("telegram")), Screen.Profile(me))
        stack.openChatFromProfile(me)
        assertEquals(listOf(Screen.Hub, Screen.Person(me)), stack.screens)
        val whatsapp = PersonChannel(id = 42, network = "whatsapp", accountId = "whatsapp:fixture", kind = "dm")
        val telegram = PersonChannel(id = 84, network = "telegram", accountId = "telegram:fixture", kind = "dm")
        val person = PersonDetail(id = me, isSelf = true, channels = listOf(telegram, whatsapp), replyConversationId = whatsapp.id)
        assertEquals(ReplyTarget.Existing(whatsapp), resolveReply(person, null))
        assertEquals(ReplyTarget.Existing(telegram), resolveReply(person, ReplyTarget.Existing(telegram)))
        stack.pop()
        assertEquals(listOf(Screen.Hub), stack.screens)
    }
}
