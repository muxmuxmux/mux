package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ReadOpeningsTest {
    @Test
    fun explicitUnreadWaitsForSlowOldReadAndSurvivesImmediateBack() = runTest {
        val reading = ReadOpenings()
        val events = mutableListOf<String>()
        val releaseRead = CompletableDeferred<Unit>()
        val chat = 42L
        launch(start = CoroutineStart.UNDISPATCHED) {
            reading.autoRead(4, chat, { true }) {
                events += "old read started"
                releaseRead.await()
                events += "old read ended"
            }
        }
        val screen = CoroutineScope(coroutineContext + Job())
        reading.markUnread(4, chat, screen, {}, {}) {
            events += "mark unread"
            UnreadAction(5, 1)
        }
        screen.cancel()
        launch {
            reading.autoRead(4, chat, { true }) { events += "same opening (should not run)" }
            reading.autoRead(3, chat, { true }) { events += "covered opening (should not run)" }
        }
        releaseRead.complete(Unit)
        runCurrent()

        assertEquals(listOf("old read started", "old read ended", "mark unread"), events)
        reading.autoRead(5, chat, { false }) { events += "gesture preview (should not run)" }
        reading.autoRead(5, chat, { true }) { events += "later opening" }
        assertEquals("later opening", events.last())
        assertEquals(4, events.size)
    }

    @Test
    fun markUnreadOnlyHoldsItsOwnChannelOfAMergedView() = runTest {
        val reading = ReadOpenings(initial = mapOf(42L to 4L))
        val seen = mutableListOf<Long>()
        for (channel in listOf(42L, 43L)) reading.autoRead(4, channel, { true }) { seen += channel }
        assertEquals(listOf(43L), seen)
        reading.markRead(42, clearHold = true) { seen += 42L }
        reading.autoRead(4, 42, { true }) { seen += 42L }
        assertEquals(listOf(43L, 42L, 42L), seen)
    }

    @Test
    fun anOpenConversationIsReadOnlyOnceTheAppIsOnScreen() = runTest {
        val read = mutableListOf<String?>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("channel.mark_read", method)
                read += (params["conversation_id"] as? JsonPrimitive)?.content
                return JsonNull
            }
        })
        val opening = ReadOpening(ReadOpenings(), 1)
        var shown = true
        try {
            AppForeground.set(false)
            launch { opening.read(api, 42) { shown } }
            runCurrent()
            assertTrue(read.isEmpty(), "read in the background: $read")
            AppForeground.set(true)
            runCurrent()
            assertEquals(listOf<String?>("42"), read)

            // Closed before the app came back: nothing is read.
            AppForeground.set(false)
            launch { opening.read(api, 43) { shown } }
            runCurrent()
            shown = false
            AppForeground.set(true)
            runCurrent()
            assertEquals(listOf<String?>("42"), read)
        } finally { AppForeground.set(true) }
    }

    @Test
    fun mergedDividerUsesTheExplicitAnchorBeforeUnseenCounts() {
        val items = listOf(
            Item(1, conversationId = 42, nativeId = "marked", ts = 10),
            Item(2, conversationId = 43, ts = 20),
            Item(3, conversationId = 42, ts = 30),
        )
        assertEquals(UnreadMark(1, 2), unreadMarkOf(items, mapOf(42L to 1, 43L to 1), mapOf(42L to "marked")))
    }
}
