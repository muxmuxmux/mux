package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.absoluteOffset
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.key
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.yield
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.math.floor
import kotlin.math.roundToInt

@Serializable
internal data class MapActivityPoint(val lat: Double, val lon: Double, val label: String, val role: String) {
    val usable: Boolean get() = lat in -90.0..90.0 && lon in -180.0..180.0

    val roleLabel: String get() = when (role) {
        "origin" -> "From"
        "destination" -> "To"
        "current" -> "Last recorded location"
        "stay" -> "Stay"
        else -> "Location"
    }
}

@Serializable
internal data class MapActivity(
    val id: String, val kind: String, val title: String, val status: String,
    val start: Long = 0, val end: Long = 0, val owned: Boolean = false,
    val sourceLabel: String = "", val points: List<MapActivityPoint> = emptyList(),
)

@Serializable
internal data class MapActivityPage(val activities: List<MapActivity> = emptyList(), val nextCursor: String = "")

@Serializable
internal data class MapActivitySource(val conversationId: Long, val itemId: Long)

@Serializable
private data class MapActivitySourceResponse(val source: MapActivitySource)

internal data class MapActivityFilter(val profileId: String, val mineOnly: Boolean, val past: Boolean) {
    fun accepts(activity: MapActivity): Boolean =
        (!mineOnly || activity.owned) && (if (past) activity.status == "past" else activity.status == "upcoming" || activity.status == "recent")
}

/** Past continues through empty pages. Recent yields once a batch can be shown. */
internal suspend fun readMapActivityPages(filter: MapActivityFilter, start: String,
    read: suspend (String) -> MapActivityPage?, onPage: (String, List<MapActivity>, String?) -> Unit): Boolean {
    val visited = HashSet<String>()
    var cursor = start
    while (true) {
        visited += cursor
        val page = read(cursor) ?: return false
        currentCoroutineContext().ensureActive()
        val activities = page.activities.filter(filter::accepts)
        val next = page.nextCursor.takeIf { it.isNotEmpty() && it !in visited }
        onPage(cursor, activities, next)
        if (next == null || (!filter.past && (activities.isNotEmpty() || visited.size >= 4))) return true
        cursor = next
        yield()
    }
}

internal suspend fun Api.mapActivities(filter: MapActivityFilter, cursor: String): MapActivityPage =
    client.request("graph.map.activities", buildJsonObject {
        put("profile_id", filter.profileId)
        put("mine_only", filter.mineOnly)
        put("period", if (filter.past) "past" else "upcoming_recent")
        if (cursor.isNotEmpty()) put("cursor", cursor)
    })

internal suspend fun Api.mapActivitySource(filter: MapActivityFilter, id: String): MapActivitySource? =
    client.request<MapActivitySourceResponse?>("graph.map.activity_source", buildJsonObject {
        put("id", id)
        put("profile_id", filter.profileId)
        put("mine_only", filter.mineOnly)
        put("period", if (filter.past) "past" else "upcoming_recent")
    })?.source?.takeIf { it.conversationId > 0 && it.itemId > 0 }

internal data class MapActivitySegment(val origin: Offset, val destination: Offset)

/** Wrap the shorter longitude interval, so a Pacific flight never crosses the opposite ocean. */
internal fun mapActivitySegments(activity: MapActivity, projection: MapProjection): List<MapActivitySegment> {
    val origin = activity.points.firstOrNull { it.role == "origin" && it.usable } ?: return emptyList()
    val destination = activity.points.firstOrNull { it.role == "destination" && it.usable } ?: return emptyList()
    val (x1, y1) = projection.point(origin.lat, origin.lon)
    val (x2, y2) = projection.point(destination.lat, destination.lon)
    val world = projection.world
    val delta = (x2 - x1 + world / 2).mod(world) - world / 2
    if (delta == 0.0 && y1 == y2) return emptyList()
    if (maxOf(y1, y2) < 0 || minOf(y1, y2) > projection.height) return emptyList()
    val near = x1 + delta
    val first = kotlin.math.ceil(-maxOf(x1, near) / world).toInt()
    val last = floor((projection.width - minOf(x1, near)) / world).toInt()
    return (first..last).map { wrap ->
        val offset = world * wrap
        MapActivitySegment(Offset((x1 + offset).toFloat(), y1.toFloat()), Offset((near + offset).toFloat(), y2.toFloat()))
    }
}

internal data class MapActivityMarker(val id: String, val point: Offset, val activities: List<MapActivity>)

internal fun mapActivityMarkers(activities: List<MapActivity>, projection: MapProjection, spacing: Float): List<MapActivityMarker> {
    data class Cluster(val id: String, val center: Offset, val items: MutableMap<String, MapActivity>)
    val grid = LinkedHashMap<Pair<Int, Int>, Cluster>()
    for (activity in activities) {
        for (point in activity.points) {
            if (!point.usable) continue
            val (x, y) = projection.point(point.lat, point.lon)
            if (x < 0 || y < 0 || x > projection.width || y > projection.height) continue
            val at = Offset(x.toFloat(), y.toFloat())
            val column = floor(x / spacing).toInt()
            val row = floor(y / spacing).toInt()
            var nearby: Cluster? = null
            var distance = Float.POSITIVE_INFINITY
            for (dx in -1..1) for (dy in -1..1) {
                val check = grid[(column + dx) to (row + dy)] ?: continue
                val delta = (check.center - at).getDistanceSquared()
                if ((dx == 0 && dy == 0 || delta < spacing * spacing) && delta < distance) {
                    nearby = check
                    distance = delta
                }
            }
            if (nearby != null) nearby.items[activity.id] = activity
            else {
                // Keep the marker at a real location, even for a group of airport arrivals.
                val id = "${activity.id}:${point.role}:${point.lat}:${point.lon}"
                grid[column to row] = Cluster(id, at, linkedMapOf(activity.id to activity))
            }
        }
    }
    return grid.values.map { MapActivityMarker(it.id, it.center, it.items.values.toList()) }
}

private fun activityGlyph(kind: String): ImageVector = when (kind) {
    "delivery" -> Glyphs.Parcel
    "flight" -> Glyphs.Plane
    "ride" -> SearchGlyphs.Car
    "lodging" -> SearchGlyphs.Bed
    else -> Glyphs.Place
}

@Composable
internal fun mapActivityColors(): Map<String, Color> = with(MaterialTheme.colorScheme) {
    mapOf("delivery" to secondaryContainer, "flight" to primaryContainer, "ride" to tertiaryContainer)
}

internal data class PositionedMapActivityRoute(val segment: MapActivitySegment, val upcoming: Boolean)

internal fun DrawScope.drawMapActivityRoutes(routes: List<PositionedMapActivityRoute>, color: Color, outline: Color) {
    for ((route, upcoming) in routes) {
        drawLine(outline, route.origin, route.destination, strokeWidth = 5.dp.toPx(), cap = StrokeCap.Round)
        drawLine(color.copy(alpha = if (upcoming) .92f else .67f),
            route.origin, route.destination, strokeWidth = 2.5.dp.toPx(), cap = StrokeCap.Round)
    }
}

@Composable
internal fun MapActivityPins(markers: List<MapActivityMarker>, onSelect: (List<String>) -> Unit) {
    val colors = mapActivityColors()
    val half = with(LocalDensity.current) { 20.dp.toPx() }
    for (marker in markers) {
        val ids = marker.activities.map { it.id }
        key(marker.id) {
            val activity = marker.activities.first()
            val commonKind = activity.kind.takeIf { kind -> marker.activities.all { it.kind == kind } }
            val label = if (ids.size == 1) activity.title else "${ids.size} activities"
            Box(Modifier.absoluteOffset { IntOffset((marker.point.x - half).roundToInt(), (marker.point.y - half).roundToInt()) }
                .size(40.dp).semantics { contentDescription = label }
                .clickable(onClickLabel = "Show details") { onSelect(ids) }, contentAlignment = Alignment.Center) {
                Surface(Modifier.size(26.dp), shape = CircleShape, shadowElevation = 2.dp,
                    color = colors[commonKind] ?: MaterialTheme.colorScheme.surfaceContainerHigh,
                    contentColor = MaterialTheme.colorScheme.onSurface) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(activityGlyph(commonKind.orEmpty()), null, Modifier.size(16.dp))
                    }
                }
            }
        }
    }
}

@Composable
internal fun MapActivityCard(
    activities: List<MapActivity>, selected: MapActivity?, busy: Boolean, sourceUnavailable: Boolean,
    onSelect: (String) -> Unit, onClose: () -> Unit, onOpenSource: (MapActivity) -> Unit, modifier: Modifier = Modifier,
) {
    Surface(modifier, shape = RoundedCornerShape(16.dp), tonalElevation = 4.dp, shadowElevation = 2.dp) {
        Column(Modifier.padding(start = 12.dp, end = 8.dp, top = 4.dp, bottom = 6.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(activityGlyph(selected?.kind.orEmpty()), null, Modifier.size(20.dp))
                Text(selected?.title ?: "Activities here", Modifier.weight(1f), style = MaterialTheme.typography.titleMedium,
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                IconButton(onClick = onClose) { Icon(Glyphs.Close, "Close activity details", Modifier.size(18.dp)) }
            }
            Column(Modifier.heightIn(max = 160.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (selected == null) {
                    for (activity in activities) Row(Modifier.fillMaxWidth().clickable(onClickLabel = "Show details") { onSelect(activity.id) }
                        .padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Icon(activityGlyph(activity.kind), null, Modifier.size(18.dp))
                        Column {
                            Text(activity.title, style = MaterialTheme.typography.bodyMedium)
                            Text(activity.timeLabel(), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                } else {
                    Text(selected.timeLabel(), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    for (point in selected.points.filter { it.usable }) {
                        Text("${point.roleLabel} · ${point.label}", style = MaterialTheme.typography.bodyMedium)
                    }
                    if (selected.sourceLabel.isNotBlank()) Text(selected.sourceLabel, style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (selected != null) {
                if (sourceUnavailable) Text("The source is no longer available", style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.error)
                TextButton(enabled = !busy, onClick = { onOpenSource(selected) }) { Text(if (busy) "Opening…" else "Open source conversation") }
            }
        }
    }
}

private fun MapActivity.timeLabel(): String = listOfNotNull(
    when (status) {
        "upcoming" -> "Upcoming"
        "recent" -> "Recent"
        "past" -> "Past"
        else -> null
    },
    listOf(start, end).filter { it > 0 }.map { friendlyDay(it) }.distinct().joinToString(" – ").takeIf { it.isNotEmpty() },
).joinToString(" · ")
