package io.most.shared

import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class CalendarAudienceTest {
    private val email = CalendarAudienceRow("email", 1, "Alice", address = "alice@example.com")
    private val chat = CalendarAudienceRow("chat", 2, "Bob", route = CalendarAudienceRoute(321, "whatsapp", "example-account", "Bob"))
    private val review = CalendarAudienceResult("example-snapshot", listOf(email, chat), listOf(email.address), text = "Event: Workshop")
    private val proof = CalendarSavedNoticeProof(CalendarNoticeSaveRequest("work", "example-snapshot", review.attendeeEmails),
        "calendar-account", "10", "20", "calendar-uid", 1000, 2000, 1000, 2000, false, "UTC", "Workshop", review.attendeeEmails)

    @Test
    fun selectionCanCombineLocalPeopleGroupsAndExactManualAddresses() {
        val selection = CalendarAudienceSelection(setOf(1), setOf(22), listOf("alice@example.com"))
        val choice = CalendarAudienceChoice(selection)
        val excluded = choice.excluding(email)
        assertEquals(setOf(22L), excluded.selection.groupIds)
        assertTrue(excluded.selection.personIds.isEmpty())
        assertTrue(excluded.selection.manualEmails.isEmpty())
        assertEquals(mapOf("email" to 1L), excluded.excluded)
        assertTrue(excluded.selecting(selection).excluded.isEmpty())
    }

    @Test
    fun changedRoutesAndIncompleteCountsRequireRenewedConsent() {
        assertTrue(review.matchesDestinations(review.copy(snapshotId = "", text = "")))
        assertFalse(review.matchesDestinations(review.copy(hiddenCount = 1)))
        assertFalse(review.matchesDestinations(review.copy(rows = listOf(email, chat.copy(route = chat.route!!.copy(accountId = "another"))))))
        assertFalse(review.matchesReview(review.copy(text = "Event: Changed workshop")))
        assertEquals(listOf(CalendarGuest(email.address, "Alice")), review.guests(emptyList()))
    }

    @Test
    fun aManualAddressReplacesTheUnresolvedOrChatRowWithoutReusingItsRoute() {
        val original = CalendarAudienceChoice(CalendarAudienceSelection(setOf(2), setOf(22)))
        val next = original.usingManualEmail(chat, "bob.new@example.com")
        assertEquals(setOf(22L), next.selection.groupIds)
        assertEquals(listOf("bob.new@example.com"), next.selection.manualEmails)
        assertEquals(mapOf("chat" to 2L), next.excluded)
        assertEquals(CalendarManualGuest("Bob"), next.manualPeople["bob.new@example.com"])
    }

    @Test
    fun onlyExactPositivelySavedAudienceCanConfirm() = runTest {
        var confirms = 0
        suspend fun attempt(saved: CalendarSaveResult, verified: Boolean) =
            finishCalendarAudienceSave("work", review, saved, verify = { verified }, confirm = { profile, snapshot ->
                assertEquals("work", profile)
                assertEquals(review.snapshotId, snapshot)
                confirms++
                Broadcast(99)
            })
        assertFalse(attempt(CalendarSaveResult("20"), true).verified)
        assertFalse(attempt(CalendarSaveResult("20", proof.copy(verifiedAttendees = emptyList())), true).verified)
        assertFalse(attempt(CalendarSaveResult("21", proof), true).verified)
        assertFalse(attempt(CalendarSaveResult("20", proof), false).verified)
        assertEquals(0, confirms)
        assertEquals(99L, attempt(CalendarSaveResult("20", proof), true).dispatch?.id)
        assertEquals(1, confirms)
    }

    @Test
    fun nativeProofCarriesSnapshotEvenWhenVerifiedAttendeesAreEmpty() {
        val request = proof.copy(verifiedAttendees = emptyList()).recordParams()
        assertEquals("example-snapshot", request.getValue("snapshot_id").jsonPrimitive.content)
        assertTrue(request.getValue("attendee_emails").jsonArray.isEmpty())
    }
}
