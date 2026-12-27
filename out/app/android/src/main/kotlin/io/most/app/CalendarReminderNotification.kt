package io.most.app

import io.most.shared.calendarDate
import io.most.shared.localParts
import io.most.shared.long
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** Display identity for an occurrence, independent of its scheduled reminder offsets. */
internal data class CalendarReminderOccurrence(val itemId: Long, val start: Long, val profileId: String) {
    val notificationTag: String get() = "calendar-reminder/$itemId/$start/$profileId"

    fun countdownTarget(allDay: Boolean, now: Long): Long? = start.takeIf { !allDay && it > now }

    fun startLabel(allDay: Boolean, now: Long): String {
        val day = calendarDate(start, now)
        if (allDay) return "All day · $day"
        val local = localParts(start)
        val clock = "${local.hour}:${local.minute.toString().padStart(2, '0')}"
        return "Scheduled for $day at $clock"
    }

    companion object {
        fun from(event: JsonObject): CalendarReminderOccurrence? {
            val itemId = event.long("item_id")?.takeIf { it > 0 } ?: return null
            val start = event.long("start_ts")?.takeIf { it > 0 } ?: return null
            val profileId = (event["profile_id"] as? JsonPrimitive)?.takeIf { it.isString }?.content
                ?.takeIf { it.isNotBlank() } ?: return null
            return CalendarReminderOccurrence(itemId, start, profileId)
        }
    }
}
