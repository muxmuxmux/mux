package io.most.shared

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class AccountUpdatesTest {
    private fun changed(state: String = "CONNECTED") = buildJsonObject {
        put("type", "account.changed")
        put("state", state)
    }

    @Test
    fun subscribesBeforeInitialReadAndDoesNotLoseAChangeDuringThatRead() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val firstRead = CompletableDeferred<Unit>()
        var reads = 0
        val seen = mutableListOf<String>()
        val watcher = launch {
            observeAccountReads(events, read = {
                assertEquals(1, events.subscriptionCount.value)
                reads++
                if (reads == 1) firstRead.await()
                "CONNECTED"
            }, onValue = seen::add, onError = { throw it })
        }
        runCurrent()
        assertEquals(1, reads)
        assertTrue(events.tryEmit(changed()))
        runCurrent()
        assertEquals(listOf("CONNECTED"), seen)
        assertEquals(2, reads)
        watcher.cancelAndJoin()
    }

    @Test
    fun lateCancelledReadCannotRestoreTheFailureBadge() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val releaseOldRead = CompletableDeferred<Unit>()
        val seen = mutableListOf<String>()
        var reads = 0
        val watcher = launch {
            observeAccountReads(events, read = {
                reads++
                if (reads == 1) {
                    withContext(NonCancellable) { releaseOldRead.await() }
                    "BAD_CREDENTIALS"
                } else "CONNECTED"
            }, onValue = seen::add, onError = { throw it })
        }
        runCurrent()
        events.emit(changed())
        runCurrent()
        releaseOldRead.complete(Unit)
        runCurrent()
        assertEquals(listOf("CONNECTED"), seen)
        watcher.cancelAndJoin()
    }

    @Test
    fun stationaryRowRereadsCoreInsteadOfTrustingOldEventPayload() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        var current = Account("fixture", network = "googlechat", state = "BAD_CREDENTIALS",
            attention = AccountAttention("bad_credentials", "Logged out by the network", "relogin"))
        var row = current
        var reads = 0
        val watcher = launch {
            observeAccountReads(events, read = { reads++; current },
                onValue = { row = it }, onError = { throw it })
        }
        runCurrent()
        assertTrue(accountFailing(row))
        current = current.copy(state = "CONNECTED", attention = null)
        events.emit(changed("BAD_CREDENTIALS"))
        runCurrent()
        assertEquals("CONNECTED", row.state)
        assertFalse(accountFailing(row))
        assertEquals(2, reads)
        watcher.cancelAndJoin()
    }

    @Test
    fun unrelatedEventsDoNotReloadAndScopeCancellationUnsubscribes() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        var reads = 0
        val watcher = launch {
            observeAccountReads(events, read = { ++reads }, onValue = {}, onError = { throw it })
        }
        runCurrent()
        events.emit(buildJsonObject { put("type", "channel.typing") })
        runCurrent()
        assertEquals(1, reads)
        watcher.cancelAndJoin()
        assertEquals(0, events.subscriptionCount.value)
    }

    @Test
    fun failedReadKeepsSubscriptionAndNextEventRecovers() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        var reads = 0
        var failures = 0
        val seen = mutableListOf<String>()
        val watcher = launch {
            observeAccountReads(events, read = {
                if (++reads == 1) error("Synthetic read failure")
                "CONNECTED"
            }, onValue = seen::add, onError = { failures++ })
        }
        runCurrent()
        assertEquals(1, failures)
        events.emit(changed())
        runCurrent()
        assertEquals(listOf("CONNECTED"), seen)
        watcher.cancelAndJoin()
    }
}
