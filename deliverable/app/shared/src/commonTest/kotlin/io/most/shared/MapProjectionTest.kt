package io.most.shared

import kotlin.math.abs
import kotlin.math.floor
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** The Graph map's tiles, people and gestures share one projection (graph.md "Map"). */
class MapProjectionTest {
    // Made-up points around the world, including near the date line and far north and south.
    private val points = listOf(48.15 to 17.10, 43.80 to -79.17, -33.87 to 151.21, 0.0 to 0.0, 64.1 to -21.9, -54.8 to -68.3,
        35.68 to 139.69, 10.0 to 179.99, 10.0 to -179.99)
    private val densities = listOf(1.0, 2.0, 2.625, 2.75, 2.8125, 3.0, 3.5, 3.75, 4.0)

    private fun near(a: Double, b: Double, what: String) = assertTrue(abs(a - b) < 1e-6, "$what: $a vs $b")

    /** A person's marker sits exactly where the point is on its tile, at every zoom and density. */
    @Test
    fun markersLandOnTheirTile() {
        for (d in densities) for (zoom in WorldMinZoom..MaxZoom) for ((lat, lng) in points) {
            val tile = 256.0 * d
            // The camera a little away from the point, as after panning.
            val p = MapProjection(MapCamera(lat + 0.0001, lng - 0.0001, zoom), tile, 1080.0, 1900.0)
            val (mx, my) = p.point(lat, lng)
            val wx = MapProjection.worldX(lng) * p.tiles
            val wy = MapProjection.worldY(lat) * p.tiles
            val tx = floor(wx).toInt()
            val ty = floor(wy).toInt()
            var (ox, oy) = p.tileOrigin(tx, ty)
            // The tile in the world copy the marker was drawn in.
            while (mx - ox > p.world / 2) ox += p.world
            while (ox - mx > p.world / 2) ox -= p.world
            near(mx, ox + (wx - tx) * tile, "x at zoom $zoom density $d ($lat,$lng)")
            near(my, oy + (wy - ty) * tile, "y at zoom $zoom density $d ($lat,$lng)")
        }
    }

    /** Dragging moves every point by exactly the drag, at every zoom including the highest. */
    @Test
    fun panStaysAligned() {
        for (zoom in WorldMinZoom..MaxZoom) {
            val p = MapProjection(MapCamera(48.15, 17.10, zoom), 840.0, 1080.0, 1900.0)
            val (x0, y0) = p.point(48.1501, 17.1003)
            val q = MapProjection(p.moved(37.0, -21.0), 840.0, 1080.0, 1900.0)
            val (x1, y1) = q.point(48.1501, 17.1003)
            assertTrue(abs(x1 - x0 - 37.0) < 1e-3 && abs(y1 - y0 + 21.0) < 1e-3, "pan at zoom $zoom: ${x1 - x0}, ${y1 - y0}")
            assertEquals(zoom, q.zoom)
        }
    }

    /** A double tap zooms in on the tapped point; zoom never goes past the tile server's range. */
    @Test
    fun zoomIsCapped() {
        val p = MapProjection(MapCamera(48.15, 17.10, MaxZoom - 1), 840.0, 1080.0, 1900.0)
        val (sx, sy) = p.point(48.151, 17.102)
        val q = MapProjection(p.zoomedInAt(sx, sy), 840.0, 1080.0, 1900.0)
        assertEquals(MaxZoom, q.zoom)
        val (cx, cy) = q.point(48.151, 17.102)
        assertTrue(abs(cx - 540.0) < 1e-3 && abs(cy - 950.0) < 1e-3, "tapped point centred: $cx, $cy")
        assertEquals(MaxZoom, MapProjection(q.zoomedInAt(540.0, 950.0), 840.0, 1080.0, 1900.0).zoom)
        assertEquals(MaxZoom, MapCamera(0.0, 0.0, MaxZoom + 3).capped().zoom)
        assertEquals(MaxZoom, p.moved(0.0, 0.0, 5).zoom)
        assertEquals(WorldMinZoom, MapCamera(0.0, 0.0, -2).capped().zoom)
        // A camera past the cap draws, pans and zooms exactly like one at the cap.
        val over = MapProjection(MapCamera(48.15, 17.10, MaxZoom + 1), 840.0, 1080.0, 1900.0)
        val at = MapProjection(MapCamera(48.15, 17.10, MaxZoom), 840.0, 1080.0, 1900.0)
        assertEquals(at.point(48.1501, 17.1003), over.point(48.1501, 17.1003))
        assertEquals(at.moved(10.0, 10.0), over.moved(10.0, 10.0))
    }
}
