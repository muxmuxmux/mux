package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.absoluteOffset
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlin.math.roundToInt

internal fun FinderDeviceSummary.savedMapPoint(): MapPoint? =
    location?.takeIf { it.lat in -90.0..90.0 && it.lng in -180.0..180.0 }?.let { MapPoint(it.lat, it.lng) }

internal fun finderMapLayerOn(target: Long?, choice: Boolean?): Boolean = choice ?: (target != null)

internal fun FinderDevicesState.visibleOnMap(mineOnly: Boolean): FinderDevicesState =
    if (mineOnly) copy(devices = devices.filter { it.inMyProfile }) else this

internal fun FinderDevicesState.mapNotice(focused: Boolean): String? = when {
    loading -> if (focused) "Loading saved device location…" else null
    failed -> if (focused) "Couldn’t load this device" else "Couldn’t load saved devices"
    devices.any { it.savedMapPoint() != null } -> null
    !focused -> "No device locations saved"
    devices.isEmpty() -> "This device is unavailable in the active profile"
    else -> "This device no longer has a saved location"
}

internal data class FinderMapMarker(val point: Offset, val devices: List<FinderDeviceSummary>)

internal fun finderMapMarkers(
    devices: List<FinderDeviceSummary>, projection: MapProjection, spacing: Float,
): List<FinderMapMarker> {
    data class Cluster(val point: Offset, val devices: MutableList<FinderDeviceSummary>)
    val clusters = mutableListOf<Cluster>()
    for (device in devices.distinctBy { it.conversationId }) {
        val saved = device.savedMapPoint() ?: continue
        val (x, y) = projection.point(saved.lat, saved.lon)
        if (x !in 0.0..projection.width || y !in 0.0..projection.height) continue
        val point = Offset(x.toFloat(), y.toFloat())
        val cluster = clusters.firstOrNull { (it.point - point).getDistanceSquared() < spacing * spacing }
        if (cluster == null) clusters.add(Cluster(point, mutableListOf(device))) else cluster.devices.add(device)
    }
    return clusters.map { FinderMapMarker(it.point, it.devices) }
}

@Composable
internal fun FinderMapPins(
    api: Api, devices: List<FinderDeviceSummary>, camera: GeoCamera, onSelect: (List<Long>) -> Unit, modifier: Modifier = Modifier,
) {
    if (devices.isEmpty()) return
    val density = LocalDensity.current
    val faceDp = mapPersonDp(camera.zoom)
    val faceSize = faceDp.roundToInt().coerceAtLeast(1)
    val touchRadius = mapAvatarTouchRadius(faceDp, 1f)
    val accent = MaterialTheme.colorScheme.primary
    val frame = faceStyle(null)
    BoxWithConstraints(modifier) {
        val projection = remember(camera, maxWidth, maxHeight, density) {
            with(density) { MapProjection(camera, 256.dp.toPx().toDouble(), maxWidth.toPx().toDouble(), maxHeight.toPx().toDouble()) }
        }
        val half = with(density) { touchRadius.dp.toPx() }
        val markers = remember(devices, projection, half) { finderMapMarkers(devices, projection, half * 2) }
        for (marker in markers) key(marker.devices.first().conversationId) {
            val only = marker.devices.singleOrNull()
            val label = only?.let { "${it.name} · ${networkLabel(it.provider)}" } ?: "${marker.devices.size} saved devices"
            Box(
                Modifier.absoluteOffset { IntOffset((marker.point.x - half).roundToInt(), (marker.point.y - half).roundToInt()) }
                    .size((touchRadius * 2).dp).semantics { contentDescription = label }
                    .clickable(onClickLabel = "Show saved device location") { onSelect(marker.devices.map { it.conversationId }) },
                contentAlignment = Alignment.Center,
            ) {
                Canvas(Modifier.matchParentSize()) {
                    drawMapAvatarFrame(center, faceDp.dp.toPx(), this.density, accent, frame)
                }
                if (only != null && only.avatar.isNotBlank()) {
                    Avatar(only.name, network = "", avatarUri = only.avatar, api = api, size = faceSize)
                } else {
                    Box(
                        Modifier.size(faceDp.dp).clip(CircleShape).background(MaterialTheme.colorScheme.tertiaryContainer),
                        contentAlignment = Alignment.Center,
                    ) {
                        if (only != null) NetworkIcon(only.provider, (faceDp * 0.62f).roundToInt())
                        else Text(marker.devices.size.toString(), style = MaterialTheme.typography.labelMedium)
                    }
                }
            }
        }
    }
}

@Composable
internal fun FinderMapSelection(devices: List<FinderDeviceSummary>, onOpen: (Long, String) -> Unit, onClose: () -> Unit) {
    if (devices.isEmpty()) return
    val accounts = LocalAccounts.current
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text(if (devices.size == 1) "Saved device location" else "Saved device locations") },
        text = {
            Column(Modifier.heightIn(max = 360.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(12.dp)) {
                for (device in devices) key(device.conversationId) {
                    Column {
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                            NetworkIcon(device.provider, 20)
                            Text(device.name, style = MaterialTheme.typography.titleMedium)
                        }
                        Text(networkWithAccount(accounts, device.provider, device.accountId))
                        FinderObservationTimes(device.recordedAt, device.lastSeenAt)
                        TextButton(onClick = { onClose(); onOpen(device.conversationId, device.name) }) { Text("Open device chat") }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onClose) { Text("Close") } },
    )
}
