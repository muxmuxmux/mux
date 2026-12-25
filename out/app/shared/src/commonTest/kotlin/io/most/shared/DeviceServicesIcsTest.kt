package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class DeviceServicesIcsTest {
    private fun ics(vararg eventLines: String) =
        (listOf("BEGIN:VCALENDAR", "VERSION:2.0", "BEGIN:VEVENT") + eventLines + listOf("END:VEVENT", "END:VCALENDAR"))
            .joinToString("\r\n", postfix = "\r\n")

    @Test
    fun aTimedEventSurvivesBuildingAndParsing() {
        val start = 1_797_674_400_000L
        val event = CalEvent("Lunch with Alice", start, start + 5_400_000L, false, "Cafe Example", "Bring the notes")
        assertEquals(event, parseIcs(buildIcs(event, "1@example.com")))
    }

    @Test
    fun anAllDayEventSurvivesBuildingAndParsing() {
        val start = localDateTime(daysFromCivil(2026, 12, 24) * 86_400_000L, 0, 0)
        val end = localDateTime(daysFromCivil(2026, 12, 26) * 86_400_000L, 0, 0)
        val event = CalEvent("Trip with Bob", start, end, true)
        assertEquals(event, parseIcs(buildIcs(event, "2@example.com")))
    }

    @Test
    fun aReminderInsideTheEventKeepsTheEventsOwnText() {
        val event = parseIcs(ics(
            "DTSTART:20261224T170000Z",
            "DTEND:20261224T180000Z",
            "SUMMARY:Lunch with Alice",
            "DESCRIPTION:Bring the notes",
            "BEGIN:VALARM",
            "ACTION:EMAIL",
            "SUMMARY:Alarm notification",
            "DESCRIPTION:This is an event reminder",
            "TRIGGER:-P0DT0H30M0S",
            "END:VALARM",
            "LOCATION:Cafe Example",
        ))
        assertEquals("Lunch with Alice", event?.title)
        assertEquals("Bring the notes", event?.description)
        assertEquals("Cafe Example", event?.location)
    }

    @Test
    fun aTimeOutsideTheClockIsNotAnEvent() {
        assertNull(parseIcs(ics("DTSTART:20261224T250000", "SUMMARY:Lunch with Alice")))
        assertNull(parseIcs(ics("DTSTART;TZID=America/Toronto:20261224T126100", "SUMMARY:Lunch with Alice")))
        assertNull(parseIcs(ics("DTSTART:20261224T250000Z", "SUMMARY:Lunch with Alice")))
        assertNull(parseIcs(ics("DTSTART;VALUE=DATE:20261324", "SUMMARY:Lunch with Alice")))
        assertNull(parseIcs(ics("DTSTART;VALUE=DATE:20261200", "SUMMARY:Lunch with Alice")))
    }

    @Test
    fun aLocalTimeIsReadInTheDevicesZone() {
        val event = parseIcs(ics("DTSTART;TZID=America/Toronto:20261224T123000", "SUMMARY:Lunch with Alice"))
        val start = localDateTime(daysFromCivil(2026, 12, 24) * 86_400_000L, 12, 30)
        assertEquals(CalEvent("Lunch with Alice", start, start + 3_600_000L, false), event)
    }

    @Test
    fun aColonInsideAQuotedParameterIsNotTheStartOfTheValue() {
        val event = parseIcs(ics(
            "DTSTART;TZID=\"(UTC-05:00) Eastern Time\":20261224T120000",
            "DTEND;TZID=\"(UTC-05:00) Eastern Time\":20261224T133000",
            "SUMMARY;ALTREP=\"https://example.com/lunch\":Lunch: \"the usual\"",
        ))
        val day = daysFromCivil(2026, 12, 24) * 86_400_000L
        assertEquals(CalEvent("Lunch: \"the usual\"", localDateTime(day, 12, 0), localDateTime(day, 13, 30), false), event)
    }

    @Test
    fun damagedFilesNeverThrow() {
        val file = ics("DTSTART;TZID=\"Example: Zone\":20261224T120000", "DTEND;VALUE=DATE:20261225", "SUMMARY:Lunch\\, Alice",
            "BEGIN:VALARM", "TRIGGER:-PT15M", "END:VALARM")
        for (i in file.indices) {
            parseIcs(file.take(i))
            parseIcs(file.removeRange(i, i + 1))
            for (c in "9:;\"\\\n ") parseIcs(file.replaceRange(i, i + 1, c.toString()))
        }
    }

    @Test
    fun escapedTextSurvivesBuildingAndParsing() {
        val start = 1_797_674_400_000L
        val event = CalEvent("Notes; drafts, v2", start, start + 3_600_000L, false, "C:\\new folder\\Notes",
            "First line\nA literal \\n and \\, stay as typed")
        assertEquals(event, parseIcs(buildIcs(event, "3@example.com")))
    }

    @Test
    fun escapesWrittenByOtherCalendarsAreRead() {
        val event = parseIcs(ics(
            "DTSTART:20261224T170000Z",
            "SUMMARY:Alice\\, Bob\\; planning",
            "DESCRIPTION:First line\\NSecond line\\\\nstill the second",
        ))
        assertEquals("Alice, Bob; planning", event?.title)
        assertEquals("First line\nSecond line\\nstill the second", event?.description)
    }
}
