package io.most.shared

import kotlinx.serialization.decodeFromString
import kotlinx.coroutines.test.runTest
import kotlin.math.abs
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MapActivitiesTest {
    private val origin = MapActivityPoint(50.0, 179.0, "Port Aurora", "origin")
    private val destination = MapActivityPoint(50.0, -179.0, "Port Acorn", "destination")
    private val flight = MapActivity("flight", "flight", "Flight", "upcoming", owned = true, points = listOf(origin, destination))

    @Test
    fun routeWrapsAcrossTheDateLineAndUsesOnlyRealEndpoints() {
        val pacific = MapProjection(GeoCamera(50.0, 180.0, 3), 256.0, 400.0, 400.0)
        val atlantic = MapProjection(GeoCamera(50.0, 0.0, 3), 256.0, 400.0, 400.0)
        val line = mapActivitySegments(flight, pacific).single()
        assertTrue(abs(line.origin.x - line.destination.x) < 16f)
        assertTrue(mapActivitySegments(flight, atlantic).isEmpty())
        assertTrue(mapActivitySegments(flight.copy(points = listOf(origin)), pacific).isEmpty())
        assertTrue(mapActivitySegments(flight.copy(points = listOf(origin, origin.copy(role = "destination"))), pacific).isEmpty())
        assertTrue(mapActivitySegments(flight.copy(points = listOf(origin, destination.copy(lat = Double.NaN))), pacific).isEmpty())
    }

    @Test
    fun nearbyActivitiesShareASelectablePinWithAnActualAnchor() {
        val map = MapProjection(GeoCamera(50.0, 180.0, 3), 256.0, 400.0, 400.0)
        val parcel = flight.copy(id = "parcel", kind = "delivery", points = listOf(origin.copy(role = "current")))
        val marker = mapActivityMarkers(listOf(flight, parcel), map, 40f).single()
        assertEquals(map.point(origin.lat, origin.lon).first.toFloat(), marker.point.x)
        assertEquals(listOf("flight", "parcel"), marker.activities.map { it.id })
    }

    @Test
    fun mineAndPastRequireTheReturnedOwnershipAndPeriod() {
        val active = MapActivityFilter(GlobalProfileId, mineOnly = true, past = false)
        val past = active.copy(past = true)
        assertTrue(active.accepts(flight))
        assertFalse(active.accepts(flight.copy(owned = false)))
        assertFalse(active.accepts(flight.copy(status = "past")))
        assertTrue(past.accepts(flight.copy(status = "past")))
        assertFalse(past.accepts(flight.copy(status = "past", owned = false)))
    }

    @Test
    fun pastReadsEveryPageAndPublishesOnlyEligibleItemsAsTheyArrive() = runTest {
        val filter = MapActivityFilter(GlobalProfileId, mineOnly = true, past = true)
        val first = flight.copy(id = "first", status = "past")
        val last = first.copy(id = "last")
        val cursors = mutableListOf<String>()
        val shown = mutableListOf<String>()
        assertTrue(readMapActivityPages(filter, "", read = { cursor ->
            cursors += cursor
            when (cursor) {
                "" -> MapActivityPage(listOf(first, flight), "empty")
                "empty" -> {
                    assertEquals(listOf("first"), shown)
                    MapActivityPage(emptyList(), "last")
                }
                "last" -> MapActivityPage(listOf(first.copy(owned = false), last), "empty")
                else -> error("unexpected cursor")
            }
        }, onPage = { _, page, _ -> shown += page.map { it.id } }))
        assertEquals(listOf("", "empty", "last"), cursors)
        assertEquals(listOf("first", "last"), shown)
    }

    @Test
    fun pastStopsAtTheFailedPageForARetryAndRecentKeepsItsBatchLimit() = runTest {
        val recent = MapActivityFilter(GlobalProfileId, mineOnly = false, past = false)
        var reads = 0
        var next: String? = null
        assertTrue(readMapActivityPages(recent, "", read = {
            MapActivityPage(emptyList(), (++reads).toString())
        }, onPage = { _, _, cursor -> next = cursor }))
        assertEquals(4, reads)
        assertEquals("4", next)
        assertFalse(readMapActivityPages(recent.copy(past = true), "", read = { cursor ->
            if (cursor.isEmpty()) MapActivityPage(emptyList(), "retry") else null
        }, onPage = { _, _, cursor -> next = cursor }))
        assertEquals("retry", next)
    }

    @Test
    fun coreWireNamesKeepAddressProvenanceAndTheNextActivityCursor() {
        val page = MostJson.decodeFromString<MapActivityPage>(
            """{"activities":[{"id":"a","kind":"flight","title":"Flight","status":"past","source_label":"Flight itinerary","points":[]}],"next_cursor":"next"}""",
        )
        assertEquals("next", page.nextCursor)
        assertEquals("Flight itinerary", page.activities.single().sourceLabel)
        val source = MostJson.decodeFromString<MapAddressSource>(
            """{"id":"card","source":"androidcontacts","label":"Phone contact","address_label":"Work"}""",
        )
        assertEquals("Phone contact · Work address", source.description())
    }
}
