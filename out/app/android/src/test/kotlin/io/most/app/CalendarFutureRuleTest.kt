package io.most.app

import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CalendarFutureRuleTest {
    private fun millis(value: String) = Instant.parse(value).toEpochMilli()

    @Test fun weeklyCountKeepsThePastAndRemainingAllDayDates() {
        val rule = "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO;WKST=SU;COUNT=5"
        val first = LocalDate.parse("2026-02-16")
        val split = first.plusWeeks(4)
        fun utc(date: LocalDate) = date.atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli()
        val remainder = calendarFutureRule(rule, utc(first), utc(split), ZoneOffset.UTC, allDay = true)
        assertEquals("FREQ=WEEKLY;INTERVAL=2;BYDAY=MO;WKST=SU;COUNT=2", remainder?.past)
        assertEquals("FREQ=WEEKLY;INTERVAL=2;BYDAY=MO;WKST=SU;COUNT=3", remainder?.remaining)
        val past = generateSequence(first) { it.plusWeeks(2) }.take(remainder!!.past!!.substringAfter("COUNT=").toInt()).toList()
        val future = generateSequence(split) { it.plusWeeks(2) }.take(remainder.remaining.substringAfter("COUNT=").toInt()).toList()
        assertEquals(listOf("2026-02-16", "2026-03-02", "2026-03-16", "2026-03-30", "2026-04-13"),
            (past + future).map { it.toString() })
        assertEquals(CalendarFutureRule(null, rule),
            calendarFutureRule(rule, utc(first), utc(first), ZoneOffset.UTC, allDay = true))
        assertNull(calendarFutureRule(rule, utc(first), utc(first.plusWeeks(3)), ZoneOffset.UTC, allDay = true))
    }

    @Test fun weeklyWallClockSurvivesSpringOffsetChange() {
        val zone = ZoneId.of("America/Toronto")
        val first = millis("2026-03-02T14:00:00Z")
        val split = millis("2026-03-09T13:00:00Z")
        val rule = "FREQ=WEEKLY;BYDAY=MO;WKST=MO;UNTIL=20260412T235959Z"
        val rules = calendarFutureRule(rule, first, split, zone, allDay = false)
        assertEquals(CalendarFutureRule("FREQ=WEEKLY;BYDAY=MO;WKST=MO;UNTIL=20260309T125959Z", rule), rules)
        val untilFormat = java.time.format.DateTimeFormatter.ofPattern("yyyyMMdd'T'HHmmssX")
        fun visibleStarts(anchor: Long, rrule: String): List<String> {
            val end = Instant.from(untilFormat.parse(rrule.substringAfter("UNTIL=")))
            return generateSequence(Instant.ofEpochMilli(anchor).atZone(zone)) { it.plusWeeks(1) }
                .takeWhile { it.toInstant() <= end }.map { it.toInstant().toString() }.toList()
        }
        assertEquals(visibleStarts(first, rule), visibleStarts(first, rules!!.past!!) + visibleStarts(split, rules.remaining))
        assertNull(calendarFutureRule(rule, first, split + 3_600_000, zone, allDay = false))
        assertNull(calendarFutureRule("FREQ=WEEKLY;BYDAY=MO;COUNT=5", first, split, zone, allDay = false))
        assertNull(calendarFutureRule("FREQ=WEEKLY;BYDAY=MO;UNTIL=20260309T125959Z", first, split, zone, allDay = false))
    }

    @Test fun unsupportedPhaseOrRuleIsRejected() {
        val first = millis("2026-02-16T00:00:00Z")
        val next = millis("2026-02-23T00:00:00Z")
        for (rule in listOf("FREQ=WEEKLY;BYDAY=MO,WE", "FREQ=WEEKLY;BYDAY=TU",
            "FREQ=WEEKLY;WKST=XX", "FREQ=MONTHLY", "FREQ=WEEKLY;COUNT=1",
            "FREQ=WEEKLY;UNTIL=20260230", "FREQ=WEEKLY;INTERVAL=0")) {
            assertNull(rule, calendarFutureRule(rule, first, next, ZoneOffset.UTC, allDay = true))
        }
        val zone = ZoneId.of("America/Toronto")
        assertNull(calendarFutureRule("FREQ=WEEKLY;BYDAY=SU", millis("2026-10-25T05:30:00Z"),
            millis("2026-11-01T05:30:00Z"), zone, allDay = false))
    }
}
