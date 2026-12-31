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
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import kotlin.test.fail

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class RemovedChannelOffscreenTest {
    @Test
    fun showsPendingMessageReadsOverCachedRowsAndReplacesProgressWithFailureOrEmptyState() = runTest {
        val testEvents = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val pages = List(3) { CompletableDeferred<List<Item>>() }
        var requests = 0
        val api = Api(object : CoreClient {
            override val events = testEvents
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "conversation.get" -> MostJson.encodeToJsonElement(
                    Conversation(17, accountId = "fixture", network = "telegram", kind = "dm", title = "Fixture chat"),
                )
                "channel.items" -> MostJson.encodeToJsonElement(pages[requests++].await())
                "accounts.list" -> buildJsonArray {}
                "draft.get", "prefs.get" -> buildJsonObject {}
                else -> JsonNull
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
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 720),
                coroutineContext = coroutineContext, platformContext = platform)
            try {
                Surface.makeRasterN32Premul(360, 720).use { surface ->
                    scene.setContent { MaterialTheme { ChannelScreen(api, 17, "Fixture chat", onBack = {}) } }
                    var frame = 0L
                    fun render() = repeat(6) {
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
                    // Rows are decoded on another thread, which the test clock does not drive.
                    fun until(what: String, ready: () -> Boolean) {
                        repeat(1_000) {
                            render()
                            if (ready()) return
                            java.lang.Thread.sleep(10)
                        }
                        fail("Not shown: $what")
                    }
                    fun changed(id: Long) = testEvents.tryEmit(buildJsonObject {
                        put("type", "item.changed")
                        put("conversation_id", id)
                    })
                    render()
                    assertEquals(1, requests)
                    assertNotNull(label("Loading messages"))
                    assertNull(label("No messages yet."))

                    pages[0].complete(listOf(Item(31, conversationId = 17, accountId = "fixture", kind = "message",
                        nativeId = "fixture-message", ts = 100, summary = "Cached message")))
                    until("the first page") { label("Cached message") != null && label("Loading messages") == null }
                    assertTrue(changed(33))
                    advanceTimeBy(400)
                    render()
                    assertEquals(1, requests)

                    assertTrue(changed(17))
                    render()
                    assertEquals(2, requests)
                    assertNotNull(label("Cached message"))
                    assertNotNull(label("Loading messages"))
                    pages[1].completeExceptionally(CoreError("Fixture read failed"))
                    render()
                    assertNotNull(label("Cached message"))
                    assertNotNull(label("Fixture read failed"))
                    assertNull(label("Loading messages"))

                    val retry = assertNotNull(label("Retry")?.config?.getOrNull(SemanticsActions.OnClick)?.action)
                    assertTrue(retry())
                    advanceTimeBy(400)
                    render()
                    assertEquals(3, requests)
                    assertNotNull(label("Loading messages"))
                    pages[2].complete(emptyList())
                    until("the empty state") { label("No messages yet.") != null && label("Loading messages") == null }
                }
            } finally { scene.close() }
        } finally { Dispatchers.resetMain() }
    }

    @Test
    fun staleMailOpensAnExplicitBackStateWithoutMarkingItRead() = runTest {
        val requestMethods = mutableListOf<String>()
        var back = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                requestMethods += method
                return when (method) {
                    "conversation.get" -> MostJson.encodeToJsonElement(
                        Conversation(17, accountId = "fixture", network = "gmail", kind = "email_thread",
                            title = "Older email", archived = true, lastActivityTs = 100),
                    )
                    "channel.items", "accounts.list" -> buildJsonArray {}
                    "draft.get", "prefs.get" -> buildJsonObject {}
                    else -> JsonNull
                }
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
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 720),
                coroutineContext = coroutineContext, platformContext = platform)
            try {
                Surface.makeRasterN32Premul(360, 720).use { surface ->
                    scene.setContent { MaterialTheme { ChannelScreen(api, 17, "Older email", onBack = { back++ }) } }
                    repeat(8) { frame ->
                        scene.render(surface.canvas.asComposeCanvas(), frame * 16_000_000L)
                        runCurrent()
                    }
                    fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                        yield(this@nodes)
                        children.forEach { yieldAll(it.nodes()) }
                    }
                    fun label(text: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.firstOrNull { node ->
                        node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == text } == true
                    }
                    assertNotNull(label("This conversation is no longer available."))
                    val close = assertNotNull(label("Back")?.config?.getOrNull(SemanticsActions.OnClick)?.action)
                    assertTrue(close())
                    assertEquals(1, back)
                    assertTrue(requestMethods.indexOf("conversation.get") < requestMethods.indexOf("channel.items"))
                    assertTrue("channel.mark_read" !in requestMethods)
                }
            } finally { scene.close() }
        } finally { Dispatchers.resetMain() }
    }
}
