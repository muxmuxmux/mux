package io.most.shared

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ArchivedChannelOffscreenTest {
    /** Timelines are decoded on another thread, so the page is drawn until [ready], for at most ten seconds. */
    private suspend fun AccountPageScene.until(what: String, ready: () -> Boolean) {
        repeat(1_000) {
            frame()
            if (ready()) return
            withContext(Dispatchers.Default) { delay(10) }
        }
        error("Not shown: $what")
    }

    @Test
    fun olderMessagesWithTheSameTimeAsTheFirstRowAreNotSkipped() = runTest {
        // Messages 8 to 13 share one time, and the newest page of 50 starts inside them, at 11.
        val items = (1L..60L).map { Item(it, conversationId = 7, ts = if (it in 8L..13L) 10_000 else it * 1_000, summary = "Message $it") }
        val requestedCursors = mutableListOf<Pair<Long, Long>>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("channel.items", method)
                val ts = params.long("before_ts") ?: 0
                val id = params.long("before_id") ?: 0
                requestedCursors.add(ts to id)
                return MostJson.encodeToJsonElement(items.filter {
                    ts == 0L || it.ts < ts || id != 0L && it.ts == ts && it.id < id
                }.takeLast(50))
            }
        })
        val chat = Conversation(7, network = "whatsapp", title = "Alice", archiveReadOnly = true)
        AccountPageScene(this, height = 6_000) { ArchivedChannelContent(api, chat, onBack = {}) }.use { page ->
            page.until("the newest page") { page.shows("Message 11") && page.shows("Load older messages") }
            page.tap("Load older messages")
            page.until("the oldest message") { page.shows("Message 1") }
            assertEquals(listOf(0L to 0L, 10_000L to 11L), requestedCursors)
            for (id in 1..60) assertTrue(page.shows("Message $id"), "Message $id is missing")
        }
    }
}
