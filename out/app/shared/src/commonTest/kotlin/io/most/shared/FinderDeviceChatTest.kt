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
    fun mapClustersOnlySavedPositionsAndKeepsBothDeviceThreads() {
        val snapshot = MostJson.decodeFromString<FinderDeviceSummary>(
            """{"provider":"applefindmy","account_id":"applefindmy:1","device_id":"one","name":"Tablet",
                "conversation_id":7,"location":{"lat":45.4,"lng":-75.7}}""",
        )
        val devices = listOf(
            snapshot,
            snapshot.copy(conversationId = 8, deviceId = "two", name = "Headphones"),
            snapshot.copy(conversationId = 9, deviceId = "three", location = null),
            snapshot.copy(conversationId = 10, deviceId = "four", location = snapshot.location?.copy(lat = 100.0)),
        )
        val projection = MapProjection(GeoCamera(45.4, -75.7, 13), 256.0, 400.0, 400.0)
        assertEquals(listOf(7L, 8L), finderMapMarkers(devices, projection, 40f).single().devices.map { it.conversationId })
    }

    @Test
    fun openingAnExactDeviceEnablesOnlyThatMapsDevicesLayerByDefault() {
        assertFalse(finderMapLayerOn(target = null, choice = null))
        assertTrue(finderMapLayerOn(target = 7, choice = null))
        assertFalse(finderMapLayerOn(target = 7, choice = false))
    }

    @Test
    fun aFocusedMapDistinguishesADeviceLosingItsPointFromLosingAccessToTheDevice() {
        val device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "fixture-device", provider = "applefindmy", name = "Tablet", conversationId = 7,
        )
        assertEquals("This device no longer has a saved location", FinderDevicesState(listOf(device)).mapNotice(focused = true))
        assertEquals("This device is unavailable in the active profile", FinderDevicesState().mapNotice(focused = true))
    }

    @Test
    fun mineOnlyUsesVerifiedMyProfileOwnership() {
        val device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "device", provider = "applefindmy", name = "Tablet",
            conversationId = 7, personId = 1, relationship = "owned",
        )
        val mine = device.copy(conversationId = 8, inMyProfile = true)
        val shared = device.copy(conversationId = 9, relationship = "family_shared")
        val state = FinderDevicesState(listOf(device, mine, shared))
        assertEquals(listOf(7L, 8L, 9L), state.visibleOnMap(false).devices.map { it.conversationId })
        assertEquals(listOf(8L), state.visibleOnMap(true).devices.map { it.conversationId })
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
