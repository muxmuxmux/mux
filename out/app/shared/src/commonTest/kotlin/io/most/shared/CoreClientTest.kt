package io.most.shared

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class CoreClientTest {
    private fun answering(answer: () -> JsonElement) = Api(object : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            assertEquals("media.path", method)
            return answer()
        }
    })

    private val picture = "mxc://example.com/picture"

    @Test
    fun aMediaPathTheCoreCannotGiveIsAbsentWhateverTheFailure() = runTest {
        assertEquals("/tmp/picture.png", answering { buildJsonObject { put("path", "/tmp/picture.png") } }.mediaPath(picture))
        assertNull(answering { JsonNull }.mediaPath(picture))
        assertNull(answering { throw CoreError("not cached") }.mediaPath(picture))
        // The Mac's host connection fails with its own exceptions, not the core's.
        assertNull(answering { throw IllegalStateException("The Mac sync service disconnected.") }.mediaPath(picture))
    }

    @Test
    fun leavingTheScreenStillCancelsAMediaPathRead() = runTest {
        assertFailsWith<CancellationException> {
            answering { throw CancellationException("The screen closed") }.mediaPath(picture)
        }
    }

    private class Changes : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        override suspend fun call(method: String, params: JsonObject): JsonElement = JsonNull
        fun emit(type: String) = assertTrue(events.tryEmit(buildJsonObject { put("type", type) }))
    }

    /** A refresh whose runs end only when the test says so. */
    private class Reads {
        var started = 0
        private var running = CompletableDeferred<Unit>()
        suspend fun read() {
            started++
            running.await()
        }
        fun finish(test: TestScope) {
            running.complete(Unit)
            running = CompletableDeferred()
            test.runCurrent()
        }
    }

    @Test
    fun changesDuringARefreshCauseOneMoreAndNoneIsMissed() = runTest {
        val core = Changes()
        val reads = Reads()
        val job = launch { core.refreshOnEvents({ it.type() == "people.changed" }) { reads.read() } }
        runCurrent()
        assertEquals(1, reads.started)

        // Changes that arrive while the first read runs are not lost, and are read together.
        repeat(3) { core.emit("people.changed") }
        runCurrent()
        assertEquals(1, reads.started)
        reads.finish(this)
        assertEquals(2, reads.started)
        reads.finish(this)
        assertEquals(2, reads.started)

        core.emit("item.added")
        runCurrent()
        assertEquals(2, reads.started)
        core.emit("people.changed")
        runCurrent()
        assertEquals(3, reads.started)
        job.cancel()
    }

    @Test
    fun changesInTheBackgroundAreReadOnceOnReturn() = runTest {
        val foreground = AppForeground.visible.value
        val core = Changes()
        var reads = 0
        val job = launch { core.refreshOnEvents({ true }) { reads++ } }
        try {
            AppForeground.set(true)
            runCurrent()
            assertEquals(1, reads)
            AppForeground.set(false)
            repeat(3) {
                core.emit("people.changed")
                runCurrent()
            }
            assertEquals(1, reads)
            AppForeground.set(true)
            runCurrent()
            assertEquals(2, reads)
        } finally {
            job.cancel()
            AppForeground.set(foreground)
        }
    }
}
