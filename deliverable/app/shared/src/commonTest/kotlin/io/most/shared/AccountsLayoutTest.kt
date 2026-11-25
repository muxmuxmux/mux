package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

class AccountsLayoutTest {
    private val loggedOut = AccountAttention("bad_credentials", "Logged out by the network", "relogin")
    private fun acc(id: String, network: String, state: String = "CONNECTED", attention: AccountAttention? = null, kind: String = "chat", name: String = id) =
        Account(id = id, kind = kind, network = network, state = state, remoteName = name, attention = attention)

    private val accounts = listOf(
        acc("whatsapp:1", "whatsapp", name = "Alice"),
        acc("telegram:1", "telegram", "BAD_CREDENTIALS", loggedOut, name = "Bob"),
        acc("signal:1", "signal", name = "Carol"),
        acc("gmail:1", "gmail", kind = "email", name = "alice@example.com"),
        acc("outlook:1", "outlook", kind = "email", name = "bob@example.com"),
        acc("instagram:1", "instagram", name = "alice.example"),
        acc("github:1", "github", kind = "code", name = "alice"),
        acc("androidcalllog:device", PhoneNetwork, kind = "calls", name = "Phone calls"),
        acc("androidcontacts:device", "androidcontacts", "CONTACTS_OFF", AccountAttention("contacts_off", "Contacts access off", "contacts"), kind = "contacts"),
        acc("localsend:1", "localsend", name = "Phone"),
        acc(GPhotosNetwork + ":takeout", GPhotosNetwork, name = "Google Photos", kind = "photos"),
        acc("tracking:device", TrackingNetwork, kind = "tracking", name = "Tracking"),
        // Installed with no login: grey, not counted.
        acc("irc:", "irc", "UNCONFIGURED"),
    )

    @Test
    fun groupsFollowTheRailsNetworkGroups() {
        val l = accountsLayout(accounts)
        assertEquals(listOf("Phone · 2", "Chats · 4", "Social · 1", "Email · 2", "GitHub · 1", "Nearby · 1", "Photos · 1", "Tracking · 1"),
            l.sections.map { it.title })
        assertEquals(listOf("Bob", "Carol", "Alice", "irc:").sorted(), l.sections.first { it.group == AccountGroup.Chats }.accounts.map { accountDisplayName(it) }.sorted())
        assertEquals(AccountGroup.Phone, accountGroupOf(acc("qrcontacts:codes", "qrcontacts", kind = "contacts")))
    }

    @Test
    fun problemsArePinnedAtTheTopAndCounted() {
        val l = accountsLayout(accounts)
        assertEquals("Needs attention · 2", l.attentionTitle)
        assertEquals(listOf("telegram:1", "androidcontacts:device"), l.attention.map { it.id })
        // The hub's Accounts badge counts exactly the accounts on the page that are red.
        assertEquals(failingAccountCount(accounts), l.attention.size)
        val redRows = l.sections.flatMap { it.accounts }.filter { accountHealth(it).level == HealthLevel.Bad }.map { it.id }.toSet()
        assertEquals(l.attention.map { it.id }.toSet(), redRows)
        assertEquals(1, l.sections.first { it.group == AccountGroup.Chats }.failing)
        assertNull(accountsLayout(accounts.filter { it.attention == null }).attentionTitle)
    }

    @Test
    fun groupsWithAProblemStartOpenAndTheUsersChoiceIsKept() {
        val l = accountsLayout(accounts)
        val open = l.sections.filter { it.expanded }.map { it.group }
        assertEquals(listOf(AccountGroup.Phone, AccountGroup.Chats), open)
        val chosen = accountsLayout(accounts, choices = mapOf("chats" to false, "email" to true))
        assertEquals(listOf(AccountGroup.Phone, AccountGroup.Email), chosen.sections.filter { it.expanded }.map { it.group })
        // The choice survives being saved and read back.
        val saved = encodeAccountSections(mapOf("chats" to false, "email" to true))
        assertEquals("chats=0,email=1", saved)
        assertEquals(mapOf("chats" to false, "email" to true), decodeAccountSections(saved))
        assertEquals(emptyMap(), decodeAccountSections(null))
        assertEquals(mapOf("email" to true), decodeAccountSections("email=1,bad,x=2"))
    }

    @Test
    fun searchFiltersAndOpensTheMatches() {
        val l = accountsLayout(accounts, choices = mapOf("email" to false), query = "example.com")
        assertEquals(listOf("Email · 2"), l.sections.map { it.title })
        assertTrue(l.sections.single().expanded)
        assertEquals(listOf("Telegram"), accountsLayout(accounts, query = "telegram").sections.flatMap { it.accounts }.map { networkLabel(it.network) })
        assertTrue(accountsLayout(accounts, query = "nobody").sections.isEmpty())
    }
}
