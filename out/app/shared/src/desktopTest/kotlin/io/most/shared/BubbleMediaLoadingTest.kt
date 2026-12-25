package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.mutableStateOf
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
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class BubbleMediaLoadingTest {
    @Test
    fun imageShowsProgressOnlyWhileItsFileIsBeingResolved() = runTest {
        val file = CompletableDeferred<JsonElement>()
        var lookups = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("media.path", method)
                lookups++
                return file.await()
            }
        })
        val item = mutableStateOf(Item(1, kind = "message", blobRef = "fixture", summary = "Photo",
            payload = buildJsonObject { put("msgtype", "m.image") }))
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(260, 180),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(260, 180).use { surface ->
                fun frame() = repeat(3) {
                    scene.render(surface.canvas.asComposeCanvas(), testScheduler.currentTime * 1_000_000)
                    advanceTimeBy(16)
                    runCurrent()
                }
                fun SemanticsNode.hasLabel(label: String): Boolean =
                    label in config.getOrNull(SemanticsProperties.ContentDescription).orEmpty() || children.any { it.hasLabel(label) }
                fun hasLabel(label: String) = owners.any { it.rootSemanticsNode.hasLabel(label) }

                scene.setContent { MaterialTheme { BubbleMedia(api, item.value) } }
                frame()
                assertTrue(hasLabel("Loading image"))
                assertFalse(hasLabel("Image preview unavailable"))

                file.complete(JsonNull)
                frame()
                assertFalse(hasLabel("Loading image"))
                assertTrue(hasLabel("Image preview unavailable"))

                item.value = item.value.copy(id = 2, blobRef = "")
                frame()
                assertFalse(hasLabel("Loading image"))
                assertTrue(hasLabel("Image preview unavailable"))
                assertEquals(1, lookups)
            }
        } finally {
            scene.close()
        }
    }
}
