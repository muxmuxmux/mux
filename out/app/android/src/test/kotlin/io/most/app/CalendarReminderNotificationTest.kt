package io.most.app

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.time.LocalDateTime
import java.time.ZoneId

class CalendarReminderNotificationTest {
    private val start = LocalDateTime.of(2026, 12, 22, 15, 0)
        .atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()

    private fun event(itemId: Long = 42, startTs: Long = start, profileId: String = "work", minutes: Int = 60) =
        buildJsonObject {
            put("item_id", itemId)
            put("start_ts", startTs)
            put("profile_id", profileId)
            put("minutes", minutes)
        }

    @Test
    fun countdownUsesScheduledStartWhenSixtyMinuteReminderArrivesTwentyFourMinutesBeforeStart() {
        val event = requireNotNull(CalendarReminderOccurrence.from(event()))
        val now = start - 24 * 60_000L
        assertEquals(24 * 60_000L, requireNotNull(event.countdownTarget(false, now)) - now)
        assertEquals("Scheduled for Dec 22 at 15:00", event.startLabel(false, now))
        assertEquals(event.startLabel(false, now), event.startLabel(false, start + 60_000L))
        assertNull(event.countdownTarget(false, start))
        assertNull(event.countdownTarget(false, start + 60_000L))
        assertNull(event.countdownTarget(true, now))
        assertEquals("All day · Dec 22", event.startLabel(true, now))
    }

    @Test
    fun scheduledOffsetsTargetSameSlotEvenAfterDismissal() {
        val first = requireNotNull(CalendarReminderOccurrence.from(event(minutes = 60)))
        val next = requireNotNull(CalendarReminderOccurrence.from(event(minutes = 15)))
        val last = requireNotNull(CalendarReminderOccurrence.from(event(minutes = 0)))
        val visible = mutableMapOf(first.notificationTag to 60)

        assertEquals(60, visible.put(next.notificationTag, 15))
        assertEquals(1, visible.size)
        assertEquals(15, visible.remove(next.notificationTag))
        assertNull(visible.put(last.notificationTag, 0))
        assertEquals(1, visible.size)
    }

    @Test
    fun occurrenceIdentitySeparatesReusedIdsRecurrencesAndDeliveringProfiles() {
        val original = requireNotNull(CalendarReminderOccurrence.from(event())).notificationTag
        val distinct = listOf(event(itemId = 65_578), event(startTs = start + 86_400_000L), event(profileId = "personal"))
        for (other in distinct) {
            assertNotEquals(original, requireNotNull(CalendarReminderOccurrence.from(other)).notificationTag)
        }
        assertNull(CalendarReminderOccurrence.from(event(profileId = "")))
    }
}
