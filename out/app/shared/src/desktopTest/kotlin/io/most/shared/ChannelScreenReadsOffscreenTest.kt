package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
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
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** What an open channel view reads from the core and when it marks its conversation read. */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ChannelScreenReadsOffscreenTest {
    private class Core : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val calls = mutableListOf<String>()
        var unread = 0
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method
            return when (method) {
                "conversation.get" -> MostJson.encodeToJsonElement(Conversation(17, accountId = "fixture", network = "messenger",
                    kind = "dm", title = "Alice Example", threadPersonId = 5, unreadCount = unread))
                "channel.items" -> buildJsonArray {
                    add(MostJson.encodeToJsonElement(Item(31, conversationId = 17, accountId = "fixture", nativeId = "fixture-message",
                        ts = 100, summary = "Hello")))
                }
                "channel.mark_read" -> { unread = 0; JsonNull }
                "person.get" -> MostJson.encodeToJsonElement(PersonDetail(5, displayName = "Alice Example"))
                "accounts.list" -> buildJsonArray {}
                "draft.get", "prefs.get" -> buildJsonObject {}
                else -> JsonNull
            }
        }
        fun count(method: String) = calls.count { it == method }
        fun messageArrives() {
            unread++
            assertTrue(events.tryEmit(buildJsonObject { put("type", "item.added"); put("conversation_id", 17) }))
        }
    }

    /** The timeline is decoded on a real thread, so [settle] waits until the core has seen the expected reads. */
    private fun TestScope.withChannel(core: Core, floating: FloatingMuxAIContent? = null, visible: Boolean = true,
        body: (settle: (done: () -> Boolean) -> Unit) -> Unit) {
        val api = Api(core)
        val foreground = AppForeground.visible.value
        AppForeground.set(visible)
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = ImageComposeScene(360, 720, Density(1f), coroutineContext = coroutineContext) {
                CompositionLocalProvider(LocalFloatingMuxAI provides floating) {
                    MaterialTheme { ChannelScreen(api, 17, "Alice Example", onBack = {}) }
                }
            }
            var frame = 0L
            try {
                body { done ->
                    fun frames() = repeat(6) {
                        scene.render(frame++ * 16_000_000L).close()
                        runCurrent()
                    }
                    frames()
                    val deadline = System.nanoTime() + 10_000_000_000L
                    while (!done() && System.nanoTime() < deadline) {
                        java.lang.Thread.sleep(2)
                        frames()
                    }
                    // Past the pause between two reads of the timeline.
                    advanceTimeBy(400)
                    runCurrent()
                }
            } finally { scene.close() }
        } finally {
            Dispatchers.resetMain()
            AppForeground.set(foreground)
        }
    }

    @Test
    fun aDirectChatReadsItsPersonOnce() = runTest {
        val core = Core()
        withChannel(core) { settle ->
            settle { core.count("channel.mark_read") == 1 }
            assertEquals(1, core.count("person.get"))
        }
    }

    @Test
    fun aMessageArrivingInTheBackgroundStaysUnreadUntilTheAppIsBack() = runTest {
        val core = Core()
        withChannel(core) { settle ->
            settle { core.count("channel.mark_read") == 1 }
            assertEquals(1, core.count("channel.items"))
            assertEquals(1, core.count("channel.mark_read"))

            core.messageArrives()
            settle { core.count("channel.mark_read") == 2 }
            assertEquals(2, core.count("channel.items"))
            assertEquals(2, core.count("channel.mark_read"), "a message in a conversation on screen is read")

            AppForeground.set(false)
            repeat(3) {
                core.messageArrives()
                settle { true }
            }
            assertEquals(2, core.count("channel.items"), "the timeline was read in the background")
            assertEquals(2, core.count("channel.mark_read"), "a message was marked read in the background")

            AppForeground.set(true)
            settle { core.count("channel.mark_read") == 3 }
            assertEquals(3, core.count("channel.items"))
            assertEquals(3, core.count("channel.mark_read"))
        }
    }

    @Test
    fun aFloatingChatOverAnotherAppStillLoadsAndFollowsItsConversation() = runTest {
        val core = Core()
        val floating = FloatingMuxAIContent(FloatingMuxAIState().apply { open() }, GlobalProfileId)
        withChannel(core, floating, visible = false) { settle ->
            settle { core.count("channel.mark_read") == 1 }
            assertEquals(1, core.count("channel.items"), "the floating chat waited for the app's own window")
            assertEquals(1, core.count("channel.mark_read"))

            core.messageArrives()
            settle { core.count("channel.mark_read") == 2 }
            assertEquals(2, core.count("channel.items"))
            assertEquals(2, core.count("channel.mark_read"))
        }
    }
}
