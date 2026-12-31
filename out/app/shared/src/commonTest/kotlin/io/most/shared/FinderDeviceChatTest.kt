package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlinx.serialization.decodeFromString

class FinderDeviceChatTest {
    @Test
    fun deviceTimelineKeepsRecordedObservationsInChatOrder() {
        val older = FinderStatusObservation("online", 100, 80)
        val newer = FinderStatusObservation("offline", 200, 90)
        val device = FinderDeviceSummary(
            "applefindmy:fixture", "applefindmy", "fixture-tablet", "Tablet", status = newer.status,
            recordedAt = newer.recordedAt, lastSeenAt = newer.lastSeenAt, history = listOf(older, newer),
        )
        assertEquals(listOf(newer, older), device.statusTimeline())
    }

    @Test
    fun repeatedProviderStatusDoesNotHideRealTransitions() {
        val latest = FinderStatusObservation("unknown", 500, 450)
        val offline = FinderStatusObservation("offline", 300, 280)
        val earlierUnknown = FinderStatusObservation("unknown", 100, 75)
        val device = FinderDeviceSummary(
            "applefindmy:fixture", "applefindmy", "one", "Tablet", source = "provider",
            status = latest.status, recordedAt = latest.recordedAt, lastSeenAt = latest.lastSeenAt,
            history = listOf(FinderStatusObservation("unknown", 400, 390), offline,
                FinderStatusObservation("offline", 200, 190), earlierUnknown),
        )
        assertEquals(listOf(latest, offline, earlierUnknown), device.statusTimeline())
    }

    @Test
    fun anExactDeviceThreadOpensItsChannel() {
        val google = Thread(
            id = "p/1", kind = "person", personId = 1, title = "Tablet",
            networks = listOf("googlefindhub"), conversationId = 70, conversationIds = listOf(71),
        )
        assertEquals(Screen.Channel(71, "Tablet"), threadScreen(google))

        val apple = google.copy(networks = listOf("applefindmy"), conversationIds = emptyList())
        assertEquals(Screen.Channel(70, "Tablet"), threadScreen(apple))
    }

    @Test
    fun aMergedContactDoesNotOpenAnArbitraryDevice() {
        val person = Thread(
            id = "p/1", kind = "person", personId = 1, title = "Alice",
            networks = listOf("googlefindhub"), conversationId = 71, conversationIds = listOf(71, 72),
        )
        assertEquals(Screen.Person(1), threadScreen(person))
        assertEquals(Screen.Person(1), threadScreen(person.copy(
            networks = listOf("googlefindhub", "signal"), conversationIds = listOf(71),
        )))
    }

    @Test
    fun aStatusBelongsToTheExactAccountProviderAndConversation() {
        val device = MostJson.decodeFromString<FinderDeviceSummary>(
            """{"provider":"googlefindhub","account_id":"googlefindhub:1","device_id":"one","name":"Tablet","conversation_id":7,
                "status":"offline","recorded_at":1766000000000,"history":[{"status":"online","recorded_at":1765999000000}]}""",
        )
        val conversation = Conversation(7, accountId = "googlefindhub:1", network = "googlefindhub", title = "Tablet")
        assertTrue(device.belongsTo(conversation))
        assertFalse(device.belongsTo(conversation.copy(id = 8)))
        assertFalse(device.belongsTo(conversation.copy(accountId = "googlefindhub:2")))
        assertFalse(device.belongsTo(conversation.copy(network = "applefindmy")))
        assertEquals("Reported offline", finderReportedStatus(device.status))
        assertEquals("Reported online", finderReportedStatus(device.history.single().status))
    }

    @Test
    fun contactMarkerLayoutKeepsTwoNearbyObservationsAndAnOrdinaryContact() {
        val snapshot = MostJson.decodeFromString<FinderDeviceSummary>(
            """{"provider":"applefindmy","account_id":"applefindmy:1","device_id":"one","name":"Tablet",
                "person_id":3,"map_contact":{"id":3,"name":"Alice","avatar":"mxc://fixture/avatar"},
                "device_type":"iPad","avatar":"mxc://fixture/tablet","in_my_profile":true,
                "conversation_id":7,"location":{"lat":45.4,"lng":-75.7}}""",
        )
        val devices = listOf(
            snapshot,
            // Nearby on screen, but farther apart than the geographic co-location tolerance.
            snapshot.copy(conversationId = 8, deviceId = "two", name = "Headphones", avatar = "", deviceType = "AirPods",
                relationship = "family_shared", inMyProfile = false, location = snapshot.location?.copy(lng = -75.699)),
            snapshot.copy(conversationId = 9, deviceId = "three", location = null),
            snapshot.copy(conversationId = 10, deviceId = "four", location = snapshot.location?.copy(lat = 100.0)),
            snapshot.copy(conversationId = 11, deviceId = "five", mapContact = null),
        )
        val ordinary = GraphMapPerson(id = 4, name = "Bob", lat = 45.4, lon = -75.7)
        val markers = finderMapLocations(devices, 0).markers + (ordinary.stableKey to ordinary)
        val projection = MapProjection(GeoCamera(45.4, -75.7, 13), 256.0, 400.0, 400.0)
        val placed = MapPeopleLayout(markers.values, exact = false, zoom = 13.0, tilePx = 256.0, density = 1f)
            .visible(projection, mapPersonDp(13.0), margin = 0f)
        assertEquals(setOf("Alice", "Bob"), placed.map { it.person.name }.toSet())
        assertEquals(setOf(0L, 7L, 8L), placed.map { it.person.observationId }.toSet())
        assertEquals(3, placed.map { it.slot }.distinct().size)
        val ownMarker = placed.single { it.person.observationId == 7L }.person
        val familyMarker = placed.single { it.person.observationId == 8L }.person
        assertEquals("mxc://fixture/tablet", ownMarker.avatar)
        assertEquals("", familyMarker.avatar)
        assertEquals(3L, familyMarker.id)
        assertTrue(ownMarker.avatarFallback != null && familyMarker.avatarFallback != null &&
            ownMarker.avatarFallback != familyMarker.avatarFallback)
        assertEquals(listOf(7L, 8L), FinderDevicesState(devices).visibleOnMap(mineOnly = false).map { it.conversationId })
        assertEquals(listOf(7L), FinderDevicesState(devices).visibleOnMap(mineOnly = true).map { it.conversationId })
        assertEquals("Headphones", devices[1].observationDetail(emptyList())?.target?.label)
    }

    @Test
    fun onlyFreshProviderLocationIsLiveAndAnUpdateRetainsItsMarker() {
        val device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "device", provider = "applefindmy", name = "Tablet",
            conversationId = 7, personId = 3, mapContact = FinderMapContact(3, "Alice"), source = "provider",
            location = FinderLocation(45.4, -75.7, current = true), recordedAt = 950_000, lastSeenAt = 900_000,
        )
        val fresh = checkNotNull(device.contactMapMarker(1_000_000))
        assertTrue(fresh.observationLive)
        assertFalse(device.hasLiveLocation(899_999))
        assertTrue(device.hasLiveLocation(1_500_000))
        assertFalse(device.hasLiveLocation(1_800_000))
        assertFalse(device.copy(recordedAt = 1_800_000).hasLiveLocation(1_800_000))
        assertFalse(device.copy(source = "manual").hasLiveLocation(1_000_000))
        assertFalse(device.copy(location = device.location?.copy(current = false)).hasLiveLocation(1_000_000))
        val moved = checkNotNull(device.copy(location = FinderLocation(45.0, -75.0, current = true),
            lastSeenAt = 1_001_000).contactMapMarker(1_001_100))
        assertEquals(fresh.stableKey, moved.stableKey)
        assertEquals(45.0, moved.lat)
    }

    @Test
    fun retainedPointUsesItsOwnReportAgeWithoutBecomingLiveAgain() {
        val reported = 1_000_000L
        val later = reported + 15 * 60_000
        val device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "fixture-device", provider = "applefindmy", name = "Tablet",
            conversationId = 7, personId = 3, mapContact = FinderMapContact(3, "Alice"), source = "provider",
            location = FinderLocation(45.4, -75.7, current = true, observedAt = reported, receivedAt = reported),
            lastSeenAt = later, recordedAt = later,
        )
        assertEquals(reported, device.locationReportTime())
        assertTrue(device.hasLiveLocation(reported + 60_000))
        val retained = checkNotNull(device.contactMapMarker(later))
        assertFalse(retained.observationLive)
        val threeDaysLater = reported + 3 * 24 * 60 * 60_000L
        assertEquals(listOf(device), FinderDevicesState(listOf(device), failed = true).visibleOnMap(false))
        val old = checkNotNull(device.contactMapMarker(threeDaysLater))
        assertEquals(retained.stableKey, old.stableKey)
        assertFalse(old.observationLive)
        assertNull(FinderDevicesState(listOf(device), failed = true).focusNotice(mineOnly = false))
        val disabled = device.copy(locationDisabled = true)
        assertNull(disabled.contactMapMarker(threeDaysLater))
        assertEquals("The Find service has disabled location for this device",
            FinderDevicesState(listOf(disabled)).focusNotice(mineOnly = false))
        val undated = device.copy(location = device.location?.copy(observedAt = 0))
        assertEquals(0L, undated.locationReportTime())
        assertFalse(undated.hasLiveLocation(later))
        assertEquals(retained.stableKey, undated.contactMapMarker(later)?.stableKey)
    }

    @Test
    fun aFocusedMapDistinguishesADeviceLosingItsPointFromLosingAccessToTheDevice() {
        val device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "fixture-device", provider = "applefindmy", name = "Tablet", conversationId = 7,
        )
        assertEquals("This device has no saved location", FinderDevicesState(listOf(device)).focusNotice(mineOnly = false))
        assertEquals("This device is unavailable in the active profile", FinderDevicesState().focusNotice(mineOnly = false))
    }

    @Test
    fun mineOnlyUsesVerifiedMyProfileOwnership() {
        val device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "device", provider = "applefindmy", name = "Tablet",
            conversationId = 7, personId = 1, relationship = "owned",
            mapContact = FinderMapContact(1, "Tablet"), location = FinderLocation(45.4, -75.7),
        )
        val mine = device.copy(conversationId = 8, inMyProfile = true)
        val shared = device.copy(conversationId = 9, relationship = "family_shared")
        val state = FinderDevicesState(listOf(device, mine, shared))
        assertEquals(listOf(7L, 8L, 9L), state.visibleOnMap(false).map { it.conversationId })
        assertEquals(listOf(8L), state.visibleOnMap(true).map { it.conversationId })
    }

    @Test
    fun onlyAnAvailablePairingOfTheExpectedKindOffersAnAction() {
        val route = FinderPairedRoute("kde:verified", "kdeconnect", "Tablet", canOpen = true, canPing = true)
        assertTrue(route.pingAvailable)
        assertFalse(route.openAvailable)
        assertFalse(route.copy(canPing = false).pingAvailable)
        assertFalse(route.copy(routeId = "").pingAvailable)

        val mux = route.copy(routeId = "mux:verified", network = "muxchat")
        assertTrue(mux.openAvailable)
        assertFalse(mux.pingAvailable)
        assertFalse(mux.copy(canOpen = false).openAvailable)
        assertFalse(mux.copy(network = "googlefindhub").openAvailable)
    }

    @Test
    fun sameNamedPairingsShowDistinctVerificationLabels() {
        val first = MostJson.decodeFromString<FinderPairedRoute>(
            """{"route_id":"first-route","network":"kdeconnect","name":"Tablet","verification":"a1b2c3"}""",
        )
        val second = MostJson.decodeFromString<FinderPairedRoute>(
            """{"route_id":"second-route","network":"kdeconnect","name":"Tablet","verification":"d4e5f6"}""",
        )
        assertEquals(first.name, second.name)
        assertEquals("Pairing ID a1b2c3", first.pairingLabel)
        assertEquals("Pairing ID d4e5f6", second.pairingLabel)
        assertEquals("first-route", first.routeId)
        assertEquals("second-route", second.routeId)
        assertNull(first.copy(verification = "").pairingLabel)
    }
}
