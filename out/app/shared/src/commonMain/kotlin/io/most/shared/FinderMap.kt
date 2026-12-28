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
    location?.takeIf { it.lat in -90.0..90.0 && it.lng in -180.0..180.0 }?.let { MapPoint(it.lat, it.lng) }

private fun FinderDeviceSummary.locationExpiresAt(): Long =
    if (source == "provider" && location?.current == true && lastSeenAt in 1..(Long.MAX_VALUE - FinderLiveWindowMs))
        lastSeenAt + FinderLiveWindowMs else 0L

internal fun FinderDeviceSummary.hasLiveLocation(now: Long): Boolean =
    now >= lastSeenAt && now < locationExpiresAt()

/** Let the live indicator expire without another provider or Core request. */
@Composable
internal fun finderMapTime(devices: List<FinderDeviceSummary>, active: Boolean): Long {
    var time by remember(devices, active) { mutableLongStateOf(nowMillis()) }
    LaunchedEffect(devices, active) {
        if (!active) return@LaunchedEffect
        while (true) {
            time = nowMillis()
            val next = devices.asSequence()
                .filter { it.hasLiveLocation(time) }
                .map { it.locationExpiresAt() }.minOrNull() ?: break
            delay((next - time).coerceAtLeast(1L))
        }
    }
    return time
}

internal fun FinderDevicesState.visibleOnMap(mineOnly: Boolean): List<FinderDeviceSummary> =
    devices.filter { (!mineOnly || it.inMyProfile) && it.personId > 0 && it.mapContact?.id == it.personId && it.savedMapPoint() != null }

internal fun FinderDevicesState.focusNotice(mineOnly: Boolean): String? = when {
    loading -> "Loading device location…"
    failed -> "Couldn’t load this device"
    devices.isEmpty() -> "This device is unavailable in the active profile"
    mineOnly && devices.singleOrNull()?.inMyProfile == false -> "Turn off Mine only to show this device"
    devices.none { it.savedMapPoint() != null } -> "This device has no reported location"
    visibleOnMap(mineOnly).isEmpty() -> "This device’s location is hidden from the Map"
    else -> null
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

internal fun FinderDeviceSummary.observationDetail(accounts: List<Account>): MapLocationDetail? {
    val point = savedMapPoint() ?: return null
    return MapLocationDetail(name, networkWithAccount(accounts, provider, accountId),
        MapsTarget(lat = point.lat, lng = point.lon, label = name))
}

@Composable
internal fun FinderLocationStatus(device: FinderDeviceSummary, live: Boolean) {
    val style = MaterialTheme.typography.bodySmall
    if (live) Text("Live", color = LiveGreen, style = style)
    if (device.source == "manual") {
        Text("Saved manually", style = style)
        FinderObservationTimes(device.recordedAt, device.lastSeenAt)
    } else if (device.lastSeenAt > 0) {
        FriendlyTime(device.lastSeenAt, style = style, prefix = if (live) "Reported " else "Last reported ")
    } else {
        Text("Report time unavailable", style = style)
    }
}
