package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.delay

private const val FinderLiveWindowMs = 5 * 60_000L

internal fun FinderDeviceSummary.savedMapPoint(): MapPoint? =
    location?.takeIf { !locationDisabled && it.lat in -90.0..90.0 && it.lng in -180.0..180.0 }?.let { MapPoint(it.lat, it.lng) }

internal fun FinderDeviceSummary.locationReportTime(): Long = location?.let {
    if (it.receivedAt > 0) it.observedAt else lastSeenAt
} ?: 0L

private fun FinderDeviceSummary.liveExpiresAt(): Long {
    val reportedAt = locationReportTime()
    return if (source == "provider" && !locationDisabled && location?.current == true && reportedAt in 1..(Long.MAX_VALUE - FinderLiveWindowMs))
        reportedAt + FinderLiveWindowMs else 0L
}

internal fun FinderDeviceSummary.hasLiveLocation(now: Long): Boolean =
    now >= locationReportTime() && now < liveExpiresAt()

/** Update drawing at freshness deadlines without requesting data. */
@Composable
internal fun finderMapTime(devices: List<FinderDeviceSummary>, active: Boolean): Long {
    var time by remember(devices, active) { mutableLongStateOf(nowMillis()) }
    LaunchedEffect(devices, active) {
        if (!active) return@LaunchedEffect
        while (true) {
            time = nowMillis()
            val next = devices.asSequence().flatMap { device ->
                val liveEnd = device.liveExpiresAt()
                sequenceOf(if (liveEnd > 0) device.locationReportTime() else 0L, liveEnd)
            }.filter { it > time }.minOrNull() ?: break
            delay((next - time).coerceAtLeast(1L))
        }
    }
    return time
}

internal fun FinderDevicesState.visibleOnMap(mineOnly: Boolean): List<FinderDeviceSummary> =
    devices.filter { (!mineOnly || it.inMyProfile) && it.personId > 0 && it.mapContact?.id == it.personId && it.savedMapPoint() != null }

internal fun FinderDevicesState.focusNotice(mineOnly: Boolean): String? = when {
    loading -> "Loading device location…"
    visibleOnMap(mineOnly).isNotEmpty() -> null
    failed -> "Couldn’t load this device"
    devices.isEmpty() -> "This device is unavailable in the active profile"
    mineOnly && devices.singleOrNull()?.inMyProfile == false -> "Turn off Mine only to show this device"
    devices.singleOrNull()?.locationDisabled == true -> "The Find service has disabled location for this device"
    devices.none { it.savedMapPoint() != null } -> "This device has no saved location"
    else -> "This device’s location is hidden from the Map"
}

internal fun FinderDeviceSummary.contactMapMarker(now: Long): GraphMapPerson? {
    if (conversationId <= 0) return null
    val contact = mapContact?.takeIf { it.id == personId && it.id > 0 } ?: return null
    val point = savedMapPoint() ?: return null
    return GraphMapPerson(id = contact.id, name = contact.name.ifBlank { name }, avatar = contact.avatar,
        lat = point.lat, lon = point.lon, markerId = "observation/$conversationId",
        observationId = conversationId, observationLive = hasLiveLocation(now), precision = "reported")
}

internal fun finderContactMarkers(devices: List<FinderDeviceSummary>, now: Long): Map<String, GraphMapPerson> =
    devices.asSequence().mapNotNull { it.contactMapMarker(now) }.associateBy { it.stableKey }

internal fun FinderDeviceSummary.modelLabel(): String? =
    modelName.takeIf { it.isNotBlank() && !it.equals(name, ignoreCase = true) }

internal fun FinderDeviceSummary.observationDetail(accounts: List<Account>): MapLocationDetail? {
    val point = savedMapPoint() ?: return null
    val account = networkWithAccount(accounts, provider, accountId)
    return MapLocationDetail(name, listOfNotNull(modelLabel(), account).joinToString(" · "),
        MapsTarget(lat = point.lat, lng = point.lon, label = name))
}

@Composable
internal fun FinderLocationStatus(device: FinderDeviceSummary, live: Boolean) {
    val style = MaterialTheme.typography.bodySmall
    if (live) Text("Live", color = LiveGreen, style = style)
    if (device.source == "manual") {
        Text("Saved manually", style = style)
        FinderObservationTimes(device.recordedAt, device.lastSeenAt)
    } else {
        val reportedAt = device.locationReportTime()
        if (reportedAt > 0) FriendlyTime(reportedAt, style = style, prefix = if (live) "Reported " else "Last reported ")
        else Text("Report time unavailable", style = style)
    }
}
