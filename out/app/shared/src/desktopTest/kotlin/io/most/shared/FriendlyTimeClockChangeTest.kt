package io.most.shared

import java.util.TimeZone
import kotlin.test.AfterTest
import kotlin.test.BeforeTest
import kotlin.test.Test
import kotlin.test.assertEquals

/** Times around the two days a year that are not 24 hours long (views.md "Times"). */
class FriendlyTimeClockChangeTest {
    private val deviceZone = TimeZone.getDefault()

    @BeforeTest
    fun useAZoneWithClockChanges() = TimeZone.setDefault(TimeZone.getTimeZone("America/Toronto"))

    @AfterTest
    fun restoreTheZone() = TimeZone.setDefault(deviceZone)

    private fun local(year: Int, month: Int, day: Int, hour: Int = 0, minute: Int = 0) =
        localDateTime(daysFromCivil(year, month, day) * 86_400_000L, hour, minute)

    @Test
    fun theStartOfA25HourDayIsStillHoursAgo() {
        val now = local(2026, 11, 1, 23, 50)
        assertEquals("24h ago", friendlyTime(local(2026, 11, 1, 0, 10), now))
        assertEquals("21h ago", friendlyTime(local(2026, 11, 1, 2, 0), now))
        assertEquals("Yesterday", friendlyTime(local(2026, 10, 31, 23, 50), now))
    }

    @Test
    fun allDayEventsCountCalendarDays() {
        val now = local(2027, 3, 1)
        fun days(from: Int, until: Int) = eventWhen(CalEvent("Trip with Bob", local(2027, 3, from), local(2027, 3, until), allDay = true), now)
        assertEquals("Mar 13 · 2 days", days(13, 15))
        assertEquals("Mar 14 · all day", days(14, 15))
        assertEquals("Mar 12 · 4 days", days(12, 16))
        val autumn = CalEvent("Trip with Bob", local(2026, 11, 1), local(2026, 11, 2), allDay = true)
        assertEquals("Nov 1 · all day", eventWhen(autumn, local(2026, 10, 1)))
    }
}
