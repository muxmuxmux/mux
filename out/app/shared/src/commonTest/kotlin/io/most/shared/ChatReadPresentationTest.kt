package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

class ChatReadPresentationTest {
    private val first = Item(id = 1, accountId = "signal:personal", conversationId = 10, fromMe = true, sendStatus = "sent", ts = 10)
    private val second = first.copy(id = 2, accountId = "signal:work", conversationId = 20, sendStatus = "delivered", ts = 20)
    private val incoming = second.copy(id = 3, fromMe = false, sendStatus = "", ts = 30)
    private fun entry(item: Item) = TimelineEntry("item", item.ts, "signal", item)

    @Test
    fun statusFollowsTheLatestMessageAcrossMergedAccounts() {
        val albums = AlbumIndex(emptyMap())
        val recent = listOf(entry(first), entry(second), TimelineEntry("event", 25))
        val tail = chatMessageTail(recent)?.item
        assertNull(chatDeliveryItem(tail, first, albums))
        assertEquals(second, chatDeliveryItem(tail, second, albums))
        val reply = chatMessageTail(recent + entry(incoming))?.item
        assertNull(chatDeliveryItem(reply, second, albums))
        assertNull(chatDeliveryItem(reply, incoming, albums))
    }

    @Test
    fun multiSendUsesItsOwnSourceItemReceiptsAndLeavesThemOutOfTheDeliveryText() {
        val route = PersonMultiSendRoute(id = 1, conversationId = 10, network = "signal", accountId = "signal:personal",
            itemStatus = "read", sourceItemIds = listOf(first.id))
        val dispatch = PersonMultiSend(id = 1, text = "Example", ts = 10, routes = listOf(route))
        val match = GroupReadPosition(first.conversationId, first.id, 11)
        val wrong = match.copy(conversationId = 20)
        assertEquals(listOf(match), multiSendReadPositions(dispatch, listOf(match, wrong)))
        assertEquals("1 of 2 delivered", personMultiSendSummary(listOf(route.copy(itemStatus = "delivered")), 2))
        assertEquals("Sending", personMultiSendSummary(listOf(route.copy(itemStatus = "pending")), 2))
    }

    @Test
    fun oldReadersRemainAtTheirOwnMessagesAndAlbumReceiptsRemainVisible() {
        val photoOne = incoming.copy(id = 4, senderIdentityId = 15, ts = 40)
        val photoTwo = photoOne.copy(id = 5, ts = 41)
        val album = Album(listOf(photoOne, photoTwo))
        val albums = AlbumIndex(mapOf(photoOne.id to album, photoTwo.id to album))
        val old = GroupReadPosition(first.conversationId, first.id, 11, name = "Alice")
        val next = GroupReadPosition(second.conversationId, photoTwo.id, 12, name = "Bob")
        val photoAuthor = next.copy(identityId = 15)
        val sameReaderOtherAccount = GroupReadPosition(second.conversationId, incoming.id, 11, name = "Alice")
        val wrongSource = GroupReadPosition(first.conversationId, second.id, 13, name = "Wrong")
        val missing = GroupReadPosition(first.conversationId, 123, 14, name = "Outside the page")
        val visible = visibleChatReadPositions(listOf(old, photoAuthor, next, sameReaderOtherAccount, wrongSource, missing),
            listOf(first, second, incoming, photoOne, photoTwo), albums)
        assertEquals(mapOf(first.id to listOf(old), photoOne.id to listOf(next),
            incoming.id to listOf(sameReaderOtherAccount)), visible)
        assertNotNull(visible[first.id])
        assertEquals(photoTwo.id, visible[photoOne.id]?.single()?.itemId)
    }

    @Test
    fun authorReceiptLeavesOtherReadersInOrderWithoutAddingARowOrOverflow() {
        val author = incoming.copy(senderIdentityId = 15, senderName = "Alice")
        val next = author.copy(id = 4, senderIdentityId = 16, ts = 31)
        val participants = (10L..14L).map { GroupReadPosition(author.conversationId, author.id, it, name = "Alice") }
        val selfOnFirst = participants.first().copy(identityId = 15)
        val selfOnNext = selfOnFirst.copy(itemId = next.id, identityId = 16)
        val rows = chatTimelineRows(listOf(author, next), "signal", null,
            listOf(selfOnFirst) + participants + selfOnNext)
        assertEquals(mapOf(author.id to participants), rows.readers)
    }

    @Test
    fun exactAuthorMatchAndMissingSenderPreserveDirectRecipientAndDelivery() {
        val sent = second.copy(sendStatus = "read", senderIdentityId = 11)
        val sender = GroupReadPosition(sent.conversationId, sent.id, 11)
        val recipient = sender.copy(identityId = 12)
        val otherChat = sender.copy(conversationId = first.conversationId)
        val rows = chatTimelineRows(listOf(sent), "signal", null, listOf(sender, recipient, otherChat))
        assertEquals(mapOf(sent.id to listOf(recipient)), rows.readers)
        val delivered = assertNotNull(chatDeliveryItem(rows.deliveryTail, sent, rows.albums))
        assertEquals(DeliveryLabel.Seen, messageDeliveryLabel(delivered))

        val unknownAuthor = sent.copy(senderIdentityId = null)
        val unknownRows = chatTimelineRows(listOf(unknownAuthor), "signal", null, listOf(sender, recipient))
        assertEquals(mapOf(sent.id to listOf(sender, recipient)), unknownRows.readers)
    }
}
