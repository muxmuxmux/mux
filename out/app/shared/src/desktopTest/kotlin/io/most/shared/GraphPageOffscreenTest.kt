package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import java.util.concurrent.CopyOnWriteArrayList
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** The Graph page's reads and what it keeps (graph.md "Graph page", "Advanced"). */
class GraphPageOffscreenTest {
    private class Core : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        /** The graph.network reads so far, each answered by its own gate. */
        val reads = mutableListOf<CompletableDeferred<GraphNetwork>>()
        /** The last write can come from another thread, once the page is gone. */
        val writes = CopyOnWriteArrayList<String>()
        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "graph.network" -> MostJson.encodeToJsonElement(CompletableDeferred<GraphNetwork>().also { reads += it }.await())
            "accounts.list" -> JsonArray(emptyList())
            "prefs.set" -> {
                writes += assertNotNull(params["value"] as? JsonPrimitive).content
                JsonNull
            }
            else -> JsonNull
        }
    }

    @Test
    fun aChangeDuringAReadDoesNotDiscardIt() = runTest {
        val core = Core()
        val api = Api(core)
        frameScene(content = { GraphNetworkScreen(api, onBack = {}, onOpenProfile = {}, onOpenNameGroup = { _, _, _ -> }) }) {
            assertEquals(1, core.reads.size)
            assertTrue(core.events.tryEmit(buildJsonObject { put("type", "graph.changed") }))
            frame()
            assertEquals(1, core.reads.size, "a second read ran beside the first")
            assertFalse(shows("Graph is off."))
            core.reads[0].complete(GraphNetwork(state = "off"))
            frame()
            assertTrue(shows("Graph is off."), "the finished read was thrown away")
            assertEquals(2, core.reads.size, "the change was not read")
        }
    }

    @Test
    fun sliderChangesAreKeptOnceAndTheLastOneSurvivesLeaving() = runTest {
        val core = Core()
        val api = Api(core)
        val loaded = ForceOverrides(spacing = 1f)
        var overrides by mutableStateOf(loaded)
        var open by mutableStateOf(true)
        frameScene(content = { if (open) SaveForceOverrides(api, overrides, loaded) }) {
            pass(600)
            assertEquals(emptyList(), core.writes.toList(), "the loaded value was written back")
            overrides = ForceOverrides(spacing = 1.5f)
            frame()
            overrides = ForceOverrides(spacing = 2f)
            frame()
            pass(600)
            val first = ForceOverrides(spacing = 2f).encode()
            assertEquals(listOf(first), core.writes.toList())
            val last = ForceOverrides(spacing = 2.5f)
            overrides = last
            frame()
            open = false
            frame()
            repeat(1_000) {
                if (core.writes.size < 2) java.lang.Thread.sleep(10)
            }
            assertEquals(listOf(first, last.encode()), core.writes.toList())
        }
    }
}
