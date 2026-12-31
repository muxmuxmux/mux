package io.most.shared

import androidx.compose.material3.Text
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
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

@OptIn(ExperimentalCoroutinesApi::class)
class LiveMapOffscreenTest {
    @Test
    fun stoppedSharesLeaveTheContactMapMarkers() = runTest {
        val changes = MutableSharedFlow<JsonObject>(extraBufferCapacity = 1)
        val now = nowMillis()
        var shares = listOf(LivePosition(personId = 1, name = "Alice", lat = 45.4, lng = -75.7,
            updatedTs = now, untilTs = now + 60_000))
        val api = Api(object : CoreClient {
            override val events = changes
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("live.map", method)
                assertEquals(buildJsonObject { put("profile", GlobalProfileId) }, params)
                return MostJson.encodeToJsonElement(shares)
            }
        })
        buttonScene({
            liveContactMarkers(rememberLivePositions(api).positions).values.forEach { marker ->
                Text("${marker.name} · ${marker.mapPresenceLabel(online = false)}")
            }
        }) {
            assertTrue(shows("Alice · Live location"))
            shares = emptyList()
            assertTrue(changes.tryEmit(buildJsonObject { put("type", "item.changed") }))
            advanceTimeBy(2_100)
            frame()
            assertFalse(shows("Alice · Live location"))
        }
    }
}
