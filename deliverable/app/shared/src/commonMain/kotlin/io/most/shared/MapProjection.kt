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
