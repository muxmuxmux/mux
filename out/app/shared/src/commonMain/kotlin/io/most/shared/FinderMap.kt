package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.vector.ImageVector
import kotlinx.coroutines.delay

private const val FinderLiveWindowMs = 15 * 60_000L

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
    return GraphMapPerson(id = contact.id, name = contact.name.ifBlank { name }, avatar = avatar,
        lat = point.lat, lon = point.lon, markerId = "observation/$conversationId",
        observationId = conversationId, observationLive = hasLiveLocation(now), precision = "reported",
        avatarFallback = deviceAvatar())
}

internal fun FinderDeviceSummary.modelLabel(): String? =
    modelName.takeIf { it.isNotBlank() && !it.equals(name, ignoreCase = true) }

internal fun FinderDeviceSummary.observationDetail(accounts: List<Account>): MapLocationDetail? {
    val point = savedMapPoint() ?: return null
    val account = networkWithAccount(accounts, provider, accountId)
    return MapLocationDetail(name, listOfNotNull(mapTypeLabel(), account).joinToString(" · "),
        MapsTarget(lat = point.lat, lng = point.lon, label = name))
}

@Composable
internal fun FinderLocationStatus(device: FinderDeviceSummary, live: Boolean) {
    val style = MaterialTheme.typography.bodySmall
    if (device.locationDisabled) {
        Text("Location disabled by the Find service", style = style)
        return
    }
    if (device.savedMapPoint() == null) {
        Text("No saved location", style = style)
        return
    }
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

internal enum class FinderMapDeviceKind(val label: String? = null) {
    IPhone("iPhone"), Phone("Phone"), Tablet("Tablet"), Laptop("Computer"), Desktop("Desktop"),
    Watch("Watch"), Earbuds("Earbuds"), Tag("Tracker"), Unknown,
}

private fun appleDeviceKind(value: String): FinderMapDeviceKind? = when {
    value.startsWith("iphone") -> FinderMapDeviceKind.IPhone
    value.startsWith("ipad") -> FinderMapDeviceKind.Tablet
    value.startsWith("macbook") -> FinderMapDeviceKind.Laptop
    value.startsWith("imac") || value.startsWith("macmini") || value.startsWith("macstudio") ||
        value.startsWith("macpro") || value.startsWith("macdesktop") -> FinderMapDeviceKind.Desktop
    value.startsWith("airpods") -> FinderMapDeviceKind.Earbuds
    value.startsWith("applewatch") || value.startsWith("watch") -> FinderMapDeviceKind.Watch
    value.startsWith("airtag") -> FinderMapDeviceKind.Tag
    else -> null
}

internal fun FinderDeviceSummary.mapDeviceKind(): FinderMapDeviceKind {
    val type = deviceType.trim().lowercase().filter(Char::isLetterOrDigit)
    val model = modelName.trim().lowercase().filter(Char::isLetterOrDigit)
    return appleDeviceKind(type) ?: appleDeviceKind(model) ?: when (type) {
        "phone", "mobile", "smartphone" -> FinderMapDeviceKind.Phone
        "tablet" -> FinderMapDeviceKind.Tablet
        "mac", "laptop", "computer", "notebook" -> FinderMapDeviceKind.Laptop
        "desktop" -> FinderMapDeviceKind.Desktop
        "headphones", "earbuds" -> FinderMapDeviceKind.Earbuds
        "tracker", "tag" -> FinderMapDeviceKind.Tag
        else -> FinderMapDeviceKind.Unknown
    }
}

internal fun FinderDeviceSummary.mapTypeLabel(): String? = modelLabel()
    ?: mapDeviceKind().label?.takeUnless { it.equals(name, ignoreCase = true) }

/** Use recognizable imagery from device metadata, including legacy rows with only a model name. */
internal fun FinderDeviceSummary.deviceAvatar(): ImageVector = when (mapDeviceKind()) {
    FinderMapDeviceKind.IPhone, FinderMapDeviceKind.Phone -> FinderAvatarGlyphs.Phone
    FinderMapDeviceKind.Tablet -> FinderAvatarGlyphs.Tablet
    FinderMapDeviceKind.Laptop -> FinderAvatarGlyphs.Computer
    FinderMapDeviceKind.Desktop -> FinderAvatarGlyphs.Desktop
    FinderMapDeviceKind.Watch -> FinderAvatarGlyphs.Watch
    FinderMapDeviceKind.Earbuds -> FinderAvatarGlyphs.Earbuds
    FinderMapDeviceKind.Tag -> FinderAvatarGlyphs.Tag
    FinderMapDeviceKind.Unknown -> MapGlyph
}

private object FinderAvatarGlyphs {
    val Phone = glyph("find_device_phone") {
        stroked {
            moveTo(8f, 3f); lineTo(16f, 3f); lineTo(16f, 21f); lineTo(8f, 21f); close()
            moveTo(11f, 17.5f); lineTo(13f, 17.5f)
        }
    }
    val Tablet = glyph("find_device_tablet") {
        stroked {
            moveTo(4f, 5f); lineTo(20f, 5f); lineTo(20f, 19f); lineTo(4f, 19f); close()
            moveTo(17f, 11f); lineTo(17f, 13f)
        }
    }
    val Computer = glyph("find_device_computer") {
        stroked {
            moveTo(5f, 5f); lineTo(19f, 5f); lineTo(19f, 16f); lineTo(5f, 16f); close()
            moveTo(3f, 18.5f); lineTo(21f, 18.5f)
        }
    }
    val Desktop = glyph("find_device_desktop") {
        stroked {
            moveTo(3f, 4f); lineTo(21f, 4f); lineTo(21f, 16f); lineTo(3f, 16f); close()
            moveTo(12f, 16f); lineTo(12f, 20f)
            moveTo(8f, 20f); lineTo(16f, 20f)
        }
    }
    val Watch = glyph("find_device_watch") {
        stroked {
            moveTo(9f, 3f); lineTo(8f, 7f); lineTo(16f, 7f); lineTo(15f, 3f)
            moveTo(8f, 17f); lineTo(9f, 21f); lineTo(15f, 21f); lineTo(16f, 17f)
            moveTo(6f, 7f); lineTo(18f, 7f); lineTo(18f, 17f); lineTo(6f, 17f); close()
            moveTo(12f, 9.5f); lineTo(12f, 12.5f); lineTo(14f, 12.5f)
        }
    }
    val Tag = glyph("find_device_tag") {
        stroked {
            moveTo(20f, 12f); curveTo(20f, 16.4f, 16.4f, 20f, 12f, 20f)
            curveTo(7.6f, 20f, 4f, 16.4f, 4f, 12f)
            curveTo(4f, 7.6f, 7.6f, 4f, 12f, 4f)
            curveTo(16.4f, 4f, 20f, 7.6f, 20f, 12f); close()
        }
    }
    val Earbuds = glyph("find_device_earbuds") {
        stroked {
            moveTo(5f, 11f); lineTo(5f, 17f); lineTo(8f, 17f); lineTo(8f, 8f)
            curveTo(8f, 4f, 2f, 4f, 2f, 8f); curveTo(2f, 10f, 3.5f, 11f, 5f, 11f)
            moveTo(19f, 11f); lineTo(19f, 17f); lineTo(16f, 17f); lineTo(16f, 8f)
            curveTo(16f, 4f, 22f, 4f, 22f, 8f); curveTo(22f, 10f, 20.5f, 11f, 19f, 11f)
        }
    }
}
