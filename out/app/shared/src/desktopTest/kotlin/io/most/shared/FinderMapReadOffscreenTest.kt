package io.most.shared

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.ui.Modifier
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
    fun theFocusedMapReadsTheExactDeviceInProfileAndExplainsWhenItsPositionIsGone() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 1)
        var device = FinderDeviceSummary(
            accountId = "fixture-account", deviceId = "fixture-device",
            name = "Tablet", status = "unknown", conversationId = 7, provider = "applefindmy",
            location = FinderLocation(45.4, -75.7),
        )
        var reads = 0
        var selected = emptyList<Long>()
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("finder.devices.thread", method)
                assertEquals(buildJsonObject {
                    put("conversation_id", 7L)
                    put("profile_id", "fixture-profile")
                }, params)
                reads++
                return MostJson.encodeToJsonElement(device)
            }
        })
        buttonScene({
            val state = rememberFinderDevices(
                api, "fixture-profile", enabled = finderMapLayerOn(7, null), conversationId = 7,
            )
            FinderMapPins(api, state.devices, GeoCamera(45.4, -75.7, 13), { selected = it }, Modifier.fillMaxSize())
            state.mapNotice(focused = true)?.let { androidx.compose.material3.Text(it) }
        }) {
            assertEquals(1, reads)
            assertTrue(shows("Tablet · Apple Find My"))
            press("Tablet · Apple Find My")
            assertEquals(listOf(7L), selected)
            device = device.copy(location = null)
            assertTrue(events.tryEmit(buildJsonObject { put("type", "finder.devices.changed") }))
            frame()
            assertEquals(2, reads)
            assertFalse(shows("Tablet · Apple Find My"))
            assertTrue(shows("This device no longer has a saved location"))
        }
    }
}
