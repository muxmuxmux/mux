package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

internal data class MergedFinderDevices(val devices: List<FinderDeviceSummary>, val access: State<Int>)

@Composable
internal fun rememberMergedFinderDevices(
    api: Api,
    personId: Long?,
    profileId: String,
    shownChannels: List<PersonChannel>,
    accountIds: List<String>,
): MergedFinderDevices {
    val channels = shownChannels.filter {
        it.id > 0 && it.network.isFinderNetwork() && !it.archiveReadOnly &&
            (accountIds.isEmpty() || it.accountId in accountIds)
    }
    val enabled = personId != null && personId > 0 && channels.isNotEmpty()
    val access = rememberMapLocationAccess(api, enabled, protectSources = true)
    val finder = rememberFinderDevices(api, profileId, enabled = enabled, personId = personId, sharedAccess = access)
    return MergedFinderDevices(scopedMergedFinderDevices(finder.devices, personId, channels), access)
}

internal fun scopedMergedFinderDevices(
    devices: List<FinderDeviceSummary>,
    personId: Long?,
    channels: List<PersonChannel>,
): List<FinderDeviceSummary> {
    if (personId == null || personId <= 0) return emptyList()
    val byId = channels.associateBy(PersonChannel::id)
    return devices.filter { device ->
        val channel = byId[device.conversationId]
        device.personId == personId && device.conversationId > 0 && channel != null && !channel.archiveReadOnly &&
            device.provider.isFinderNetwork() && device.provider == channel.network && device.accountId == channel.accountId
    }.distinctBy(FinderDeviceSummary::conversationId)
}

/** A saved Finder observation is a display row only. Message cursors and actions use TimelineEntry. */
internal sealed interface MergedPersonHistoryRow {
    val key: String
    val ts: Long

    data class Entry(val entry: TimelineEntry, val newerMessageTs: Long?) : MergedPersonHistoryRow {
        override val key = personTimelineKey(entry)
        override val ts = entry.ts
    }

    data class Finder(val device: FinderDeviceSummary, val observation: FinderStatusObservation) : MergedPersonHistoryRow {
        override val ts = observation.recordedAt
        override val key = "finder:${device.conversationId}:${ts}:${observation.lastSeenAt}:${observation.status}"
    }
}

/** Oldest first, matching the loaded page. Find-device statuses don't extend a partial message page. */
internal fun mergedPersonHistoryRows(
    entries: List<TimelineEntry>,
    finder: List<FinderDeviceSummary>,
    hasOlder: Boolean,
): List<MergedPersonHistoryRow> {
    val oldest = entries.firstOrNull()?.ts.takeIf { hasOlder }
    val observations = finder.flatMap { device ->
        device.statusTimeline().filter { oldest == null || it.recordedAt >= oldest }.map {
            MergedPersonHistoryRow.Finder(device, it)
        }
    }
    val messages = entries.mapIndexed { index, entry -> MergedPersonHistoryRow.Entry(entry, entries.getOrNull(index + 1)?.ts) }
    return (messages + observations).sortedBy(MergedPersonHistoryRow::ts)
}

@Composable
internal fun MergedFinderObservationRow(row: MergedPersonHistoryRow.Finder, onOpen: () -> Unit) {
    val device = row.device
    val provider = FinderProvider.fromNetwork(device.provider) ?: return
    Surface(onClick = onOpen, modifier = Modifier.widthIn(max = 480.dp),
        shape = MaterialTheme.shapes.medium, color = MaterialTheme.colorScheme.surfaceVariant) {
        Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Text(device.name.ifBlank { provider.label }, style = MaterialTheme.typography.bodyMedium)
            Text("${provider.label} · ${finderReportedStatus(row.observation.status)}", style = MaterialTheme.typography.bodySmall)
            FinderObservationTimes(row.observation.recordedAt, row.observation.lastSeenAt)
        }
    }
}
