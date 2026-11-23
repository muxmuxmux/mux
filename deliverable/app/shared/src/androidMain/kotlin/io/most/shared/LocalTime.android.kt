package io.most.shared

import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZoneOffset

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

actual fun nowMillis(): Long = System.currentTimeMillis()
