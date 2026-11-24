package io.most.shared

import kotlin.math.PI
import kotlin.math.atan
import kotlin.math.cos
import kotlin.math.floor
import kotlin.math.ln
import kotlin.math.sinh
import kotlin.math.tan

/**
 * The one Web Mercator projection the Graph map uses for its tiles, its people and its gestures
 * (graph.md "Map"), so they always agree. Everything is in Double screen pixels; the zoom is a whole
 * level, capped to the tile server's range.
 */
class MapProjection(camera: MapCamera, val tilePx: Double, val width: Double, val height: Double, minZoom: Int = WorldMinZoom) {
    val zoom: Int = camera.zoom.coerceIn(minZoom, MaxZoom)
    val tiles: Int = 1 shl zoom
    val world: Double = tiles * tilePx
    val left: Double = worldX(camera.lng) * world - width / 2
    val top: Double = worldY(camera.lat) * world - height / 2

    /** A point's screen position, in the copy of the world nearest the centre. */
    fun point(lat: Double, lng: Double): Pair<Double, Double> {
        var x = worldX(lng) * world - left
        val cx = width / 2
        while (x - cx > world / 2) x -= world
        while (cx - x > world / 2) x += world
        return x to (worldY(lat) * world - top)
    }

    /** A tile's top-left screen position, by its unwrapped column and row. */
    fun tileOrigin(tx: Int, ty: Int): Pair<Double, Double> = (tx * tilePx - left) to (ty * tilePx - top)

    /** The tiles on screen: (unwrapped column, row) and the server's (zoom, column, row). */
    fun visibleTiles(): List<Pair<Pair<Int, Int>, Triple<Int, Int, Int>>> = buildList {
        for (tx in floor(left / tilePx).toInt()..floor((left + width) / tilePx).toInt()) {
            for (ty in floor(top / tilePx).toInt()..floor((top + height) / tilePx).toInt()) {
                if (ty in 0 until tiles) add((tx to ty) to Triple(zoom, tx.mod(tiles), ty))
            }
        }
    }

    /** The camera after dragging the map by (dx, dy) screen pixels and changing zoom by [dz]. */
    fun moved(dx: Double, dy: Double, dz: Int = 0, minZoom: Int = WorldMinZoom): MapCamera {
        val x = (worldX(cameraLng) * world - dx) / world
        val y = ((worldY(cameraLat) * world - dy) / world).coerceIn(0.0, 1.0)
        return MapCamera(latOf(y), lngOf(((x % 1.0) + 1.0) % 1.0), (zoom + dz).coerceIn(minZoom, MaxZoom))
    }

    /** The camera after zooming in one level centred on a screen point (a double tap). */
    fun zoomedInAt(sx: Double, sy: Double): MapCamera = moved(-(sx - width / 2), -(sy - height / 2), 1)

    private val cameraLat = camera.lat
    private val cameraLng = camera.lng

    companion object {
        fun worldX(lng: Double) = (lng + 180.0) / 360.0
        fun worldY(lat: Double): Double {
            val r = lat.coerceIn(-85.05112878, 85.05112878) * PI / 180.0
            return (1.0 - ln(tan(r) + 1.0 / cos(r)) / PI) / 2.0
        }
        fun lngOf(x: Double) = x * 360.0 - 180.0
        fun latOf(y: Double) = atan(sinh(PI * (1 - 2 * y))) * 180.0 / PI
    }
}

/** A camera with its zoom capped to the map's range (every camera change goes through it). */
fun MapCamera.capped(minZoom: Int = WorldMinZoom): MapCamera = copy(zoom = zoom.coerceIn(minZoom, MaxZoom))

/** What tapping a cluster does (graph.md "Tapping a cluster zooms into it"). */
sealed interface ClusterTap {
    /** Move the map to [camera], at least one level closer. */
    data class Zoom(val camera: MapCamera) : ClusterTap
    /** A single person: open their profile. */
    data class Person(val personId: Long) : ClusterTap
    /** Already at the closest zoom: list the cluster's people. */
    data object Sheet : ClusterTap
}

/** The zoom a ring of people at one place opens to: where each person is their own picture. */
const val PersonZoom = 11

/**
 * Decides a cluster tap: a single person opens; at the closest zoom the ring lists its people;
 * otherwise the map fits the members' places ([points], lat and lng) on a [width] by [height] map,
 * at least one level closer than [camera], never past [MaxZoom].
 */
fun clusterTap(personIds: List<Long>, points: List<Pair<Double, Double>>, camera: MapCamera, tilePx: Double, width: Double,
    height: Double): ClusterTap {
    if (personIds.size == 1) return ClusterTap.Person(personIds[0])
    val zoom = camera.zoom.coerceIn(WorldMinZoom, MaxZoom)
    if (zoom >= MaxZoom || points.isEmpty()) return if (zoom >= MaxZoom) ClusterTap.Sheet else ClusterTap.Zoom(camera.copy(zoom = zoom + 1))
    val xs = points.map { MapProjection.worldX(it.second) }
    val ys = points.map { MapProjection.worldY(it.first) }
    val spanX = xs.max() - xs.min()
    val spanY = ys.max() - ys.min()
    // The closest zoom at which the members fit in 80% of the map; one place fits at person zoom.
    var fit = if (spanX < 1e-9 && spanY < 1e-9) PersonZoom else WorldMinZoom
    if (fit == WorldMinZoom) {
        while (fit < MaxZoom && spanX * (1 shl (fit + 1)) * tilePx <= width * 0.8 && spanY * (1 shl (fit + 1)) * tilePx <= height * 0.8) fit++
    }
    val target = maxOf(zoom + 1, fit).coerceAtMost(MaxZoom)
    val cx = (xs.max() + xs.min()) / 2
    val cy = (ys.max() + ys.min()) / 2
    return ClusterTap.Zoom(MapCamera(MapProjection.latOf(cy), MapProjection.lngOf(cx), target))
}

/** The floating zoom buttons' states: + off at the closest zoom, − off at the widest. */
data class ZoomControls(val canZoomIn: Boolean, val canZoomOut: Boolean)

fun zoomControls(zoom: Int): ZoomControls = ZoomControls(canZoomIn = zoom < MaxZoom, canZoomOut = zoom > WorldMinZoom)

/** The cameras an animated move steps through, one per zoom level; just [to] when [reducedMotion]. */
fun zoomSteps(from: MapCamera, to: MapCamera, reducedMotion: Boolean): List<MapCamera> {
    val levels = kotlin.math.abs(to.zoom - from.zoom)
    if (reducedMotion || levels <= 1) return listOf(to)
    return (1..levels).map { i ->
        if (i == levels) return@map to
        val f = i.toDouble() / levels
        MapCamera(from.lat + (to.lat - from.lat) * f, from.lng + (to.lng - from.lng) * f, from.zoom + (to.zoom - from.zoom) * i / levels)
    }
}
