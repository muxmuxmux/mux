package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class InstagramStorySelectionTest {
    @Test
    fun nextSettledStoryStartsWhileTheOldNativeLoadIsStillReturning() = runTest {
        val oldNativeReply = CompletableDeferred<Unit>()
        val calls = mutableListOf<Pair<String, String?>>()
        val client = object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                val key = params["key"]?.jsonPrimitive?.content
                calls += method to key
                return when (method) {
                    "graph.story.select" -> JsonPrimitive(if (key == "ig:a") 10 else 11)
                    "graph.story.load" -> {
                        assertEquals(if (key == "ig:a") 10L else 11L, params.long("selection"))
                        assertEquals("profile", params["profile_id"]?.jsonPrimitive?.content)
                        if (key == "ig:a") withContext(NonCancellable) { oldNativeReply.await() }
                        JsonNull
                    }
                    "graph.story.clear" -> JsonNull
                    else -> error("Unexpected RPC $method")
                }
            }
        }
        val a = StoryLoadRequest(StoryProviderTarget("ig:a", 1), 0)
        val telegram = GraphStory(key = "tg:b", personId = 2, network = "telegram", stub = true)
        val b = StoryLoadRequest(checkNotNull(telegram.providerLoadTarget()), 0)
        val selected = MutableStateFlow<StoryLoadRequest?>(a)
        val failures = mutableListOf<StoryLoadFailure>()
        val viewer = launch { watchStoryLoad(client, "profile", "profile", selected) { it?.let(failures::add) } }
        try {
            runCurrent()
            selected.value = b
            runCurrent()
            selected.value = b.copy()
            runCurrent()
            assertEquals(
                listOf<Pair<String, String?>>(
                    "graph.story.select" to "ig:a", "graph.story.load" to "ig:a",
                    "graph.story.select" to "tg:b", "graph.story.load" to "tg:b",
                ),
                calls,
            )
            assertTrue(failures.isEmpty(), "A null Core result should wait for the local feed")
            oldNativeReply.complete(Unit)
            advanceTimeBy(5_001)
            assertEquals(listOf(b), failures.map { it.request })
            selected.value = null
            runCurrent()
            assertEquals("graph.story.clear" to null, calls.last())
        } finally {
            oldNativeReply.complete(Unit)
            viewer.cancel()
        }
    }
}
