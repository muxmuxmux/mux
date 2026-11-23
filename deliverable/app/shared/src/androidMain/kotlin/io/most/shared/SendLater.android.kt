package io.most.shared

import java.time.Instant
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZoneOffset

actual fun localDateTimeMillis(utcDayMillis: Long, hour: Int, minute: Int): Long {
    val day = Instant.ofEpochMilli(utcDayMillis).atZone(ZoneOffset.UTC).toLocalDate()
    return day.atTime(LocalTime.of(hour, minute)).atZone(ZoneId.systemDefault()).toInstant().toEpochMilli()
}

actual fun sendLaterNow(): Long = System.currentTimeMillis()
