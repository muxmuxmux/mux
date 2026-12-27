package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class AlbumGridOffscreenTest {
    @Test
    fun theOpenGridOffersSaveAllAndReportsPartialResults() = runTest {
        val album = Album(listOf(Item(1, blobRef = "first"), Item(2, blobRef = "missing"), Item(3, blobRef = "earlier")))
        val writes = mutableListOf<String>()
        val finishFirst = CompletableDeferred<Unit>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                check(method == "media.path")
                val ref = (params.getValue("uri") as JsonPrimitive).content.substringAfterLast('/')
                return if (ref == "missing") JsonNull else buildJsonObject { put("path", "/fixture/$ref") }
            }
        })
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 450),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(360, 450).use { surface ->
                var nanos = 0L
                fun frame() = repeat(8) {
                    scene.render(surface.canvas.asComposeCanvas(), nanos)
                    nanos += 16_000_000
                    runCurrent()
                }
                fun SemanticsNode.allNodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@allNodes)
                    children.forEach { yieldAll(it.allNodes()) }
                }
                fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.allNodes() }
                fun SemanticsNode.hasText(label: String) =
                    config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == label }
                scene.setContent {
                    MaterialTheme {
                        AlbumGrid(api, album, onClose = {}, save = {
                            writes += it.path
                            if (it.path.endsWith("/first")) {
                                finishFirst.await()
                                GallerySave.Saved
                            } else GallerySave.AlreadySaved
                        })
                    }
                }
                frame()
                assertTrue(writes.isEmpty())
                val click = assertNotNull(nodes().firstNotNullOfOrNull { node ->
                    node.config.getOrNull(SemanticsActions.OnClick)?.action
                        ?.takeIf { node.allNodes().any { it.hasText("Save all") } }
                })
                assertTrue(click())
                frame()
                assertTrue(nodes().any { it.hasText("Saving…") })
                assertEquals(listOf("/fixture/first"), writes)
                finishFirst.complete(Unit)
                frame()
                assertTrue(nodes().any { it.hasText("Saved 1 · 1 already saved · 1 unavailable") })
                assertEquals(listOf("/fixture/first", "/fixture/earlier"), writes)
            }
        } finally {
            scene.close()
        }
    }
}
