package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class FinderMapClustersTest {
    private val now = 2_000_000L

    private fun device(id: Long, type: String, lat: Double, lon: Double = -75.7, person: Long = 1,
        report: Long = now, current: Boolean = true, provider: String = "applefindmy",
    ) = FinderDeviceSummary(
        accountId = "$provider:fixture-$id", provider = provider, deviceId = "device-$id", name = "Device $id",
        conversationId = id, personId = person, mapContact = FinderMapContact(person, "Contact $person", "mxc://fixture/avatar"),
        source = "provider", deviceType = type, lastSeenAt = report,
        location = FinderLocation(lat, lon, current = current, observedAt = report, receivedAt = now),
    )

    @Test
    fun freshIPhoneRepresentsItsClusterAndContactWhileDistantLastReportStaysStale() {
        val nearbyMac = device(2, "MacBookPro18,1", 45.4001)
        val phone = device(7, "iPhone16,2", 45.4, report = now - 60_000)
        val airPods = device(8, "AirPods Pro", 45.40012, report = now - 30_000)
        val distantMac = device(10, "MacBook", 45.6, report = now - 30 * 60_000)
        val projection = finderMapLocations(listOf(distantMac, airPods, phone, nearbyMac), now)

        val colocated = assertNotNull(projection.clusterFor(nearbyMac.conversationId))
        assertEquals(phone, colocated.primary)
        assertEquals(listOf(7L, 2L, 8L), colocated.devices.map { it.conversationId })
        assertEquals("observation/2", colocated.marker.stableKey)
        assertEquals(7L, colocated.marker.observationId)
        assertEquals(3, colocated.marker.observationCount)
        val phoneLat = checkNotNull(phone.location).lat
        assertEquals(phoneLat, colocated.marker.lat)
        assertEquals(phone, projection.strongestFor(1))
        assertEquals(phoneLat, projection.strongestFor(1)?.finderPersonCard(emptyList(), now)?.target?.lat)
        val exactMac = assertNotNull(projection.selectionFor(1, MapCardSelection.Observation(2), now))
        assertEquals(listOf(nearbyMac), exactMac.devices)
        assertEquals(nearbyMac.location?.lat, exactMac.primary.observationDetail(emptyList())?.target?.lat)
        val grouped = assertNotNull(projection.selectionFor(1, MapCardSelection.Observation(7, colocated = true), now))
        assertEquals(phoneLat, grouped.primary.observationDetail(emptyList())?.target?.lat)
        assertNull(projection.selectionFor(2, MapCardSelection.Observation(7, colocated = true), now))
        assertTrue(projection.observationLabels(now).getValue(colocated.marker.stableKey).contains("3 devices"))

        val stale = assertNotNull(projection.clusterFor(distantMac.conversationId)).marker
        assertEquals(2, projection.markers.size)
        assertEquals(distantMac.location!!.lat, stale.lat)
        assertFalse(stale.observationLive)
        assertNull(stale.mapPresenceLabel(online = true, presence = PersonPresence.Live))
        assertEquals(PersonPresence.Live.label, colocated.marker.mapPresenceLabel(presence = PersonPresence.Live))
        assertEquals(PersonPresence.Live.label, GraphMapPerson(id = 1).mapPresenceLabel(presence = PersonPresence.Live))
        assertTrue(separateMapCapture(projection.markers.values, hasStatus = false))
    }

    @Test
    fun expiryChoosesAnotherFreshReportWithoutChangingTheClusterKey() {
        val laptop = device(2, "MacBook Pro", 45.4001)
        val phone = device(7, "iPhone", 45.4, report = now - 60_000)
        val first = finderMapLocations(listOf(phone, laptop), now).clusters.single()
        val second = finderMapLocations(listOf(laptop, phone.copy(location = phone.location!!.copy(current = false))), now)
        assertEquals(laptop, second.strongestFor(1))
        assertEquals(first.marker.stableKey, second.clusters.single().marker.stableKey)
        assertEquals(laptop.conversationId, second.clusters.single().marker.observationId)
    }

    @Test
    fun pairwiseClusteringCannotChainDistantPointsOrMixContactsOrProviders() {
        val first = device(1, "iPhone", 45.4)
        val bridge = device(2, "AirPods", 45.40015)
        val distant = device(3, "MacBook", 45.4003)
        val anotherPerson = device(4, "iPhone", 45.4, person = 2)
        val google = device(5, "tablet", 45.4, provider = "googlefindhub")
        val withoutAccess = device(6, "iPhone", 45.4).copy(mapContact = null)
        val mismatchedContact = device(7, "iPhone", 45.4).copy(mapContact = FinderMapContact(23, "Different contact"))
        val disabled = device(8, "iPhone", 45.4).copy(locationDisabled = true)
        val projection = finderMapLocations(listOf(distant, google, mismatchedContact, bridge, first, withoutAccess, disabled, anotherPerson), now)

        assertEquals(setOf(setOf(1L, 2L), setOf(3L), setOf(4L), setOf(5L)), projection.clusters
            .map { group -> group.devices.map { it.conversationId }.toSet() }.toSet())
        assertNull(projection.clusterFor(6))
        assertNull(projection.clusterFor(7))
        assertNull(projection.clusterFor(8))
        val exactMap = finderMapLocations(listOf(bridge), now)
        assertEquals(bridge, exactMap.clusters.single().primary)
        assertEquals(2L, exactMap.markers.values.single().observationId)
    }

    @Test
    fun clustersUseGeographicDistanceAcrossTheAntimeridian() {
        val west = device(1, "iPhone", 0.0, lon = -179.99994)
        val east = device(2, "MacBook", 0.0, lon = 179.99994)
        assertEquals(2, finderMapLocations(listOf(west, east), now).clusters.single().devices.size)
    }

    @Test
    fun providerModelIdentifiersDistinguishDevicesWithoutGuessingFromTheirLabels() {
        val phone = device(1, "iPhone16,2", 45.4)
        val laptop = device(2, "Mac", 45.4).copy(modelName = "MacBook Pro")
        val desktop = device(3, "Mac", 45.4).copy(modelName = "iMac")
        val unnamed = device(4, "", 45.4).copy(name = "Alice's iPhone")
        assertEquals(FinderMapDeviceKind.IPhone, phone.mapDeviceKind())
        assertEquals(FinderMapDeviceKind.Laptop, laptop.mapDeviceKind())
        assertEquals(FinderMapDeviceKind.Desktop, desktop.mapDeviceKind())
        assertEquals(FinderMapDeviceKind.Unknown, unnamed.mapDeviceKind())
        assertNotEquals(phone.deviceAvatar(), laptop.deviceAvatar())
        assertNotEquals(laptop.deviceAvatar(), desktop.deviceAvatar())
        assertEquals(FinderMapDeviceKind.Watch, device(5, "Watch7,1", 45.4).mapDeviceKind())
        assertEquals(FinderMapDeviceKind.Earbuds, device(6, "AirPods Pro", 45.4).mapDeviceKind())
        assertEquals(FinderMapDeviceKind.Tablet, device(7, "iPad14,3", 45.4).mapDeviceKind())
    }
}
