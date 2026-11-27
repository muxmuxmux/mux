package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class AccountsLayoutTest {
    private fun account(id: String, network: String, state: String = "CONNECTED", name: String = id) =
        Account(id = id, kind = "chat", network = network, state = state, remoteName = name)

    @Test
    fun flatListSortsByNetworkAndKeepsSavedDisconnectedAccounts() {
        val accounts = listOf(
            account("wa", "whatsapp", name = "Alice"),
            account("tg2", "telegram", name = "Carol"),
            account("line", "line", "TRANSIENT_DISCONNECT", "Dave"),
            account("tg1", "telegram", "BAD_CREDENTIALS", "Bob"),
            account("placeholder", "irc", "UNCONFIGURED"),
            account("sms", "androidsms"),
            account("quick", ArrivalsNetwork),
        )

        assertEquals(listOf("line", "sms", "quick", "tg1", "tg2", "wa"),
            accountsInDisplayOrder(accounts).map { it.id })
        assertEquals(listOf("tg1", "tg2"), accountsInDisplayOrder(accounts, "  TELEgram ").map { it.id })
        assertEquals(listOf("line"), accountsInDisplayOrder(accounts, "Dave").map { it.id })
        assertTrue(accountsInDisplayOrder(accounts, "nobody").isEmpty())
    }

    @Test
    fun pickerCountsConfiguredAccountsIndependentlyOfSearchAndImports() {
        val accounts = listOf(
            account("one", "messenger"),
            account("two", "messenger", "LOGGED_OUT"),
            account("earlier", "fbexport"),
            account("none", "line", "UNCONFIGURED"),
            account("photos", GPhotosNetwork),
            account("phone", ArrivalsNetwork),
        )
        assertEquals(listOf("earlier", "one", "two"),
            accountsInDisplayOrder(accounts, "messenger").map { it.id })
        val choices = accountSetupChoices(
            accounts,
            setOf("line", "messenger", GPhotosNetwork, ArrivalsNetwork),
            setOf(GPhotosNetwork, ArrivalsNetwork),
            setOf(ArrivalsNetwork),
        )
        assertEquals(listOf(AccountSetupChoice("line", 0), AccountSetupChoice("messenger", 2),
            AccountSetupChoice(ArrivalsNetwork, 1)), choices)
    }
}
