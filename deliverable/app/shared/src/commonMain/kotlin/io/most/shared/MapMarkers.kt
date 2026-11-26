package io.most.shared

import androidx.compose.ui.geometry.Offset
import kotlin.math.floor
import kotlin.math.sqrt

/** Projected positions of the people and photo cells, before any screen-space grouping. */
internal data class MapMarkerItem(
    val key: String,
    val anchor: Offset,
    val people: GraphMapCluster? = null,
    val photo: GPhotosMapCell? = null,
)

internal class MapMarkerGroup(val members: List<MapMarkerItem>) {
    private val peopleItems = members.filter { it.people != null }
    val key = (peopleItems.firstOrNull() ?: members.first()).key
    val photos = members.mapNotNull { it.photo }.sortedByDescending { it.taken }
    val photoCount = photos.sumOf { it.count.coerceAtLeast(1) }
    val anchor: Offset = (peopleItems.ifEmpty { members }).let { items ->
        Offset(items.map { it.anchor.x }.average().toFloat(), items.map { it.anchor.y }.average().toFloat())
    }
    val people: GraphMapCluster? = peopleItems.firstOrNull()?.people?.let { first ->
        if (peopleItems.size == 1) first else {
            val ids = peopleItems.flatMap { it.people!!.people }.distinct()
            val label = peopleItems.mapNotNull { it.people?.takeUnless { c -> c.isPin() }?.label }
                .filter { it.isNotBlank() }.distinct().singleOrNull().orEmpty()
            GraphMapCluster(key, label, first.lat, first.lon, ids.size, ids)
        }
    }
}

private const val MaxMapMarkers = 144
private const val GroupDistanceDp = 8f
internal const val MapMarkerMarginDp = 112f

private fun markerCell(x: Int, y: Int): Long = (x.toLong() shl 32) or (y.toLong() and 0xffffffff)

/** Keeps nearby distinct anchors separate and consolidates exceptionally dense viewports. */
internal fun groupMapMarkers(items: List<MapMarkerItem>, width: Float, height: Float, density: Float,
    worldLeft: Double = 0.0, worldTop: Double = 0.0): List<MapMarkerGroup> {
    val distance = GroupDistanceDp * density
    val margin = MapMarkerMarginDp * density
    val seeds = mutableMapOf<Long, MutableList<MutableList<MapMarkerItem>>>()
    for (item in items) {
        val (x, y) = item.anchor
        if (x !in -margin..width + margin || y !in -margin..height + margin) continue
        val bx = floor((x + worldLeft) / distance).toInt()
        val by = floor((y + worldTop) / distance).toInt()
        var nearest: MutableList<MapMarkerItem>? = null
        var best = distance * distance
        for (dx in -1..1) for (dy in -1..1) {
            for (group in seeds[markerCell(bx + dx, by + dy)].orEmpty()) {
                val d = (item.anchor - group.first().anchor).getDistanceSquared()
                if (d < best) { nearest = group; best = d }
            }
        }
        if (nearest != null) nearest.add(item)
        else seeds.getOrPut(markerCell(bx, by)) { mutableListOf() }.add(mutableListOf(item))
    }
    val groups = seeds.values.flatten()
    if (groups.size <= MaxMapMarkers) return groups.map(::MapMarkerGroup)

    // A world-aligned screen grid keeps groups from changing merely because the map was dragged.
    var bin = maxOf(2f * distance, sqrt((width + margin * 2f) * (height + margin * 2f) / MaxMapMarkers))
    while (true) {
        val bins = groups.groupBy { group ->
            val (x, y) = group.first().anchor
            markerCell(floor((x + worldLeft) / bin).toInt(), floor((y + worldTop) / bin).toInt())
        }
        if (bins.size <= MaxMapMarkers) return bins.values.map { MapMarkerGroup(it.flatten()) }
        bin *= 2f
    }
}

internal data class MapMarkerBody(val key: String, val rest: Offset, val radius: Float, val weight: Float = 1f)

/** Nearby marker bodies nudge apart around geographic anchors, independently of Graph settings. */
internal class MapMarkerMotion(val bodies: List<MapMarkerBody>, previous: Map<String, Offset>, density: Float) {
    private val maxOffset = 38f * density
    private val maxSpeed = 7f * density
    private val stopped = 0.12f * density
    private val cell = maxOf(1f, 2 * (bodies.maxOfOrNull { it.radius } ?: 0f))
    private val positions = Array(bodies.size) { i -> bodies[i].rest + (previous[bodies[i].key] ?: Offset.Zero).limited(maxOffset) }
    private val velocity = Array(bodies.size) { Offset.Zero }
    private val pushes = Array(bodies.size) { Offset.Zero }
    private var steps = 0
    private var settled = false

    operator fun get(index: Int): Offset = positions[index]

    fun saveOffsets(into: MutableMap<String, Offset>) {
        // A short memory of recently visible positions also avoids jumps at viewport edges.
        if (into.size > MaxMapMarkers * 3) into.clear()
        for ((i, b) in bodies.withIndex()) into[b.key] = positions[i] - b.rest
    }

    /** Returns whether another frame is needed. No work is scheduled once it settles. */
    fun step(): Boolean {
        if (bodies.isEmpty() || settled) return false
        steps++
        val grid = HashMap<Long, MutableList<Int>>(bodies.size)
        fun bin(v: Float): Int = floor(v / cell).toInt()
        for (i in positions.indices) {
            val p = positions[i]
            grid.getOrPut(markerCell(bin(p.x), bin(p.y))) { ArrayList(3) }.add(i)
            pushes[i] = (bodies[i].rest - p) * 0.08f
        }
        for (i in positions.indices) {
            val p = positions[i]
            val bx = bin(p.x)
            val by = bin(p.y)
            for (dx in -1..1) for (dy in -1..1) for (j in grid[markerCell(bx + dx, by + dy)].orEmpty()) {
                if (j <= i) continue
                val delta = p - positions[j]
                val gap = (bodies[i].radius + bodies[j].radius) * 0.92f
                val distanceSq = delta.getDistanceSquared()
                if (distanceSq >= gap * gap) continue
                val distance = sqrt(distanceSq)
                val direction = if (distance > 0.01f) delta / distance
                    else if ((i + j) % 2 == 0) Offset(1f, 0f) else Offset(0f, 1f)
                val repel = direction * ((gap - distance) * 0.18f)
                pushes[i] += repel / bodies[i].weight
                pushes[j] -= repel / bodies[j].weight
            }
        }
        var moving = false
        for (i in positions.indices) {
            val before = positions[i]
            val rest = bodies[i].rest
            val speed = ((velocity[i] + pushes[i]) * 0.68f).limited(maxSpeed)
            positions[i] = rest + (before + speed - rest).limited(maxOffset)
            velocity[i] = positions[i] - before
            if (velocity[i].getDistanceSquared() > stopped * stopped) moving = true
        }
        settled = steps >= MaxSteps || !moving
        return !settled
    }

    fun finish() { while (step()) {} }

    private fun Offset.limited(max: Float): Offset =
        if (getDistanceSquared() <= max * max) this else this * (max / getDistance())

    private companion object { const val MaxSteps = 30 }
}

/** Three distinct local previews, newest cells first. Old cores provide one cover per cell. */
internal fun mapPhotoPreviews(photos: List<GPhotosMapCell>): List<String> = photos.asSequence()
    .flatMap { cell -> (cell.previews.ifEmpty { listOf(cell.uri) }).asSequence() }
    .filter { it.isNotBlank() }.distinct().take(3).toList()
