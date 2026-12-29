package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.CompletableDeferred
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
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** When the loaders on a person's and a chat's screen read the core. */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class GraphReadsOffscreenTest {
    private val loaders = listOf("graph.moments", "graph.connections", "graph.location", "person.sender_avatars", "chat.direct_seen",
        "github.inbox_sync")

    private class Core : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        val calls = mutableListOf<String>()
        /** Holds every answer while it is not complete. */
        var answers = CompletableDeferred(Unit)
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method
            answers.await()
            return if (method == "graph.status") MostJson.encodeToJsonElement(GraphStatus(state = "on")) else JsonNull
        }
        fun counts(methods: List<String>) = methods.associateWith { m -> calls.count { it == m } }
        fun everythingChanges() {
            for (type in listOf("graph.changed", "discovery.changed", "people.changed", "github.inbox_sync.changed")) {
                assertTrue(events.tryEmit(buildJsonObject { put("type", type) }))
            }
            assertTrue(events.tryEmit(buildJsonObject { put("type", "item.changed"); put("conversation_id", 17) }))
        }
    }

    private fun TestScope.withLoaders(core: Core, body: (settle: () -> Unit) -> Unit) {
        val api = Api(core)
        val graph = GraphUiState(api).apply { state = "on" }
        val items = listOf(Item(31, conversationId = 17, kind = "message", senderIdentityId = 9))
        withScene({
            CompositionLocalProvider(LocalGraph provides graph) {
                rememberPersonMoments(api, 5)
                GraphConnectionsSection(api, 5, onOpenProfile = {})
                ProfileGraphFacts(api, 5, emptyList(), location = true)
                rememberGroupSenderAvatars(api, items)
                rememberChatReadPositions(api, directSources = setOf(17))
                GitHubInboxSyncControls(api)
            }
        }, body)
    }

    private fun TestScope.withScene(content: @Composable () -> Unit, body: (settle: () -> Unit) -> Unit) {
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = ImageComposeScene(360, 360, Density(1f), coroutineContext = coroutineContext) { MaterialTheme { content() } }
            var frame = 0L
            try {
                body {
                    repeat(6) {
                        scene.render(frame++ * 16_000_000L).close()
                        runCurrent()
                    }
                    // Past the pause between two reads.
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
    fun changesInTheBackgroundAreReadOnceOnReturn() = runTest {
        val core = Core()
        withLoaders(core) { settle ->
            settle()
            assertEquals(loaders.associateWith { 1 }, core.counts(loaders))

            AppForeground.set(false)
            repeat(3) {
                core.everythingChanges()
                settle()
            }
            assertEquals(loaders.associateWith { 1 }, core.counts(loaders), "read in the background")

            AppForeground.set(true)
            settle()
            assertEquals(loaders.associateWith { 2 }, core.counts(loaders))
        }
    }

    @Test
    fun aChangeDuringTheFirstReadIsReadToo() = runTest {
        val core = Core()
        core.answers = CompletableDeferred()
        withLoaders(core) { settle ->
            settle()
            core.everythingChanges()
            settle()
            assertEquals(loaders.associateWith { 1 }, core.counts(loaders))
            core.answers.complete(Unit)
            settle()
            assertEquals(loaders.associateWith { 2 }, core.counts(loaders))
        }
    }

    @Test
    fun graphsStateIsReadOnceAtTheStartAndOnceOnReturn() = runTest {
        val core = Core()
        val api = Api(core)
        withScene({ rememberGraphState(api) }) { settle ->
            settle()
            val reads = listOf("graph.status", "graph.story_rings", "graph.decorate")
            assertEquals(reads.associateWith { 1 }, core.counts(reads))

            AppForeground.set(false)
            repeat(3) {
                core.everythingChanges()
                settle()
            }
            assertEquals(reads.associateWith { 1 }, core.counts(reads), "read in the background")

            AppForeground.set(true)
            settle()
            assertEquals(reads.associateWith { 2 }, core.counts(reads))
        }
    }

    @Test
    fun aStoryChangeDuringAFullGraphReadStillGetsItsOwnRead() = runTest {
        val core = Core()
        val api = Api(core)
        val reads = listOf("graph.status", "graph.story_rings", "graph.decorate")
        withScene({ rememberGraphState(api) }) { settle ->
            settle()
            assertEquals(reads.associateWith { 1 }, core.counts(reads))

            core.answers = CompletableDeferred()
            assertTrue(core.events.tryEmit(buildJsonObject { put("type", "graph.changed") }))
            settle()
            assertEquals(mapOf("graph.status" to 2, "graph.story_rings" to 1, "graph.decorate" to 1), core.counts(reads))

            assertTrue(core.events.tryEmit(buildJsonObject { put("type", "graph.stories.changed") }))
            settle()
            assertEquals(mapOf("graph.status" to 2, "graph.story_rings" to 1, "graph.decorate" to 1), core.counts(reads))
            core.answers.complete(Unit)
            settle()
            assertEquals(mapOf("graph.status" to 2, "graph.story_rings" to 3, "graph.decorate" to 2), core.counts(reads))
        }
    }
}
