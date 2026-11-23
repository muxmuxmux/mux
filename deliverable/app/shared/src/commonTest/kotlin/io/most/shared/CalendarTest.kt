package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class CalendarTest {
    // The core's devicecalendar.Payload as the UI reads it (calendar-meetings.md "Event card").
    @Test
    fun eventPayloadFromCore() {
        val entry = MostJson.decodeFromString(AgendaEntry.serializer(), """
            {"item":{"id":7,"conversation_id":3,"kind":"event","ts":1000,"summary":"📅 Team sync",
              "payload":{"calendar_id":"1","calendar":"Work","color":"#3366CC","event_id":"20","title":"Team sync",
                "start":1000,"end":2000,"attendees":[{"name":"Eve","email":"eve@work.com","status":"tentative"}],
                "self_status":"accepted","organized_by_me":true,"reminders":[10],"join_url":"https://zoom.us/j/1","join_kind":"zoom"}},
             "title":"Team sync","thread_kind":"person","thread_person_id":42,
             "sources":[{"item_id":5,"kind":"email","conversation_id":9,"network":"gmail","title":"Invitation"}]}
        """.trimIndent())
        val p = entry.item.eventPayload()!!
        assertEquals("zoom", p.joinKind)
        assertEquals(listOf(10), p.reminders)
        assertEquals(true, p.organizedByMe)
        assertEquals("Eve", p.attendees.single().name)
        assertEquals("Join Zoom", joinLabel(p.joinKind))
        assertEquals(Screen.Person(42), agendaScreen(entry))
        assertEquals(androidx.compose.ui.graphics.Color(0xFF3366CC), parseHexColor(p.color))
        assertNull(Item(id = 1, kind = "message").eventPayload())
        assertEquals(Screen.Channel(3, "Team sync"), agendaScreen(entry.copy(threadKind = "group", threadPersonId = null)))
    }
}
