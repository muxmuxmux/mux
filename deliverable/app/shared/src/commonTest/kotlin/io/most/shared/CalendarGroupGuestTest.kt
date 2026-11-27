package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CalendarGroupGuestTest {
    private val organizer = "owner@example.com"
    private val room = CalendarRosterRoom(20, "Workshop", "whatsapp")
    private val local = CalendarLocalRoster(listOf(room), room.id, listOf(
        CalendarRosterMember("one", "Alice", listOf("Alice@example.com"), personId = 1),
        CalendarRosterMember("two", "Bob", listOf("bob@example.com", "bob.work@example.com"), personId = 2),
        CalendarRosterMember("three", "Carol", personId = 3, reason = "No known address"),
        CalendarRosterMember("owner", "Organizer", listOf("OWNER@example.com"), personId = 4),
        CalendarRosterMember("hidden", "Hidden person", listOf("hidden@example.com")),
    ), unresolvedCount = 3, incomplete = true)

    @Test
    fun requiresConcreteRoomAndAnExplicitChoiceForAmbiguousOrMissingAddresses() {
        assertNull(local.copy(conversationId = 0).toAudience(organizer))
        val audience = local.toAudience(organizer)!!
        assertEquals(2, audience.unavailable)
        assertEquals(4, audience.seats.size)
        assertEquals("Alice@example.com", audience.seats[0].email)
        assertTrue(audience.seats[1].needsDestination(organizer))
        assertTrue(audience.seats[2].needsDestination(organizer))
        assertFalse(audience.seats[3].included)
    }

    @Test
    fun keepsAnExplicitOverrideAndDropsOmittedSeatsAndExactDuplicates() {
        val audience = local.toAudience(organizer)!!
        val next = audience.copy(seats = listOf(
            audience.seats[0], audience.seats[1].copy(email = "bob.work@example.com"),
            audience.seats[2].copy(included = false), audience.seats[3],
        ))
        val typed = CalendarGuest("alice@example.com", "Alice")
        val reused = audience.copy(room = room.copy(conversationId = 21), seats = listOf(audience.seats[0]))
        assertEquals(listOf(typed, CalendarGuest("bob.work@example.com", "Bob")),
            calendarGuestListWithGroups(listOf(typed), listOf(next, reused)))
        assertFalse(next.seats.any { it.needsDestination(organizer) })
    }

    @Test
    fun decodesScopedCoreResponseWithoutTreatingDirectRoutesAsEmails() {
        val roster = MostJson.decodeFromString<CalendarLocalRoster>(
            """
            {
              "conversation_id":20,
              "rooms":[{"conversation_id":20,"label":"Workshop","network":"whatsapp","account_id":"example-account"}],
              "needs_room_selection":false,
              "members":[{"key":"seat","name":"Alice","person_id":1,"emails":[],
                          "routes":[{"conversation_id":30,"label":"Alice","network":"whatsapp"}]}],
              "unresolved_count":1,
              "incomplete":true
            }
            """.trimIndent(),
        )
        val audience = roster.toAudience(organizer)!!
        assertEquals("example-account", audience.room.accountId)
        assertEquals(1, audience.unavailable)
        assertTrue(audience.seats.single().needsDestination(organizer))
    }
}
