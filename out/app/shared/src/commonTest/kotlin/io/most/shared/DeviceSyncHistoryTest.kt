package io.most.shared

import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class DeviceSyncHistoryTest {
    @Test
    fun onlyAuthenticatedHistoryUsesThePairedTimeline() {
        assertTrue(PeerChat.isDeviceSyncHistory)
        assertFalse(PeerChat.copy(archiveReadOnly = false).isDeviceSyncHistory)
        assertFalse(PeerChat.copy(accountId = "archive-chat:12").isDeviceSyncHistory)
    }

    @Test
    fun peerChangeReplacesLoadedPagesAndIgnoresOtherNotifications() = runTest {
        val core = HistoryCore()
        val history = DeviceSyncHistoryRead(Api(core), PeerChat, "example-profile")
        // Forward snapshot changes to the flow without a Compose scene driving frames.
        val notifications = Snapshot.registerGlobalWriteObserver {
            launch { Snapshot.sendApplyNotifications() }
        }
        val observing = launch { history.observe() }
        suspend fun awaitHistory() {
            snapshotFlow { history.busy }.first { !it }
        }
        try {
            awaitHistory()

            assertEquals(11L, history.rows.first().id)
            assertTrue(history.hasOlder)
            history.loadOlder()
            awaitHistory()
            assertEquals(1L, history.rows.first().id)
            assertFalse(history.hasOlder)

            core.messages = core.messages.filterNot { it.id in setOf(1L, 49L) }.map { row ->
                if (row.id == 4L) row.copy(summary = "Edited") else row
            } + Item(61L, ts = 60, summary = "Just arrived")
            val before = core.reads
            core.signal("archive.current.changed")
            core.signal("devicesync.history.changed", "other-peer")
            runCurrent()
            assertEquals(before, core.reads)

            val reloadStarted = CompletableDeferred<Unit>()
            core.nextReadStarted = reloadStarted
            core.signal("devicesync.history.changed", "test-peer")
            reloadStarted.await()
            awaitHistory()
            assertEquals(before + 2, core.reads)
            assertEquals(2L, history.rows.first().id)
            assertEquals(61L, history.rows.last().id)
            assertEquals("Edited", history.rows.single { it.id == 4L }.summary)
            assertFalse(history.rows.any { it.id == 49L })
        } finally {
            notifications.dispose()
            observing.cancelAndJoin()
        }
    }

    private class HistoryCore : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 4)
        var messages = (1L..60L).map { Item(it, ts = if (it == 11L) 10L else it, summary = "Example message") }
        var reads = 0
        var nextReadStarted: CompletableDeferred<Unit>? = null

        suspend fun signal(type: String, peer: String? = null) {
            events.emit(buildJsonObject {
                put("type", type)
                peer?.let { put("peer_id", it) }
            })
        }

        override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
            "accounts.list" -> MostJson.encodeToJsonElement(listOf(Account(PeerChat.accountId, peerDeviceId = "test-peer")))
            "conversation.get" -> {
                assertEquals(JsonPrimitive("example-profile"), params["profile_id"])
                assertEquals(12L, params.long("conversation_id"))
                MostJson.encodeToJsonElement(PeerChat)
            }
            "channel.items" -> {
                assertEquals(JsonPrimitive("example-profile"), params["profile_id"])
                assertEquals(12L, params.long("conversation_id"))
                reads++
                nextReadStarted?.complete(Unit)
                nextReadStarted = null
                val ts = params.long("before_ts")
                val id = params.long("before_id")
                val visible = messages.filter { ts == null || it.ts < ts || it.ts == ts && it.id < checkNotNull(id) }
                MostJson.encodeToJsonElement(visible.takeLast(checkNotNull(params.long("limit")).toInt()))
            }
            else -> error("Unexpected Core call: $method")
        }
    }

    companion object {
        private val PeerChat = Conversation(12L, accountId = "device-sync:test-projection", title = "Example chat", archiveReadOnly = true)
    }
}
