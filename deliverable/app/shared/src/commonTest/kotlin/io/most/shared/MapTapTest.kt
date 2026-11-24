package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs
import kotlin.test.assertTrue

/** Tapping a cluster and the floating controls (graph.md "Map"). Coordinates are made up. */
class MapTapTest {
    private val tile = 768.0
    private val w = 1080.0
    private val h = 1700.0

    @Test
    fun singlePersonOpensTheirProfile() {
        val t = clusterTap(listOf(7L), listOf(48.15 to 17.10), GeoCamera(48.0, 17.0, 6), tile, w, h)
        assertEquals(ClusterTap.Person(7L), t)
    }

    @Test
    fun clusterZoomsToFitItsMembers() {
        // Two cities about 300 km apart, seen from far out.
        val points = listOf(48.15 to 17.10, 48.72 to 21.26)
        val t = clusterTap(listOf(1L, 2L), points, GeoCamera(30.0, 10.0, 3), tile, w, h)
        assertIs<ClusterTap.Zoom>(t)
        val cam = t.camera
        assertTrue(cam.zoom > 3, "zooms in: ${cam.zoom}")
        // Both members are on screen at the new camera.
        val p = MapProjection(cam, tile, w, h)
        for ((lat, lng) in points) {
            val (x, y) = p.point(lat, lng)
            assertTrue(x in 0.0..w && y in 0.0..h, "($lat,$lng) on screen at zoom ${cam.zoom}: $x,$y")
        }
    }

    @Test
    fun clusterAlwaysZoomsAtLeastOneLevel() {
        // Members spread across a continent, already fully on screen: still one level closer.
        val t = clusterTap(listOf(1L, 2L), listOf(60.0 to -10.0, 36.0 to 30.0), GeoCamera(48.0, 10.0, 4), tile, w, h)
        assertIs<ClusterTap.Zoom>(t)
        assertEquals(5.0, t.camera.zoom)
    }

    @Test
    fun peopleAtOnePlaceOpenAtPersonZoom() {
        val t = clusterTap(listOf(1L, 2L, 3L), List(3) { 48.15 to 17.10 }, GeoCamera(48.0, 17.0, 8), tile, w, h)
        assertIs<ClusterTap.Zoom>(t)
        assertEquals(PersonZoom.toDouble(), t.camera.zoom)
        // Past person zoom, one more level each tap.
        val u = clusterTap(listOf(1L, 2L), List(2) { 48.15 to 17.10 }, GeoCamera(48.15, 17.10, 15), tile, w, h)
        assertIs<ClusterTap.Zoom>(u)
        assertEquals(16.0, u.camera.zoom)
    }

    @Test
    fun atTheClosestZoomAClusterListsItsPeople() {
        val t = clusterTap(listOf(1L, 2L), List(2) { 48.15 to 17.10 }, GeoCamera(48.15, 17.10, MaxZoom), tile, w, h)
        assertEquals(ClusterTap.Sheet, t)
        // Never past the cap.
        val u = clusterTap(listOf(1L, 2L), List(2) { 48.15 to 17.10 }, GeoCamera(48.15, 17.10, MaxZoom - 1), tile, w, h)
        assertIs<ClusterTap.Zoom>(u)
        assertEquals(MaxZoom.toDouble(), u.camera.zoom)
    }

    @Test
    fun zoomButtonsStopAtTheLimits() {
        assertEquals(ZoomControls(canZoomIn = true, canZoomOut = false), zoomControls(WorldMinZoom.toDouble()))
        assertEquals(ZoomControls(canZoomIn = true, canZoomOut = true), zoomControls(10.0))
        assertEquals(ZoomControls(canZoomIn = false, canZoomOut = true), zoomControls(MaxZoom.toDouble()))
    }

    @Test
    fun zoomButtonsWorkBetweenLevels() {
        assertEquals(ZoomControls(canZoomIn = true, canZoomOut = true), zoomControls(18.6))
        assertEquals(ZoomControls(canZoomIn = true, canZoomOut = true), zoomControls(1.2))
    }
}
