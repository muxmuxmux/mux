package io.most.shared

import android.text.format.DateUtils
import java.text.DateFormat
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZoneOffset
import java.util.Date

actual fun localTimeOf(nowMs: Long, plusDays: Int, hour: Int, minute: Int): Long {
    val zone = ZoneId.systemDefault()
    val date = Instant.ofEpochMilli(nowMs).atZone(zone).toLocalDate().plusDays(plusDays.toLong())
    return date.atTime(LocalTime.of(hour, minute)).atZone(zone).toInstant().toEpochMilli()
}

actual fun localHourOf(ms: Long): Int = Instant.ofEpochMilli(ms).atZone(ZoneId.systemDefault()).hour

actual fun localDayOfWeek(ms: Long): Int = Instant.ofEpochMilli(ms).atZone(ZoneId.systemDefault()).dayOfWeek.value

actual fun localDateTime(utcDateMs: Long, hour: Int, minute: Int): Long {
    val date = Instant.ofEpochMilli(utcDateMs).atZone(ZoneOffset.UTC).toLocalDate()
    return date.atTime(LocalTime.of(hour, minute)).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()
}

actual fun formatReminderTime(ms: Long): String {
    val time = DateFormat.getTimeInstance(DateFormat.SHORT).format(Date(ms))
    return when {
        DateUtils.isToday(ms) -> "today $time"
        DateUtils.isToday(ms - DateUtils.DAY_IN_MILLIS) -> "tomorrow $time"
        else -> DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(ms))
    }
}

actual fun nowMillis(): Long = System.currentTimeMillis()
