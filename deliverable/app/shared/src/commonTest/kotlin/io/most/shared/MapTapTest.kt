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
    fun aGroupNeedsRoomToFitAtTheCloserZoom() {
        val points = listOf(60.0 to -10.0, 36.0 to 30.0)
        val call = clusterTap(listOf(1L, 2L), points, GeoCamera(48.0, 10.0, 4), tile, w, h)
        assertEquals(ClusterTap.Sheet, call)
    }

    @Test
    fun peopleAtOnePlaceOpenTheirListAtAnyZoom() {
        for (level in listOf(2, 8, 15, MaxZoom)) {
            assertEquals(ClusterTap.Sheet,
                clusterTap(listOf(1L, 2L), List(2) { 48.15 to 17.10 }, GeoCamera(48.15, 17.10, level), tile, w, h))
        }
    }

    @Test
    fun zoomOnlyWhenTheClosestViewCanSeparatePlaces() {
        val almostIdentical = listOf(48.15 to 17.10, 48.15 to 17.100001)
        assertEquals(ClusterTap.Sheet,
            clusterTap(listOf(1L, 2L), almostIdentical, GeoCamera(48.15, 17.10, 10), tile, w, h))
        val distinct = listOf(48.15 to 17.10, 48.15 to 17.1003)
        assertEquals(MaxZoom.toDouble(),
            assertIs<ClusterTap.Zoom>(clusterTap(listOf(1L, 2L), distinct, GeoCamera(48.15, 17.10, 18), tile, w, h)).camera.zoom)
        assertEquals(ClusterTap.Sheet,
            clusterTap(listOf(1L, 2L), distinct, GeoCamera(48.15, 17.10, MaxZoom), tile, w, h))
    }

    @Test
    fun groupAcrossAntimeridianFitsTogether() {
        val points = listOf(-15.0 to 179.99, -15.0 to -179.99)
        val result = clusterTap(listOf(1L, 2L), points, GeoCamera(-15.0, 179.9, 6), tile, w, h)
        val p = MapProjection(assertIs<ClusterTap.Zoom>(result).camera, tile, w, h)
        assertTrue(points.all { p.point(it.first, it.second).first in 0.0..w })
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
