package io.most.shared

// Local wall-clock helpers for reminder times (views.md "Reminders and snooze").

/** The local time [plusDays] days after [nowMs]'s date, at [hour]:[minute]. */
expect fun localTimeOf(nowMs: Long, plusDays: Int, hour: Int, minute: Int): Long

/** The local hour of day (0–23) at [ms]. */
expect fun localHourOf(ms: Long): Int

/** The local ISO day of week at [ms]: 1 is Monday, 7 is Sunday. */
expect fun localDayOfWeek(ms: Long): Int

/** A date picker's day ([utcDateMs], UTC midnight) at local [hour]:[minute]. */
expect fun localDateTime(utcDateMs: Long, hour: Int, minute: Int): Long

/** "tomorrow 9:00"-style text for a reminder time. */
expect fun formatReminderTime(ms: Long): String

/** The current time in milliseconds. */
expect fun nowMillis(): Long
