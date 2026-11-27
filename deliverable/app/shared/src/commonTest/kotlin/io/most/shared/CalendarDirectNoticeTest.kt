package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CalendarDirectNoticeTest {
    private val room = CalendarRosterRoom(20, "Workshop", "whatsapp")
    private val alice = CalendarGroupSeat(CalendarRosterMember("alice", "Alice", personId = 1,
        routes = listOf(CalendarRosterRoom(321, "Alice", "whatsapp", "example-account"))), directConversationId = 321)
    private val bob = CalendarGroupSeat(CalendarRosterMember("bob", "Bob", personId = 2), email = "bob@example.com")
    private val group = CalendarGroupAudience(room, listOf(alice, bob), groupId = 19)

    @Test
    fun separatesExplicitDirectRoutesFromNativeEmailGuests() {
        val audience = calendarNoticeAudience(listOf(group))!!
        assertEquals(CalendarNoticeAudience(19, 20, listOf(CalendarNoticeRecipient("alice", 321, "whatsapp", "example-account"))), audience)
        assertEquals(listOf(CalendarGuest("bob@example.com", "Bob")), calendarGuestListWithGroups(emptyList(), listOf(group)))
        assertFalse(alice.needsDestination(""))
        assertNull(calendarNoticeAudience(listOf(group.copy(seats = listOf(alice.copy(directConversationId = 999))))))
    }

    @Test
    fun directReviewUsesOneRoomAndOneSelectedChatPerPerson() {
        val other = group.copy(room = room.copy(conversationId = 21), groupId = 22)
        assertNull(calendarNoticeAudience(listOf(group, other)))
        val alternateSeat = alice.copy(member = alice.member.copy(key = "other-seat",
            routes = listOf(CalendarRosterRoom(322, "Alice", "whatsapp"))), directConversationId = 322)
        assertNull(calendarNoticeAudience(listOf(group.copy(seats = listOf(alice, alternateSeat)))))
        assertTrue(calendarNoticeAudience(listOf(group, other.copy(seats = listOf(bob)))) != null)
    }

    @Test
    fun confirmsOnlyTheExactlyReviewedRoutes() {
        val target = calendarNoticeAudience(listOf(group))!!
        val route = CalendarNoticePreviewRoute("alice", 321, "Alice", "whatsapp", "example-account", "Alice")
        val offered = CalendarNoticePreview("review", text = "Event: Workshop", recipients = listOf(route))
        assertTrue(offered.matches(target))
        assertFalse(offered.copy(recipients = listOf(route.copy(conversationId = 999))).matches(target))
        assertFalse(offered.copy(recipients = listOf(route.copy(key = "other-seat"))).matches(target))
        assertFalse(offered.copy(recipients = listOf(route.copy(accountId = "different-account"))).matches(target))
    }

    @Test
    fun pendingAndUnconfirmedResultsAreNeverSentOrRetryable() {
        val pending = BroadcastRecipient(1, status = "accepted", itemStatus = "pending", sentTs = 100)
        assertEquals(CalendarNoticeStatus("Sending"), calendarNoticeStatus(pending))
        assertEquals(CalendarNoticeStatus("Delivery unconfirmed"), calendarNoticeStatus(pending.copy(status = "uncertain")))
        assertEquals(CalendarNoticeStatus("Sent", sent = true), calendarNoticeStatus(pending.copy(itemStatus = "sent")))
        assertTrue(calendarNoticeStatus(pending.copy(status = "failed", itemStatus = "failed")).canRetry)
        assertFalse(calendarNoticeStatus(pending.copy(status = "failed", itemStatus = "", itemNativeId = "possible")).canRetry)
    }

    @Test
    fun warnsAboutAnExplicitEmailMatchingTheChosenDirectRecipient() {
        val direct = alice.copy(member = alice.member.copy(emails = listOf("alice@example.com")))
        val groups = listOf(group.copy(seats = listOf(direct, bob)))
        assertTrue(calendarNoticeEmailOverlap(groups, listOf(CalendarGuest("ALICE@example.com"))))
        assertFalse(calendarNoticeEmailOverlap(groups, listOf(CalendarGuest("bob@example.com"))))
    }
}
