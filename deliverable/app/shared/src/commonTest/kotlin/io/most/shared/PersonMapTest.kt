package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PersonMapTest {
    @Test
    fun aSinglePointUsesCloseZoomAndFitsAboveTheCard() {
        val point = MapPoint(45.0, -75.0)
        val camera = assertNotNull(fitPersonMap(listOf(point), 400.0, 700.0, 256.0, 20.0,
            bottomInset = 160.0, singleZoom = 13.0))
        assertEquals(13.0, camera.zoom, 0.0001)
        val pixel = MapProjection(camera, 256.0, 400.0, 700.0).point(point.lat, point.lon)
        assertEquals(200.0, pixel.first, 0.001)
        assertEquals(270.0, pixel.second, 0.001)
        assertNull(fitPersonMap(emptyList(), 400.0, 700.0, 256.0, 20.0))
    }

    @Test
    fun cameraFitsPhotoBoundsAcrossTheDateLine() {
        val bounds = PersonMapBounds(-10.0, 173.0, 10.0, -172.0)
        val points = bounds.corners + MapPoint(12.0, 178.0)
        val camera = assertNotNull(fitPersonMap(points, 640.0, 660.0, 256.0, 30.0,
            topInset = 90.0, photoBounds = bounds))
        assertTrue(kotlin.math.abs(camera.lng) > 170.0)
        for (point in points) {
            val pixel = MapProjection(camera, 256.0, 640.0, 660.0).point(point.lat, point.lon)
            assertTrue(pixel.first in 29.9..610.1)
            assertTrue(pixel.second in 119.9..630.1)
        }
    }

    @Test
    fun photoDetailKeepsTheRecordedApproximatePointAndPlacePrecisionControlsLabels() {
        val photo = GPhotosPersonPhoto(lat = 45.01, lon = -75.02, source = "device", coordinatePrecision = "hundredth_degree")
        val detail = photo.mapLocationDetail()
        assertTrue(detail.target.approximate)
        assertEquals(45.01, detail.target.lat)
        assertEquals(-75.02, detail.target.lng)
        assertTrue("0.01°" in detail.description)
        val home = GraphMapPerson(1, "Alice", lat = 45.0, lon = -75.0, address = "12 Example St",
            exact = true, exactLat = 45.0123, exactLon = -75.0234)
        assertEquals(-75.0, homeMarkerCard(home, exactShown = false).target.lng)
        assertEquals(-75.0234, homeMarkerCard(home, exactShown = true).target.lng)
        assertTrue(homeMarkerCard(home, exactShown = false).target.address.isEmpty())
    }

    @Test
    fun mapSectionFollowsConnectionsAndOnlyExistsForKnownPoints() {
        val places = ProfileContent(graphOn = true, hasMap = true)
        assertEquals(listOf(ProfileSection.Connections, ProfileSection.Map, ProfileSection.About), profileSections(places))
        assertEquals(emptyList(), profileSections(places.copy(graphOn = false)))
    }

    @Test
    fun graphFocusDoesNotTurnOnUnlinkedForEveryoneOrChangeTheCap() {
        val shown = GraphNetwork(state = "on", nodes = listOf(GraphNetworkNode(GraphPerson(1)), GraphNetworkNode(GraphPerson(2))))
        val all = shown.copy(nodes = shown.nodes + listOf(GraphNetworkNode(GraphPerson(3)), GraphNetworkNode(GraphPerson(4))))
        val changed = withFocusedGraphPerson(shown, all, 3, minStrength = 0, maxPeople = 2)
        assertEquals(listOf(1L, 3L), changed.nodes.map { it.person.id })
        assertEquals(listOf(1L, 2L), shown.nodes.map { it.person.id })
        assertEquals(shown, withFocusedGraphPerson(shown, all, 40, minStrength = 0, maxPeople = 2))
    }
}
