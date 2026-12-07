package io.most.app

import java.time.Instant
import java.time.ZoneId
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.time.temporal.ChronoUnit

internal data class CalendarFutureRule(val past: String?, val remaining: String)

// Only rules that can be re-anchored without changing their recurrence phase.
internal fun calendarFutureRule(rule: String, first: Long, cut: Long, zone: ZoneId, allDay: Boolean): CalendarFutureRule? {
    if (cut < first || first % 1000 != 0L || cut % 1000 != 0L) return null
    val fields = linkedMapOf<String, String>()
    for (part in rule.split(';')) {
        val key = part.substringBefore('=')
        val value = part.substringAfter('=', "")
        if (key !in setOf("FREQ", "INTERVAL", "COUNT", "UNTIL", "BYDAY", "WKST") || value.isEmpty() ||
            fields.put(key, value) != null) return null
    }
    val period = when (fields["FREQ"]) {
        "DAILY" -> 1
        "WEEKLY" -> 7
        else -> return null
    }
    val interval = fields["INTERVAL"]?.let { it.toIntOrNull()?.takeIf { n -> n > 0 } ?: return null } ?: 1
    val start = Instant.ofEpochMilli(first).atZone(zone).toLocalDateTime()
    val selected = Instant.ofEpochMilli(cut).atZone(zone).toLocalDateTime()
    if (start.toLocalTime() != selected.toLocalTime() ||
        zone.rules.getValidOffsets(start).size != 1 || zone.rules.getValidOffsets(selected).size != 1) return null
    val weekdays = listOf("MO", "TU", "WE", "TH", "FR", "SA", "SU")
    if (fields["WKST"]?.let { it !in weekdays } == true) return null
    if (fields["BYDAY"]?.let { period != 7 || it != weekdays[start.dayOfWeek.value - 1] } == true) return null
    val days = ChronoUnit.DAYS.between(start.toLocalDate(), selected.toLocalDate())
    val step = period.toLong() * interval
    if (days % step != 0L) return null

    val utcFormat = DateTimeFormatter.ofPattern("uuuuMMdd'T'HHmmss'Z'")
        .withResolverStyle(java.time.format.ResolverStyle.STRICT)
    val until = fields["UNTIL"]
    if (until != null) {
        val includesCut = try {
            if (until.length == 8) {
                allDay && selected.toLocalDate() <= LocalDate.parse(until, DateTimeFormatter.BASIC_ISO_DATE)
            } else {
                val cutoff = LocalDateTime.parse(until, utcFormat)
                cut <= cutoff.toInstant(ZoneOffset.UTC).toEpochMilli()
            }
        } catch (_: DateTimeParseException) {
            false
        }
        if (!includesCut) return null
    }
    fun serialize(values: Map<String, String>) = values.entries.joinToString(";") { (key, value) -> "$key=$value" }
    val count = fields["COUNT"]
    if (count == null) {
        if (first == cut) return CalendarFutureRule(null, rule)
        val before = Instant.ofEpochMilli(cut).minusSeconds(1).atOffset(ZoneOffset.UTC)
        fields["UNTIL"] = if (allDay) before.toLocalDate().format(DateTimeFormatter.BASIC_ISO_DATE)
            else before.format(utcFormat)
        return CalendarFutureRule(serialize(fields), rule)
    }
    if (until != null) return null
    val total = count.toIntOrNull()?.takeIf { it > 0 } ?: return null
    if (first == cut) return CalendarFutureRule(null, rule)
    // Across offset changes a local recurrence can skip a nonexistent wall time.
    // The number of elapsed calendar days then cannot establish the remaining COUNT.
    if (!zone.rules.isFixedOffset) return null
    val elapsed = days / step
    if (elapsed <= 0 || elapsed >= total) return null
    return CalendarFutureRule(
        serialize(fields + ("COUNT" to elapsed.toString())),
        serialize(fields + ("COUNT" to (total - elapsed).toString())),
    )
}
