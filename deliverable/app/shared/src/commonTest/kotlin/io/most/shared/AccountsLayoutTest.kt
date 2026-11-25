package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class AccountsLayoutTest {
    private val loggedOut = AccountAttention("bad_credentials", "Logged out by the network", "relogin")
    private fun acc(id: String, network: String, state: String = "CONNECTED", attention: AccountAttention? = null, kind: String = "chat", name: String = id) =
        Account(id = id, kind = kind, network = network, state = state, remoteName = name, attention = attention)

    private val accounts = listOf(
        acc("whatsapp:1", "whatsapp", name = "Alice"),
        acc("telegram:1", "telegram", "BAD_CREDENTIALS", loggedOut, name = "Bob"),
        acc("telegram:2", "telegram", name = "Carol"),
        acc("signal:1", "signal", "TRANSIENT_DISCONNECT", name = "Dave"),
        acc("gmail:1", "gmail", kind = "email", name = "alice@example.com"),
        acc("gmail:2", "gmail", kind = "email", name = "bob@example.com"),
        acc("gmail:3", "gmail", kind = "email", name = "carol@example.com"),
        acc("github:1", "github", kind = "code", name = "alice"),
        acc("androidcalllog:device", PhoneNetwork, kind = "calls", name = "Phone calls"),
        // Installed with no login: grey, not counted, no indicator.
        acc("irc:", "irc", "UNCONFIGURED"),
    )

    @Test
    fun oneRowPerNetworkWithItsCount() {
        val l = accountsLayout(accounts)
        assertEquals(listOf(PhoneNetwork, "irc", "signal", "telegram", "whatsapp", "gmail", "github"), l.map { it.network })
        assertEquals("Gmail · 3", l.first { it.network == "gmail" }.title)
        assertEquals("Telegram · 2", l.first { it.network == "telegram" }.title)
        assertEquals(listOf("Bob", "Carol"), l.first { it.network == "telegram" }.accounts.map { accountDisplayName(it) })
        assertEquals("IRC · 0", l.first { it.network == "irc" }.title)
    }

    @Test
    fun theNetworkShowsItsWorstIndicatorAndNoGreen() {
        val l = accountsLayout(accounts).associateBy { it.network }
        assertEquals(HealthLevel.Bad, l.getValue("telegram").indicator)
        assertEquals(HealthLevel.Busy, l.getValue("signal").indicator)
        assertNull(l.getValue("gmail").indicator)
        assertNull(l.getValue("irc").indicator)
        // Red beats amber within one network.
        val mixed = accountsLayout(listOf(acc("t:1", "telegram", "CONNECTING"), acc("t:2", "telegram", "BAD_CREDENTIALS", loggedOut)))
        assertEquals(HealthLevel.Bad, mixed.single().indicator)
        // A healthy account shows no dot; a red or amber one does.
        assertNull(accountIndicator(accounts[0]))
        assertEquals(HealthLevel.Bad, accountIndicator(accounts[1]))
        assertEquals(HealthLevel.Busy, accountIndicator(accounts[3]))
    }

    @Test
    fun problemNetworksOpenOnLoadTheRestKeepTheSavedChoice() {
        val saved = mapOf("gmail" to true, "telegram" to false, "signal" to false)
        val l = accountsLayout(accounts, saved).associateBy { it.network }
        // A problem always opens on load, whatever was saved.
        assertTrue(l.getValue("telegram").expanded)
        assertTrue(l.getValue("signal").expanded)
        assertTrue(l.getValue("gmail").expanded)
        assertFalse(l.getValue("whatsapp").expanded)
        assertFalse(l.getValue("github").expanded)
        // A tap during the visit folds even a problem network.
        assertFalse(accountsLayout(accounts, saved, session = mapOf("telegram" to false)).first { it.network == "telegram" }.expanded)
        // The choice survives being saved and read back.
        val encoded = encodeAccountSections(mapOf("gmail" to true, "whatsapp" to false))
        assertEquals("gmail=1,whatsapp=0", encoded)
        assertEquals(mapOf("gmail" to true, "whatsapp" to false), decodeAccountSections(encoded))
        assertEquals(emptyMap(), decodeAccountSections(null))
        assertEquals(mapOf("gmail" to true), decodeAccountSections("gmail=1,bad,x=2"))
    }

    @Test
    fun theHubCountEqualsTheRedRowsShownOnLoad() {
        val l = accountsLayout(accounts)
        val redRows = l.filter { it.expanded }.flatMap { it.accounts }.filter { accountIndicator(it) == HealthLevel.Bad }
        assertEquals(failingAccountCount(accounts), redRows.size)
        assertEquals(listOf("telegram:1"), redRows.map { it.id })
        // No red account is hidden in a folded network.
        assertTrue(l.filter { !it.expanded }.flatMap { it.accounts }.none(::accountFailing))
    }

    @Test
    fun searchFiltersAndOpensTheMatches() {
        val l = accountsLayout(accounts, saved = mapOf("gmail" to false), query = "example.com")
        assertEquals(listOf("gmail"), l.map { it.network })
        assertTrue(l.single().expanded)
        assertEquals(listOf("telegram"), accountsLayout(accounts, query = "telegram").map { it.network })
        assertTrue(accountsLayout(accounts, query = "nobody").isEmpty())
    }
    @Test
    fun availableNetworksWithoutAccountsFoldAndRemainSearchable() {
        val available = setOf("signal", "gmail", "androidcalendar", ArrivalsNetwork, GPhotosNetwork, TrackingNetwork)
        val rows = accountsLayout(accounts, available = available)
        for (network in listOf("androidcalendar", ArrivalsNetwork, GPhotosNetwork, TrackingNetwork)) {
            val row = rows.single { it.network == network }
            assertEquals(0, row.accountCount)
            assertTrue(row.accounts.isEmpty())
            assertNull(row.indicator)
            assertFalse(row.expanded)
        }
        val matching = accountsLayout(accounts, available = available, query = "quick share").single()
        assertEquals("Quick Share · 0", matching.title)
        assertTrue(matching.expanded)
        val filtered = accountsLayout(accounts, available = available, query = "alice@example.com").single()
        assertEquals("Gmail · 3", filtered.title)
        assertEquals(1, filtered.accounts.size)
    }

}
