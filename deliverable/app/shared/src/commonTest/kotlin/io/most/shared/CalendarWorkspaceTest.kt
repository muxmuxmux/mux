package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class CalendarWorkspaceTest {
    private val zone = "America/Toronto"
    private val sunday = calendarDay(1_772_971_200_000L, zone) // Mar 8, 2026
    private val monday = sunday + 1

    @Test
    fun allDayEndIsExclusiveAcrossDaylightSaving() {
        val start = zoneMillis(sunday, 0, 0, zone)
        val end = zoneMillis(monday, 0, 0, zone)
        val event = CalendarOccurrence("1", "work", start, end, true, "Team day")
        assertEquals(23 * 60 * 60 * 1000L, end - start)
        assertTrue(calendarOnDay(event, sunday, zone))
        assertFalse(calendarOnDay(event, monday, zone))
        assertFalse(calendarSpansDays(event, zone))
    }

    @Test
    fun monthAndWeekPlaceSpansOnTheCorrectDays() {
        assertEquals(42, calendarViewDates(CalendarView.Month, sunday).count())
        assertEquals(monday, calendarViewDates(CalendarView.Week, monday).first)
        val overnight = CalendarOccurrence("2", "personal", zoneMillis(sunday, 23, 0, zone),
            zoneMillis(monday, 9, 0, zone), false, "Train to North")
        val allDay = CalendarOccurrence("3", "work", zoneMillis(monday, 0, 0, zone),
            zoneMillis(monday + 2, 0, 0, zone), true, "Training")
        val bars = calendarBars(listOf(overnight, allDay), monday..(monday + 6), zone)
        assertEquals(listOf(0, 0), bars.map { it.first })
        assertEquals(listOf(1, 2), bars.map { it.length })
        assertEquals(listOf(0, 1), bars.map { it.lane })
    }

    @Test
    fun overlappingEventsShareColumnsAndSearchUsesCalendarText() {
        fun event(id: String, start: Int, end: Int, title: String, place: String = "") =
            CalendarOccurrence(id, "work", zoneMillis(monday, start, 0, zone), zoneMillis(monday, end, 0, zone),
                false, title, location = place)
        val planning = event("4", 8, 10, "Project planning", "Room A")
        val review = event("5", 9, 11, "Short review")
        val demo = event("6", 12, 13, "Demo")
        assertEquals(listOf(2, 2, 1), calendarTimed(listOf(planning, review, demo), zone).map { it.columns })
        assertEquals(listOf(0, 1, 0), calendarTimed(listOf(planning, review, demo), zone).map { it.column })
        assertTrue(calendarMatch(planning, "project room"))
        assertFalse(calendarMatch(review, "project room"))
    }
}
