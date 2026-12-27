package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** The Requests view while its list is read again for another profile (requests.md "Requests view"). */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class RequestsOffscreenTest {
    private class Source {
        var reads = 0
        val answer = CompletableDeferred<RequestList>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("requests.list", method)
                reads++
                return MostJson.encodeToJsonElement(answer.await())
            }
        })
    }

    @Test
    fun aReadAbandonedForAnotherIsNotAnEmptyList() = runTest {
        val left = Source()
        val current = Source()
        var source by mutableStateOf(left)
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 720),
                coroutineContext = coroutineContext, platformContext = platform)
            try {
                Surface.makeRasterN32Premul(360, 720).use { surface ->
                    scene.setContent {
                        MaterialTheme { RequestsList(source.api, onOpenConversation = { _, _ -> }) }
                    }
                    var frame = 0L
                    fun render() = repeat(6) {
                        scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                        runCurrent()
                    }
                    fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                        yield(this@nodes)
                        children.forEach { yieldAll(it.nodes()) }
                    }
                    fun shows(text: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.any { node ->
                        node.config.getOrNull(SemanticsProperties.Text)?.any { text in it.text } == true
                    }
                    render()
                    assertEquals(1, left.reads)
                    assertTrue(shows("Loading…"))

                    source = current
                    render()
                    assertEquals(1, current.reads)
                    assertTrue(shows("Loading…"))
                    assertFalse(shows("No requests."))

                    current.answer.complete(RequestList())
                    render()
                    assertTrue(shows("No requests."))
                }
            } finally { scene.close() }
        } finally { Dispatchers.resetMain() }
    }

    @Test
    fun aFailedFirstReadIsNotAnEmptyList() {
        val pushed = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        var failing = true
        val api = Api(object : CoreClient {
            override val events = pushed
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                if (method == "requests.refresh") return JsonNull
                assertEquals("requests.list", method)
                if (failing) throw CoreError("The core is busy")
                return MostJson.encodeToJsonElement(RequestList())
            }
        })
        MuxOffscreenPanel.test({ RequestsList(api, onOpenConversation = { _, _ -> }) }) { panel ->
            fun changed() {
                advanceTimeBy(500)
                assertTrue(pushed.tryEmit(buildJsonObject { put("type", "requests.changed") }))
                panel.frame()
            }
            assertTrue(panel.shows("The core is busy"))
            assertFalse(panel.mentions("No requests."))
            // Refresh reads the list again even when nothing at the networks changed.
            failing = false
            advanceTimeBy(500)
            panel.click("Refresh")
            assertFalse(panel.shows("The core is busy"))
            assertTrue(panel.mentions("No requests."))
            // A list that was read stays when a later read fails.
            failing = true
            changed()
            assertFalse(panel.shows("The core is busy"))
            assertTrue(panel.mentions("No requests."))
        }
    }
}
