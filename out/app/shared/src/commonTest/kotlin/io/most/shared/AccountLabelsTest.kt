package io.most.shared

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The app-wide account list behind account labels (views.md "Network branding"), with fictional accounts. */
@OptIn(ExperimentalCoroutinesApi::class)
class AccountLabelsTest {
    private class FakeCore(var accounts: List<Account>) : CoreClient {
        override val events = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        var reads = 0
        var failing = false
        /** How many collectors the event stream had when the first read arrived. */
        var subscribersAtFirstRead = -1
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            assertEquals("accounts.list", method)
            if (reads++ == 0) subscribersAtFirstRead = events.subscriptionCount.value
            if (failing) throw CoreError("Core is restarting")
            return MostJson.encodeToJsonElement(accounts)
        }
    }

    private fun event(type: String) = buildJsonObject { put("type", type) }

    private val alice = Account("whatsapp:alice", network = "whatsapp", remoteName = "+1 613 555 0101")
    private val aliceWork = Account("whatsapp:alice-work", network = "whatsapp", remoteName = "+1 613 555 0102")
    private val messages = Account("gmessages:bob", network = "gmessages", remoteName = "bob@example.com")

    @Test
    fun removedAccountLeavesTheAppWideList() = runTest {
        val core = FakeCore(listOf(alice, aliceWork, messages))
        var seen = emptyList<Account>()
        val watcher = launch { observeAppAccounts(Api(core)) { seen = it } }
        runCurrent()
        assertEquals(1, core.subscribersAtFirstRead, "a change during the first read must not be missed")
        assertEquals("+1 613…", accountLabel(seen, alice.id))
        assertTrue(hasMessagesAccount(seen, messages.id))

        // Removing an account publishes account.removed alone, with no account.changed after it.
        core.accounts = listOf(alice)
        core.events.emit(event("account.removed"))
        runCurrent()
        assertEquals(listOf(alice), seen)
        assertNull(accountLabel(seen, alice.id), "the only WhatsApp account left needs no label")
        assertFalse(hasMessagesAccount(seen, messages.id))
        watcher.cancelAndJoin()
    }

    @Test
    fun aPairedDevicesAccountsJoinTheAppWideListAsTheySync() = runTest {
        val core = FakeCore(listOf(alice))
        var seen = emptyList<Account>()
        val watcher = launch { observeAppAccounts(Api(core)) { seen = it } }
        runCurrent()
        assertNull(accountLabel(seen, alice.id))

        // The first history from a paired device adds its accounts and publishes devicesync.changed alone.
        val paired = aliceWork.copy(id = "device-sync:fixture", peerDeviceId = "fixture-peer", peerDeviceName = "Fixture device")
        core.accounts = listOf(alice, paired)
        core.events.emit(event("devicesync.changed"))
        runCurrent()
        assertEquals("+1 613…", accountLabel(seen, alice.id), "two WhatsApp accounts are told apart")
        assertEquals("+1 613…", accountLabel(seen, paired.id))
        watcher.cancelAndJoin()
    }

    @Test
    fun followsAccountAndArchiveChangesAndNothingElse() = runTest {
        val core = FakeCore(listOf(alice))
        var seen = emptyList<Account>()
        val watcher = launch { observeAppAccounts(Api(core)) { seen = it } }
        runCurrent()
        assertEquals(1, core.reads)
        for (type in listOf("item.added", "hub.changed", "gphotos.changed", "channel.typing")) core.events.emit(event(type))
        runCurrent()
        assertEquals(1, core.reads, "unrelated events read nothing")
        for ((n, type) in listOf("account.changed", "core.ready", "archive.current.changed").withIndex()) {
            core.events.emit(event(type))
            runCurrent()
            assertEquals(n + 2, core.reads, type)
        }
        // A read that fails keeps the list on show, and the next change recovers.
        core.failing = true
        core.accounts = listOf(alice, aliceWork)
        core.events.emit(event("account.changed"))
        runCurrent()
        assertEquals(listOf(alice), seen)
        core.failing = false
        core.events.emit(event("account.changed"))
        runCurrent()
        assertEquals(listOf(alice, aliceWork), seen)
        watcher.cancelAndJoin()
        assertEquals(0, core.events.subscriptionCount.value)
    }
}
