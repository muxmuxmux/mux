package io.most.app

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class OngoingConnectionStatusTest {
    private val ready = OngoingConnectionSnapshot("ready", listOf(
        OngoingConnectionProvider("gmail", mapOf("connected" to 1, "attention" to 1)),
        OngoingConnectionProvider("telegram", mapOf("connecting" to 2)),
        OngoingConnectionProvider("androidcalllog", mapOf("available" to 1)),
        OngoingConnectionProvider("future@fixture.example", mapOf("offline" to 1)),
    ))

    @Test
    fun groupedStatusUsesProviderLabelsAndRetainsGenericPublicText() {
        val notice = ongoingConnectionNotice(ready, mcp = true)
        assertEquals("1 needs attention · 2 connecting", notice.body)
        assertTrue("Gmail · 1 needs attention, 1 connected" in notice.details)
        assertTrue("Telegram · 2 connecting" in notice.details)
        assertTrue("Call history · 1 available" in notice.details)
        assertTrue("Other sources · 1 offline" in notice.details)
        assertTrue("MCP server is available" in notice.details && notice.mcp)
        assertFalse(notice.details.any { "fixture.example" in it })
        assertTrue(PublicConnectionNotice.details.isEmpty())
        assertEquals(PublicConnectionNotice, ongoingConnectionNotice(ready.copy(state = "private"), mcp = false))
        assertEquals(PublicConnectionNotice.copy(mcp = true), ongoingConnectionNotice(ready.copy(state = "private"), mcp = true))
    }

    @Test
    fun readyEmptyStartupAndUnavailableAreDifferentAndOrderingIsStable() {
        assertEquals("No connections set up", ongoingConnectionNotice(OngoingConnectionSnapshot("ready"), mcp = false).body)
        assertEquals("Checking connections…", ongoingConnectionNotice(OngoingConnectionSnapshot(), mcp = false).body)
        assertEquals("Connection status unavailable", ongoingConnectionNotice(OngoingConnectionSnapshot("unavailable"), mcp = false).body)
        assertEquals(ongoingConnectionNotice(ready, mcp = false),
            ongoingConnectionNotice(ready.copy(providers = ready.providers.reversed()), mcp = false))
    }

    @Test
    fun lateInitialSnapshotCannotRestoreDetailsAfterIncognito() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val initial = CompletableDeferred<OngoingConnectionSnapshot>()
        val values = mutableListOf<OngoingConnectionSnapshot>()
        var reads = 0
        backgroundScope.launch {
            observeOngoingConnections(events, read = {
                reads++
                withContext(NonCancellable) { initial.await() }
            }, publish = { values.add(it) })
        }
        runCurrent()
        assertEquals(1, reads)
        events.emit(privacy(true))
        runCurrent()
        assertEquals("private", values.last().state)
        initial.complete(ready)
        runCurrent()
        assertTrue(values.all { it.state == "private" && it.providers.isEmpty() })
        assertEquals(1, reads)
    }

    @Test
    fun repeatedAccountNoiseDoesNotReadAndAnActualChangeHasOneRefresh() = runTest {
        val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 16)
        val values = mutableListOf<OngoingConnectionSnapshot>()
        var reads = 0
        backgroundScope.launch {
            observeOngoingConnections(events, read = { reads++; ready }, publish = { values.add(it) })
        }
        runCurrent()
        assertEquals(1, reads)
        events.emit(account("CONNECTED", "first private detail"))
        runCurrent()
        assertEquals(2, reads)
        repeat(6) { events.emit(account("CONNECTED", "different detail $it")) }
        repeat(4) { events.emit(buildJsonObject { put("type", "item.added") }) }
        runCurrent()
        assertEquals(2, reads)
        val notices = values.map { ongoingConnectionNotice(it, mcp = false) }
        assertEquals(1, notices.distinct().size)
        events.emit(account("BAD_CREDENTIALS", "more private detail"))
        runCurrent()
        assertEquals(3, reads)
        events.emit(buildJsonObject { put("type", "account.removed"); put("account_id", "fixture") })
        runCurrent()
        assertEquals(4, reads)
    }

    private fun privacy(incognito: Boolean) = buildJsonObject {
        put("type", "settings.changed")
        put("settings", buildJsonObject { put("incognito", incognito) })
    }

    private fun account(state: String, detail: String) = buildJsonObject {
        put("type", "account.changed")
        put("account", buildJsonObject {
            put("id", "fixture")
            put("network", "gmail")
            put("state", state)
            put("state_message", detail)
        })
    }
}
