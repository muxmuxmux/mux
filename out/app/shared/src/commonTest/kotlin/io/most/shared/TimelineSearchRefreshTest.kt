package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalCoroutinesApi::class)
class TimelineSearchRefreshTest {
    @Test
    fun unrelatedWritesDoNotRestartSearchAndRelatedBurstsQueueOneRead() = runTest {
        val events = MutableSharedFlow<JsonObject>()
        val firstRead = CompletableDeferred<Unit>()
        var reads = 0
        var invalidations = 0
        val accepted = mutableListOf<Boolean>()
        backgroundScope.launch {
            refreshTimelineSearch(events, setOf(14), null, onInvalidate = { invalidations++ }) { current ->
                reads++
                if (reads == 1) firstRead.await()
                accepted += current()
            }
        }
        runCurrent()
        advanceTimeBy(200)
        runCurrent()
        assertEquals(1, reads)

        repeat(5) { events.emit(itemEvent("item.changed", 77)) }
        repeat(10) { events.emit(itemEvent("item.added", 14)) }
        advanceTimeBy(1_000)
        assertEquals(1, reads)
        assertEquals(0, invalidations)

        firstRead.complete(Unit)
        runCurrent()
        assertEquals(listOf(true), accepted)
        advanceTimeBy(200)
        runCurrent()
        assertEquals(2, reads)
        assertEquals(listOf(true, true), accepted)
        advanceTimeBy(1_000)
        assertEquals(2, reads)
    }

    @Test
    fun anEditOrScopeChangeInvalidatesAnInFlightResult() = runTest {
        val events = MutableSharedFlow<JsonObject>()
        val firstRead = CompletableDeferred<Unit>()
        var invalidations = 0
        var reads = 0
        val accepted = mutableListOf<Boolean>()
        backgroundScope.launch {
            refreshTimelineSearch(events, setOf(14), null, onInvalidate = { invalidations++ }) { current ->
                reads++
                if (reads == 1) firstRead.await()
                accepted += current()
            }
        }
        runCurrent()
        advanceTimeBy(200)
        runCurrent()
        events.emit(itemEvent("item.changed", 14))
        events.emit(buildJsonObject { put("type", "profiles.changed") })
        runCurrent()
        assertEquals(2, invalidations)
        firstRead.complete(Unit)
        runCurrent()
        assertEquals(listOf(false), accepted)
        advanceTimeBy(200)
        runCurrent()
        assertEquals(listOf(false, true), accepted)
    }

    @Test
    fun blastChangesRefreshOnlyTheMatchingBlastSearch() = runTest {
        val events = MutableSharedFlow<JsonObject>()
        var channelReads = 0
        var blastReads = 0
        backgroundScope.launch {
            refreshTimelineSearch(events, setOf(14), null, onInvalidate = {}) { channelReads++ }
        }
        backgroundScope.launch {
            refreshTimelineSearch(events, null, 8, onInvalidate = {}) { blastReads++ }
        }
        runCurrent()
        advanceTimeBy(200)
        runCurrent()
        assertEquals(1, channelReads)
        assertEquals(1, blastReads)

        events.emit(blastEvent(9))
        advanceTimeBy(200)
        runCurrent()
        assertEquals(1, channelReads)
        assertEquals(1, blastReads)

        events.emit(blastEvent(8))
        advanceTimeBy(200)
        runCurrent()
        assertEquals(1, channelReads)
        assertEquals(2, blastReads)
    }

    private fun blastEvent(id: Long) = buildJsonObject {
        put("type", "blast.changed")
        put("id", id)
    }

    private fun itemEvent(type: String, conversationId: Long) = buildJsonObject {
        put("type", type)
        put("conversation_id", conversationId)
    }
}
