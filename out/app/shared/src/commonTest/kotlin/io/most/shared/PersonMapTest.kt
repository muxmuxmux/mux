package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PersonMapTest {
    @Test
    fun compactProfileFramesVisibleLocalMarkersWithoutFittingTheEntireLibrary() {
        val home = PersonMapPlace("home", "Home", 45.0, -75.0, primary = true)
        val nearby = GPhotosPersonPhoto(lat = 45.02, lon = -75.01, taken = 1)
        val faraway = GPhotosPersonPhoto(lat = 35.7, lon = 139.7, taken = 2)
        val focus = PersonMapFocus(1, places = listOf(home), photos = listOf(nearby, faraway),
            photoBounds = PersonMapBounds(-30.0, -170.0, 60.0, 160.0))
        val frame = assertNotNull(profileMapFrame(focus, 340.0, 205.0, 256.0, 32.0))
        assertEquals(listOf(home), frame.places)
        assertEquals(listOf(nearby), frame.photos)
        assertTrue(frame.camera.zoom >= 4.0)
        val projection = MapProjection(frame.camera, 256.0, 340.0, 205.0)
        for ((lat, lon) in listOf(home.lat to home.lon, nearby.lat to nearby.lon)) {
            val (x, y) = projection.point(lat, lon)
            assertTrue(x in 31.99..308.01)
            assertTrue(y in 31.99..173.01)
        }
    }

    @Test
    fun theProfileFitsSavedAddressesAndDeviceObservationsAcrossRegions() {
        val places = listOf(PersonMapPlace("home", "Home", 45.0, -75.0), PersonMapPlace("work", "Work", 35.7, 139.7))
        val device = MapPoint(38.72, -9.14)
        val frame = assertNotNull(profileMapFrame(PersonMapFocus(1, places = places), 340.0, 205.0, 256.0, 32.0, listOf(device)))
        assertEquals(places, frame.places)
        val projection = MapProjection(frame.camera, 256.0, 340.0, 205.0)
        for (point in places.map { MapPoint(it.lat, it.lon) } + device) {
            val (x, y) = projection.point(point.lat, point.lon)
            assertTrue(x in 0.0..340.0 && y in 0.0..205.0)
        }
    }

    @Test
    fun selectedProfileFitsOnlyItsOwnDeviceShareAndPrivatePhonePointsAboveItsCard() {
        val now = 2_000_000L
        val tablet = MapPoint(43.65, -79.38)
        val live = MapPoint(45.50, -73.57)
        val phone = MapPoint(45.42, -75.69)
        val device = FinderDeviceSummary("fixture-provider", "applefindmy", "fixture-tablet", "Tablet",
            personId = 7, conversationId = 10,
            location = FinderLocation(tablet.lat, tablet.lon, observedAt = now - 30_000))
        val share = LivePosition(7, "Me", lat = live.lat, lng = live.lon, updatedTs = now, untilTs = now + 60_000)
        val self = GraphMapPerson(7, "Me", lat = phone.lat, lon = phone.lon, selfFix = true)
        val points = mapPersonObservationPoints(7, listOf(device, device.copy(personId = 9)),
            listOf(share, share.copy(personId = 9)), self)
        assertEquals(listOf(tablet, live, phone), points)
        assertEquals(emptyList(), mapPersonObservationPoints(9, listOf(device), listOf(share), self))
        val camera = assertNotNull(fitPersonMap(points, 640.0, 660.0, 256.0, 30.0, bottomInset = 160.0))
        val projection = MapProjection(camera, 256.0, 640.0, 660.0)
        for (point in points) {
            val (x, y) = projection.point(point.lat, point.lon)
            assertTrue(x in 29.99..610.01 && y in 29.99..470.01)
        }
    }

    @Test
    fun focusedPlaceLayerKeepsTheAlreadyDrawnPortraitAndDistinctAddressActions() {
        val primary = PersonMapPlace("fixture-home", "Home", 45.0, -75.0, primary = true)
        val other = PersonMapPlace("fixture-work", "Work", 45.1, -75.1)
        val home = GraphMapPerson(7, "Alice", lat = primary.lat, lon = primary.lon)
        val focus = PersonMapFocus(7, places = listOf(primary, other))
        assertEquals(listOf(other), unrepresentedMapPlaces(focus, listOf(home), false))
        assertEquals(emptyList(), unrepresentedMapPlaces(focus, listOf(home, home.copy(placeId = other.id)), false))
        assertEquals(listOf(primary, other), unrepresentedMapPlaces(focus, listOf(home.copy(id = 8)), false))
    }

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
    fun contactFitUsesTheFullClearWidthBetweenUnevenSideControls() {
        val points = listOf(MapPoint(45.0, -119.0), MapPoint(45.0, -109.0))
        val camera = assertNotNull(fitPersonMap(points, 320.0, 500.0, 256.0, 30.0,
            bottomInset = 160.0, leftInset = 48.0, rightInset = 64.0))
        val projection = MapProjection(camera, 256.0, 320.0, 500.0)
        val (firstX, firstY) = projection.point(points[0].lat, points[0].lon)
        val (lastX, lastY) = projection.point(points[1].lat, points[1].lon)
        assertEquals(78.0, firstX, 0.001)
        assertEquals(226.0, lastX, 0.001)
        assertEquals(170.0, firstY, 0.001)
        assertEquals(firstY, lastY, 0.001)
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
    fun mapPreviewEnablesThePlacesCardWhenGraphHasKnownPoints() {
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
    @Test
    fun namedRoutesCarryTheExactPerson() {
        val graph: Screen = Screen.GraphNetwork(focusPerson = 42)
        val map: Screen = Screen.GraphMap(focusPerson = 42)
        assertEquals(graph, MostJson.decodeFromString(Screen.serializer(), MostJson.encodeToString(Screen.serializer(), graph)))
        assertEquals(map, MostJson.decodeFromString(Screen.serializer(), MostJson.encodeToString(Screen.serializer(), map)))
        assertEquals(0L, Screen.GraphMap(pickFor = 42).focusPerson)
    }

    @Test
    fun photoOnlySearchUsesItsStoredPointAndSkipsMatchesWithoutAPoint() {
        val missing = MapPersonMatch(12, "Alice")
        assertNull(missing.searchMarker(null))
        val photo = missing.copy(lat = 0.0, lon = -15.1, photo = true)
        val marker = assertNotNull(photo.searchMarker(null))
        assertEquals(12L, marker.id)
        assertEquals(0.0, marker.lat)
        assertEquals(-15.1, marker.lon)
        val home = GraphMapPerson(12, "Alice", lat = 45.0, lon = -75.0)
        assertEquals(home, photo.searchMarker(home))
    }

    @Test
    fun choosingAnotherPlaceOrAPhotoKeepsThePersonAndOpensTheSelectedPoint() {
        val home = PersonMapPlace("home", "Home city", 12.0, 30.0, city = "Home city", primary = true)
        val other = PersonMapPlace("other", "Other city", 15.0, 33.0, city = "Other city")
        val photo = GPhotosPersonPhoto(lat = 0.0, lon = 28.01, source = "device", coordinatePrecision = "hundredth_degree")
        val selected = PersonMapFocus(42, "Alice", places = listOf(home, other), photos = listOf(photo))
        assertEquals("Home city", selectedMapLocation(selected, null, null, null)?.title)
        val alternative = assertNotNull(selectedMapLocation(selected, "other", null, null))
        assertTrue(placeUri(alternative.target).startsWith("geo:0,0?q=15.0,33.0"))
        val markedPhoto = assertNotNull(selectedMapLocation(selected, "other", photo, null))
        assertTrue(markedPhoto.target.approximate)
        assertTrue(placeUri(markedPhoto.target).startsWith("geo:0,0?q=0.0,28.01"))
        assertEquals(42L, selected.personId)
    }

    @Test
    fun redundantPlacesStayInTheSummaryAndDoNotPullTheCameraAway() {
        val address = PersonMapPlace("address", "1 Example Lane", 12.0, 30.0)
        val country = PersonMapPlace("country", "Example Country", 14.0, 35.0, redundantMarker = true)
        val photo = GPhotosPersonPhoto(lat = 12.1, lon = 30.1)
        val focus = PersonMapFocus(42, "Alice", places = listOf(address, country), photos = listOf(photo))

        assertEquals(listOf(address, country), focus.places)
        assertEquals(listOf(address), focus.markerPlaces)
        assertEquals(listOf(MapPoint(12.0, 30.0), MapPoint(12.1, 30.1)), focus.points)
    }

    @Test
    fun specificPlaceRetainsTheHiddenParentsEvidence() {
        val parent = PersonMapPlace("province", "Example Province", 12.0, 30.0, redundantMarker = true)
        val city = PersonMapPlace("city", "Example City", 13.0, 31.0,
            supportingEvidence = listOf(GraphEvidence("contacts", "Example Province · Phone contact card")))
        val focus = PersonMapFocus(42, "Alice", places = listOf(parent, city))
        assertEquals(listOf(city), focus.markerPlaces)
        assertTrue(city.detail().description.contains("Example Province · Phone contact card"))
    }

}
