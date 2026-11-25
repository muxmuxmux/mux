package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class FailingAccountsTest {
    private val t0 = 1_800_000_000_000L
    private fun acc(id: String, state: String, network: String = "whatsapp") = Account(id = id, network = network, state = state)

    @Test
    fun redBadgesAreFailing() {
        for (state in listOf("BAD_CREDENTIALS", "LOGGED_OUT", "UNKNOWN_ERROR", "CONTACTS_OFF", "ACCESS_OFF")) {
            assertTrue(accountFailing(acc("a", state), seenSince = t0, now = t0), state)
        }
    }

    @Test
    fun aNetworkWithoutALoginIsNotFailing() {
        // Google Chat, IRC, LINE and XMPP installed but never logged in report UNCONFIGURED.
        for (net in listOf("googlechat", "irc", "line", "xmpp")) {
            val bare = Account(id = "$net:", network = net, state = "UNCONFIGURED", bridgeId = net)
            assertFalse(accountFailing(bare, seenSince = t0, now = t0 + 86_400_000L), net)
            assertFalse(accountFailing(bare.copy(state = "UNKNOWN_ERROR"), seenSince = t0, now = t0), net)
            assertEquals(0, failingAccountCount(listOf(bare), mapOf(bare.id to SeenState("UNCONFIGURED", t0)), t0 + 86_400_000L))
        }
        val added = Account(id = "irc:1", network = "irc", state = "BAD_CREDENTIALS", bridgeId = "irc", loginId = "1")
        assertTrue(accountFailing(added, seenSince = t0, now = t0))
        assertFalse(accountFailing(added.copy(state = "UNCONFIGURED"), seenSince = t0, now = t0))
    }

    @Test
    fun greenAndGreyBadgesAreNotFailing() {
        for (state in listOf("CONNECTED", "RUNNING", "BACKFILLING", "PAUSED")) {
            assertFalse(accountFailing(acc("a", state), seenSince = t0, now = t0 + 24 * 3_600_000L), state)
        }
    }

    @Test
    fun aShortReconnectIsNotFailingButALongOneIs() {
        for (state in listOf("CONNECTING", "TRANSIENT_DISCONNECT", "BRIDGE_UNREACHABLE", "")) {
            assertFalse(accountFailing(acc("a", state), seenSince = t0, now = t0 + 60_000), state)
            assertFalse(accountFailing(acc("a", state), seenSince = t0, now = t0 + StuckAmberMs), state)
            assertTrue(accountFailing(acc("a", state), seenSince = t0, now = t0 + StuckAmberMs + 1), state)
        }
        // A state the hub has not watched yet is not stuck, however old its stored time.
        assertFalse(accountFailing(acc("a", "TRANSIENT_DISCONNECT").copy(updatedTs = t0 - 86_400_000L), seenSince = null, now = t0))
    }

    @Test
    fun theWatchRestartsWhenTheStateChanges() {
        val first = observeAccountStates(emptyMap(), listOf(acc("a", "CONNECTING")), t0)
        val same = observeAccountStates(first, listOf(acc("a", "CONNECTING")), t0 + 20 * 60_000)
        assertEquals(t0, same.getValue("a").since)
        val flapped = observeAccountStates(same, listOf(acc("a", "TRANSIENT_DISCONNECT")), t0 + 25 * 60_000)
        assertEquals(t0 + 25 * 60_000, flapped.getValue("a").since)
        assertEquals(0, failingAccountCount(listOf(acc("a", "TRANSIENT_DISCONNECT")), flapped, t0 + 40 * 60_000))
        assertEquals(1, failingAccountCount(listOf(acc("a", "TRANSIENT_DISCONNECT")), flapped, t0 + 56 * 60_000))
        // A gone account is dropped.
        assertEquals(emptyMap(), observeAccountStates(flapped, emptyList(), t0))
    }

    @Test
    fun countsEveryFailingAccount() {
        val accounts = listOf(
            acc("a", "CONNECTED"), acc("b", "BAD_CREDENTIALS"), acc("c", "UNKNOWN_ERROR"),
            acc("d", "TRANSIENT_DISCONNECT"), acc("e", "CONNECTING"), acc("g", "CONNECTED", network = GPhotosNetwork),
        )
        val seen = mapOf("d" to SeenState("TRANSIENT_DISCONNECT", t0), "e" to SeenState("CONNECTING", t0 + StuckAmberMs))
        val now = t0 + StuckAmberMs + 60_000
        assertEquals(3, failingAccountCount(accounts, seen, now))
        assertEquals(4, failingAccountCount(accounts, seen, now, gphotosSignIn = true))
        // A remembered time for an older state does not count for the new one.
        assertEquals(2, failingAccountCount(accounts, seen + ("d" to SeenState("CONNECTING", t0)), now))
    }

    @Test
    fun googlePhotosNeedsSignInOnlyForAnExportThatHasNotExpired() {
        val live = GPhotosExport(id = "x1")
        val old = GPhotosExport(id = "x0", expired = true)
        fun part(export: String, state: String) = GPhotosPart(exportId = export, state = state)
        assertTrue(gphotosNeedsSignIn(GPhotosStatus(exports = listOf(live, old), parts = listOf(part("x1", "sign_in")))))
        assertFalse(gphotosNeedsSignIn(GPhotosStatus(exports = listOf(live, old), parts = listOf(part("x0", "sign_in")))))
        assertFalse(gphotosNeedsSignIn(GPhotosStatus(exports = listOf(live), parts = listOf(part("x1", "done"), part("", "sign_in")))))
        assertFalse(gphotosNeedsSignIn(GPhotosStatus()))
    }

    @Test
    fun redWinsOverTheSuggestionDot() {
        assertEquals(OverflowDot.None, overflowDot(failingAccounts = 0, suggestionCount = 0))
        assertEquals(OverflowDot.Suggestions, overflowDot(failingAccounts = 0, suggestionCount = 3))
        assertEquals(OverflowDot.Failing, overflowDot(failingAccounts = 1, suggestionCount = 0))
        assertEquals(OverflowDot.Failing, overflowDot(failingAccounts = 2, suggestionCount = 3))
    }
}
