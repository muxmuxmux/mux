package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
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
import kotlinx.serialization.json.encodeToJsonElement
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ChatActionsMenuOffscreenTest {
    @Test
    fun theMenuNeverActsOnThePreviousThreadWhileTheNextOneLoads() = runTest {
        val next = CompletableDeferred<Unit>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                if (method != "thread.state") return JsonNull
                if (params["thread_id"] == JsonPrimitive("p/1")) return MostJson.encodeToJsonElement(ThreadState("p/1", archived = true))
                next.await()
                return MostJson.encodeToJsonElement(ThreadState("p/2", archived = false))
            }
        })
        var thread by mutableStateOf("p/1")
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 480),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(360, 480).use { surface ->
                scene.setContent { MaterialTheme { ThreadMenuButton(api, threadId = thread) } }
                var frame = 0L
                fun render() = repeat(6) {
                    Snapshot.sendApplyNotifications()
                    runCurrent()
                    scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                fun label(text: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.firstOrNull { node ->
                    node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == text } == true ||
                        node.config.getOrNull(SemanticsProperties.ContentDescription)?.contains(text) == true
                }
                render()
                assertTrue(assertNotNull(label("Chat actions")?.config?.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                render()
                assertNotNull(label("Unarchive"))

                thread = "p/2"
                render()
                assertNull(label("Unarchive"), "the menu still offered the previous thread's action")
                assertNotNull(label("Archive"))
                next.complete(Unit)
                render()
                assertNotNull(label("Archive"))
            }
        } finally { scene.close() }
    }
}
