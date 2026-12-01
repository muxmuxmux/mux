package io.most.shared

internal data class HubDayDivider(val day: Long, val timestamp: Long)

/** Headers keyed by the first ordinary row of each represented day, in the existing hub order. */
internal fun hubDayDividers(
    rows: List<Thread>,
    isLifted: (Thread) -> Boolean = { false },
    localDay: (Long) -> Long = { localParts(it).epochDay },
): Map<String, HubDayDivider> = buildMap {
    val seen = mutableSetOf<Long>()
    for (row in rows) {
        val timestamp = row.lastActivityTs
        if (timestamp <= 0 || (row.reminder?.firedTs ?: 0) > timestamp || isLifted(row)) continue
        val day = localDay(timestamp)
        if (seen.add(day)) put(row.id, HubDayDivider(day, timestamp))
    }
}
