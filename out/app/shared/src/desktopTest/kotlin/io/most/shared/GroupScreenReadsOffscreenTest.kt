package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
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

/** What an open group reads from the core and when it marks its chats read. */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class GroupScreenReadsOffscreenTest {
    /** A merged group of two chats that take no replies here, so the screen has no composer. */
    private class Core : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val calls = mutableListOf<String>()
        var unread = 0
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += if (method == "channel.features") "$method:${params.long("conversation_id")}" else method
            return when (method) {
                "group.get" -> MostJson.encodeToJsonElement(GroupDetail(17, threadId = "group:17", title = "Example group", merged = true,
                    conversations = listOf(
                        PersonChannel(17, accountId = "imessage:a", network = "imessage", kind = "group", unreadCount = unread),
                        PersonChannel(18, accountId = "imessage:a", network = "imessage", kind = "group"),
                    )))
                "group.timeline" -> buildJsonArray {
                    add(MostJson.encodeToJsonElement(TimelineEntry("item", ts = 100, network = "imessage",
                        item = Item(31, conversationId = 17, accountId = "imessage:a", nativeId = "fixture-message", ts = 100, summary = "Hello"))))
                }
                "channel.mark_read" -> { unread = 0; JsonNull }
                "accounts.list" -> buildJsonArray {}
                "draft.get", "prefs.get" -> buildJsonObject {}
                else -> JsonNull
            }
        }
        fun count(call: String) = calls.count { it == call }
        fun messageArrives() {
            unread++
            assertTrue(events.tryEmit(buildJsonObject { put("type", "item.added"); put("conversation_id", 17) }))
        }
    }

    /**
     * The timeline is decoded on a real thread, so [settle] waits until the core has seen the expected
     * calls. Test time passes while it waits, for a decode that ends after an earlier [settle] did.
     */
    private fun TestScope.withScreen(content: @Composable () -> Unit, body: (settle: (done: () -> Boolean) -> Unit) -> Unit) {
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = ImageComposeScene(360, 720, Density(1f), coroutineContext = coroutineContext) { MaterialTheme { content() } }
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
                        advanceTimeBy(500)
                        frames()
                    }
                    // Past the pause between two reads of the timeline.
                    advanceTimeBy(500)
                    runCurrent()
                }
            } finally { scene.close() }
        } finally {
            Dispatchers.resetMain()
            AppForeground.set(foreground)
        }
    }

    @Test
    fun aMessageArrivingInTheBackgroundStaysUnreadUntilTheAppIsBack() = runTest {
        val core = Core()
        val api = Api(core)
        withScreen({ GroupScreen(api, 17, onBack = {}, onOpenProfile = {}, onOpenConversation = { _, _ -> }, onOpenPerson = {}) }) { settle ->
            settle { core.count("group.timeline") == 1 }
            assertEquals(0, core.count("channel.mark_read"))

            core.messageArrives()
            settle { core.count("channel.mark_read") == 1 }
            assertEquals(2, core.count("group.timeline"))
            assertEquals(1, core.count("channel.mark_read"), "a message in a group on screen is read")

            AppForeground.set(false)
            repeat(3) {
                core.messageArrives()
                settle { true }
            }
            assertEquals(2, core.count("group.timeline"), "the timeline was read in the background")
            assertEquals(1, core.count("channel.mark_read"), "a message was marked read in the background")

            AppForeground.set(true)
            settle { core.count("channel.mark_read") == 2 }
            assertEquals(3, core.count("group.timeline"))
            assertEquals(2, core.count("channel.mark_read"))
        }
    }

    @Test
    fun theHeaderMenuAndTheRowsShareOneReadOfEachChatsLink() = runTest {
        val core = Core()
        val api = Api(core)
        withScreen({ GroupScreen(api, 17, onBack = {}, onOpenProfile = {}, onOpenConversation = { _, _ -> }, onOpenPerson = {}) }) { settle ->
            settle { core.count("group.timeline") == 1 && core.count("channel.features:18") > 0 }
            // The second chat has no message, so only its Open in app link asks for its features.
            assertEquals(1, core.count("channel.features:18"))
        }
    }
}
