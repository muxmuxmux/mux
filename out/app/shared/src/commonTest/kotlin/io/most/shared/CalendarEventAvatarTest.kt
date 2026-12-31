package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class CalendarEventAvatarTest {
    @Test fun structuredTypeAndExplicitTitlesChooseStableGlyphs() {
        assertEquals(CalendarEventAvatarKind.Birthday, calendarEventAvatarKind("Untitled", "birthday"))
        assertEquals(CalendarEventAvatarKind.Holiday, calendarEventAvatarKind("Unknown", "holiday"))
        assertEquals(CalendarEventAvatarKind.Birthday, calendarEventAvatarKind("Sam’s birthday (1990)"))
        assertEquals(CalendarEventAvatarKind.Anniversary, calendarEventAvatarKind("Anniversary: Alex and Sam"))
        assertEquals(CalendarEventAvatarKind.Travel, calendarEventAvatarKind("Flight to Lisbon"))
        assertEquals(CalendarEventAvatarKind.Holiday, calendarEventAvatarKind("Fête du Canada", allDay = true))
        for (title in listOf("Plan Alex’s birthday", "Holiday planning", "Christmas Day coffee", "Canada Day plans")) {
            assertEquals(CalendarEventAvatarKind.Calendar, calendarEventAvatarKind(title, allDay = true))
        }
        assertEquals(CalendarEventAvatarKind.Calendar, calendarEventAvatarKind("Canada Day"))
    }

    @Test fun imageCandidatesUseExplicitLocalMediaBeforeExactParticipantsAndNeverUseRemoteURLs() {
        val event = "mxc://most.local/" + "a".repeat(64)
        val first = "mxc://most.local/" + "b".repeat(64)
        val second = "mxc://most.local/" + "c".repeat(64)
        val members = listOf(AvatarMember(-1, "Same name", event), AvatarMember(8, "Organizer", first),
            AvatarMember(2, "Attendee", second), AvatarMember(3, "Another address", first),
            AvatarMember(4, "Remote", "mxc://example.com/" + "d".repeat(64)))
        assertEquals(listOf(event, first, second), calendarEventAvatarUris(event, members))
        assertEquals(listOf(first, second), calendarEventAvatarUris("https://example.com/picture", members))
        assertEquals(emptyList(), calendarEventAvatarUris("mxc://most.local/../../picture", emptyList()))
    }
}
