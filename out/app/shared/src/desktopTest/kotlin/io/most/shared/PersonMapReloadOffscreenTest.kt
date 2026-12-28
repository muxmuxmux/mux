package io.most.shared

import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The profile's map preview reads the core once for the changes that arrive together. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class PersonMapReloadOffscreenTest {
    @Test
    fun changesDuringAReadOrInTheBackgroundShareTheNextOne() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        var reads = 0
        var failRead = 0
        var gate: CompletableDeferred<Unit>? = CompletableDeferred()
        val api = Api(object : CoreClient {
            override val events = events
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("graph.map.person", method)
                val read = ++reads
                gate?.await()
                if (read == failRead) error("Fixture read denied")
                return MostJson.encodeToJsonElement(PersonMapFocus(1, name = "Alice $read"))
            }
        })
        var shown = ProfileMapRead()
        fun changes() = repeat(5) { assertTrue(events.tryEmit(buildJsonObject { put("type", "graph.changed") })) }
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(100, 100), coroutineContext = coroutineContext)
            try {
                Surface.makeRasterN32Premul(100, 100).use { surface ->
                    scene.setContent { shown = rememberProfileMap(api, 1, enabled = true) }
                    var frame = 0L
                    fun render() = repeat(6) {
                        scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                        runCurrent()
                    }
                    render()
                    assertEquals(1, reads)
                    assertTrue(shown.loading)
                    changes()
                    render()
                    assertEquals(1, reads)
                    gate?.complete(Unit)
                    gate = null
                    render()
                    assertEquals(2, reads)
                    assertEquals("Alice 2", shown.focus?.name)
                    assertTrue(!shown.loading && !shown.failed)

                    AppForeground.set(false)
                    changes()
                    render()
                    assertEquals(2, reads)
                    AppForeground.set(true)
                    render()
                    assertEquals(3, reads)
                    assertEquals("Alice 3", shown.focus?.name)

                    gate = CompletableDeferred()
                    changes()
                    render()
                    assertEquals(4, reads)
                    assertEquals("Alice 3", shown.focus?.name)
                    assertTrue(events.tryEmit(buildJsonObject { put("type", "profiles.changed") }))
                    render()
                    assertNull(shown.focus)
                    assertTrue(shown.loading)
                    failRead = 5
                    gate?.complete(Unit)
                    gate = null
                    render()
                    assertEquals(5, reads)
                    assertNull(shown.focus)
                    assertTrue(shown.failed)
                }
            } finally { scene.close() }
        } finally {
            AppForeground.set(true)
            Dispatchers.resetMain()
        }
    }
}
