package io.most.shared

import androidx.compose.material3.Text
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class FinderMapReadOffscreenTest {
    @Test
    fun aFinderEventMovesTheSameContactMarkerAndClearsItWhenItsPositionIsGone() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 1)
        var device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "fixture-device",
            name = "Tablet", status = "unknown", conversationId = 7, provider = "applefindmy",
            location = FinderLocation(45.4, -75.7), personId = 3, mapContact = FinderMapContact(3, "Alice"),
        )
        var reads = 0
        var readFails = false
        var shownMarker: GraphMapPerson? = null
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("finder.devices.thread", method)
                assertEquals(buildJsonObject {
                    put("conversation_id", 7L)
                    put("profile_id", "fixture-profile")
                    put("with_map_contact", true)
                }, params)
                reads++
                if (readFails) error("Fixture local read unavailable")
                return MostJson.encodeToJsonElement(device)
            }
        })
        buttonScene({
            val state = rememberFinderDevices(
                api, "fixture-profile", enabled = true, conversationId = 7, withMapContact = true,
            )
            val markers = finderContactMarkers(state.visibleOnMap(mineOnly = false), 0)
            state.focusNotice(mineOnly = false)?.let { Text(it) }
            val marker = markers.values.singleOrNull()
            SideEffect { shownMarker = marker }
            marker?.let { Text(it.name) }
        }) {
            assertEquals(1, reads)
            assertTrue(shows("Alice"))
            val first = checkNotNull(shownMarker)
            assertEquals(45.4, first.lat)
            assertEquals(7L, first.observationId)

            device = device.copy(location = FinderLocation(45.5, -75.7))
            assertTrue(events.tryEmit(buildJsonObject { put("type", "finder.devices.changed") }))
            frame()
            val moved = checkNotNull(shownMarker)
            assertEquals(2, reads)
            assertEquals(first.stableKey, moved.stableKey)
            assertEquals(first.observationId, moved.observationId)
            assertEquals(45.5, moved.lat)

            readFails = true
            assertTrue(events.tryEmit(buildJsonObject { put("type", "finder.devices.changed") }))
            frame()
            assertEquals(3, reads)
            assertEquals(moved, shownMarker)

            readFails = false
            device = device.copy(location = null)
            assertTrue(events.tryEmit(buildJsonObject { put("type", "finder.devices.changed") }))
            frame()
            assertEquals(4, reads)
            assertFalse(shows("Alice"))
            assertTrue(shows("This device has no saved location"))
        }
    }

    @Test
    fun normalContactCardOpensTheSelectedObservationInItsExactDeviceChat() = runTest {
        val first = FinderDeviceSummary(accountId = "fixture-one", provider = "applefindmy", deviceId = "one", name = "Tablet",
            conversationId = 7, personId = 3, mapContact = FinderMapContact(3, "Alice"),
            location = FinderLocation(45.4, -75.7))
        val second = first.copy(accountId = "fixture-two", deviceId = "two", conversationId = 8)
        val observations = listOf(first, second)
        val marker = finderContactMarkers(observations, 0).values.single { it.observationId == second.conversationId }
        val selection = MapCardSelection.Observation(marker.observationId)
        var openedPerson: Long? = null
        var openedDevice: Long? = null
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = error("Unexpected call: $method")
        })
        buttonScene({
            PersonMapCard(api, MapPersonCard(marker.id, marker.name, marker.avatar, "", MapsTarget()),
                focus = null, fallback = null, selection = selection, bodyHeight = 168.dp, evidenceRevision = 0,
                onProfile = { openedPerson = marker.id }, onPhotos = {}, onSelectPlace = {}, onClose = {}, onExternal = {},
                observations = observations,
                selectedObservation = observations.single { it.conversationId == selection.id },
                onOpenObservation = { openedDevice = it.conversationId })
        }) {
            press("Alice")
            press("Open device chat")
            assertEquals(3L, openedPerson)
            assertEquals(8L, openedDevice)
        }
    }
}
