package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.material3.Text
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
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
class MapLocationAccessOffscreenTest {
    @Test
    fun sameProfileAccessChangeClearsBothMapReadersBeforeARefreshCanFail() = runTest {
        val changes = MutableSharedFlow<JsonObject>(extraBufferCapacity = 4)
        val old = CompletableDeferred<Unit>()
        val denied = CompletableDeferred<Unit>()
        val calls = mutableMapOf<String, Int>()
        val now = nowMillis()
        val live = LivePosition(3, "Alice", lat = 45.4, lng = -75.7, updatedTs = now, untilTs = now + 60_000)
        val device = FinderDeviceSummary(accountId = "fixture-account", deviceId = "fixture-device", name = "Tablet",
            status = "offline", conversationId = 7, provider = "applefindmy", location = FinderLocation(45.6, -75.7),
            personId = 3, mapContact = FinderMapContact(3, "Alice"))
        val api = Api(object : CoreClient {
            override val events = changes
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                val key = when (method) {
                    "live.map" -> {
                        assertEquals(buildJsonObject { put("profile", GlobalProfileId) }, params)
                        "live"
                    }
                    "finder.devices.list" -> {
                        val person = params.long("person_id")
                        assertEquals(buildJsonObject {
                            if (person != null) put("person_id", 3L)
                            put("profile_id", GlobalProfileId)
                            put("with_map_contact", true)
                        }, params)
                        if (person == null) "world" else "contact"
                    }
                    else -> error("Unexpected map read: $method")
                }
                val read = calls.getOrElse(key) { 0 } + 1
                calls[key] = read
                if (read == 2) withContext(NonCancellable) { old.await() }
                if (read >= 3) {
                    denied.await()
                    error("Fixture profile no longer allows this source")
                }
                return if (key == "live") MostJson.encodeToJsonElement(listOf(live)) else MostJson.encodeToJsonElement(listOf(device))
            }
        })
        fun emit(type: String) = assertTrue(changes.tryEmit(buildJsonObject { put("type", type) }))
        try {
            buttonScene({
                val moving = rememberLivePositions(api).positions
                val world = rememberFinderDevices(api, GlobalProfileId, enabled = true, withMapContact = true)
                val preview = rememberFinderDevices(api, GlobalProfileId, enabled = true, personId = 3, withMapContact = true)
                Column {
                    if (liveContactMarkers(moving).isNotEmpty()) Text("Moving contact")
                    if (finderMapLocations(world.visibleOnMap(mineOnly = false), now).markers.isNotEmpty()) Text("World device")
                    if (finderMapLocations(preview.visibleOnMap(mineOnly = false), now).markers.isNotEmpty()) Text("Contact preview device")
                }
            }) {
                val labels = listOf("Moving contact", "World device", "Contact preview device")
                for (label in labels) assertTrue(shows(label), label)
                assertEquals(mapOf("live" to 1, "world" to 1, "contact" to 1), calls)
                emit("core.ready")
                advanceTimeBy(2_100)
                frame()
                assertEquals(mapOf("live" to 2, "world" to 2, "contact" to 2), calls)
                for (label in labels) assertTrue(shows(label), label)

                emit("profiles.changed")
                frame()
                for (label in labels) assertFalse(shows(label), label)
                assertEquals(mapOf("live" to 3, "world" to 3, "contact" to 3), calls)
                old.complete(Unit)
                frame()
                for (label in labels) assertFalse(shows(label), label)
                denied.complete(Unit)
                frame()
                for (label in labels) assertFalse(shows(label), label)
            }
        } finally {
            old.complete(Unit)
            denied.complete(Unit)
        }
    }
}
