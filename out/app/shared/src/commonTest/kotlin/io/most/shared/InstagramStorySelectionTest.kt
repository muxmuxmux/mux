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
                    "graph.story.instagram_select" -> JsonPrimitive(if (key == "ig:a") 10 else 11)
                    "graph.story.load" -> {
                        assertEquals(if (key == "ig:a") 10L else 11L, params.long("selection"))
                        if (key == "ig:a") withContext(NonCancellable) { oldNativeReply.await() }
                        JsonNull
                    }
                    "graph.story.instagram_clear" -> JsonNull
                    else -> error("Unexpected RPC $method")
                }
            }
        }
        val a = InstagramStoryRequest(StoryProviderTarget("ig:a", 1), 0)
        val b = InstagramStoryRequest(StoryProviderTarget("ig:b", 1), 0)
        val selected = MutableStateFlow<InstagramStoryRequest?>(a)
        val failures = mutableListOf<InstagramStoryFailure>()
        val viewer = launch { watchInstagramStory(client, "profile", selected) { it?.let(failures::add) } }
        try {
            runCurrent()
            selected.value = b
            runCurrent()
            assertEquals(
                listOf<Pair<String, String?>>(
                    "graph.story.instagram_select" to "ig:a", "graph.story.load" to "ig:a",
                    "graph.story.instagram_select" to "ig:b", "graph.story.load" to "ig:b",
                ),
                calls,
            )
            assertTrue(failures.isEmpty(), "A null Core result should wait for the local feed")
            oldNativeReply.complete(Unit)
            advanceTimeBy(5_001)
            assertEquals(listOf(b), failures.map { it.request })
            selected.value = null
            runCurrent()
            assertEquals("graph.story.instagram_clear" to null, calls.last())
        } finally {
            oldNativeReply.complete(Unit)
            viewer.cancel()
        }
    }
}
