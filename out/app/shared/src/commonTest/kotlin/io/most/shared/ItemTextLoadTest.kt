package io.most.shared

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Loading the texts behind a chat's bubbles (data-model.md "Item texts"). */
@OptIn(ExperimentalCoroutinesApi::class)
class ItemTextLoadTest {
    /** A core that records the item IDs of each `item.texts` request and can fail them. */
    private class RecordingCore(private val core: FakeCore = FakeCore()) : CoreClient {
        val requests = mutableListOf<List<Long>>()
        val texts get() = core.texts
        var failing = false
        override val events = core.events

        override suspend fun call(method: String, params: JsonObject): JsonElement {
            if (method == "item.texts") {
                requests += (params["item_ids"] as JsonArray).map { it.jsonPrimitive.long }
                if (failing) throw CoreError("the store is busy")
            }
            return core.call(method, params)
        }
    }

    @Test
    fun bubblesComposedTogetherShareOneRequest() = runTest {
        val core = RecordingCore()
        core.texts[2L to "translation"] = ItemText(2, "translation", lang = "en", text = "Hello")
        val st = ItemTextState(Api(core), CoroutineScope(StandardTestDispatcher(testScheduler)))

        st.load(1); st.load(2); st.load(3); st.load(2)
        advanceUntilIdle()

        assertEquals(listOf(listOf(1L, 2L, 3L)), core.requests)
        assertEquals("Hello", st.text(2, "translation")?.text)
        // An item with no texts still counts as loaded.
        assertEquals(emptyMap(), st.texts[1])
        assertEquals(emptyMap(), st.texts[3])

        st.load(4); st.load(1)
        advanceUntilIdle()
        assertEquals(listOf(listOf(1L, 2L, 3L), listOf(4L)), core.requests)
        assertTrue(st.texts.containsKey(4))
    }

    @Test
    fun aFailedRequestIsAskedAgain() = runTest {
        val core = RecordingCore()
        core.texts[1L to "transcript"] = ItemText(1, "transcript", lang = "en", text = "Hi Bob")
        val st = ItemTextState(Api(core), CoroutineScope(StandardTestDispatcher(testScheduler)))

        core.failing = true
        st.load(1); st.load(2)
        advanceUntilIdle()
        assertFalse(st.texts.containsKey(1))
        assertFalse(st.texts.containsKey(2))

        core.failing = false
        st.load(1); st.load(2)
        advanceUntilIdle()
        assertEquals(listOf(listOf(1L, 2L), listOf(1L, 2L)), core.requests)
        assertEquals("Hi Bob", st.text(1, "transcript")?.text)
        assertEquals(emptyMap(), st.texts[2])
    }
}
