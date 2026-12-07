package io.most.shared

import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

@Composable
internal fun DayDivider(timestamp: Long, now: Long, announceFullDate: Boolean = false) {
    val label = friendlyDay(timestamp, now)
    val dateHeading = if (announceFullDate) Modifier.clearAndSetSemantics {
        heading()
        contentDescription = "$label, ${fullCalendarDay(timestamp)}"
    } else Modifier.semantics { heading() }
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(label, style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(end = 8.dp).then(dateHeading))
        HorizontalDivider(Modifier.weight(1f), color = MaterialTheme.colorScheme.outlineVariant)
    }
}

/** The first visible row of each day in oldest-first timeline order. */
internal fun <T, K> chatDayStarts(
    rows: List<T>, key: (T) -> K, timestamp: (T) -> Long?,
    localDay: (Long) -> Long = { localParts(it).epochDay },
): Map<K, Long> = buildMap {
    var previousDay: Long? = null
    for (row in rows) {
        val ts = timestamp(row)?.takeIf { it > 0 } ?: continue
        val day = localDay(ts)
        if (day != previousDay) put(key(row), ts)
        previousDay = day
    }
}

@Composable
internal fun ChatDayDivider(timestamp: Long?) {
    if (timestamp != null) DayDivider(timestamp, MinuteClock.now, announceFullDate = true)
}
