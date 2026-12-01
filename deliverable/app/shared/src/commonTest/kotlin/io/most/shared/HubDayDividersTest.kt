package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class HubDayDividersTest {
    private val hour = 3_600_000L
    private val day = 24 * hour

    private fun thread(id: String, ts: Long) = Thread(id = id, lastActivityTs = ts)

    private fun localDay(ts: Long) = (ts - 6 * hour) / day

    @Test
    fun labelsOnlyRepresentedLocalDays() {
        val newest = thread("newest", 10 * day + 7 * hour)
        val sameNewestLocalDay = thread("same-day", 10 * day + 6 * hour)
        val older = thread("older", 10 * day + hour)
        val sameOlderDayAcrossUtcMidnight = thread("same-older-day", 9 * day + 23 * hour)
        val acrossGap = thread("across-gap", 5 * day + 12 * hour)

        val dividers = hubDayDividers(
            listOf(newest, sameNewestLocalDay, older, sameOlderDayAcrossUtcMidnight, acrossGap),
            localDay = ::localDay,
        )

        assertEquals(listOf("newest", "older", "across-gap"), dividers.keys.toList())
        assertEquals(listOf(10L, 9L, 5L), dividers.values.map { it.day })
        assertEquals(older.lastActivityTs, dividers.getValue("older").timestamp)
    }

    @Test
    fun onlyTheFirstOccurrenceOfEachDateGetsAHeading() {
        val rows = listOf(
            thread("blast:1", 9 * day + 12 * hour),
            thread("newer", 10 * day + 12 * hour),
            thread("same-date-as-blast", 9 * day + 8 * hour),
        )

        assertEquals(
            listOf("blast:1", "newer"),
            hubDayDividers(rows, localDay = ::localDay).keys.toList(),
        )
    }

    @Test
    fun promotedAndUndatedRowsDoNotCreateHeadings() {
        val rows = listOf(
            thread("lifted", 9 * day + 13 * hour),
            thread("raised", 8 * day + 10 * hour).copy(reminder = ReminderInfo(firedTs = 10 * day)),
            thread("undated", 0),
            thread("ordinary", 9 * day + 10 * hour).copy(reminder = ReminderInfo(firedTs = 9 * day)),
        )
        val isLifted: (Thread) -> Boolean = { it.id == "lifted" }

        assertEquals(listOf("ordinary"), hubDayDividers(rows, isLifted, ::localDay).keys.toList())
        assertTrue(hubDayDividers(rows.dropLast(1), isLifted, ::localDay).isEmpty())
        assertTrue(hubDayDividers(emptyList(), localDay = ::localDay).isEmpty())
    }
}
