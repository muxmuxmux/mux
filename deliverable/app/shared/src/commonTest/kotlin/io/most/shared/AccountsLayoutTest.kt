package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class AccountsLayoutTest {
    private fun account(id: String, network: String, state: String = "CONNECTED", name: String = id) =
        Account(id = id, kind = "chat", network = network, state = state, remoteName = name)

    @Test
    fun nativeSourceSetupUsesOneRowUntilItsAccountArrives() {
        val states = mapOf("maccontacts" to "waiting", "maccalendar" to "denied")
        val preview = accountsInDisplayOrder(accountsWithNativeSetup(emptyList(), states))
        assertEquals(listOf("maccalendar", "maccontacts"), preview.map { it.network })
        assertEquals("maccontacts", setupSourceFromAccountId(preview.last().id))
        val live = Account("maccontacts:device", network = "maccontacts", kind = "contacts", state = "CONNECTED")
        val ready = accountsInDisplayOrder(accountsWithNativeSetup(listOf(live), states))
        assertEquals(listOf("mac-source:maccalendar", live.id), ready.map { it.id })
    }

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
    }

    @Test
    fun earlierImportsKeepTheirPlaceInTheListAndDoNotCountAsConnectedAccounts() {
        val accounts = listOf(
            account("one", "messenger"),
            account("two", "messenger", "LOGGED_OUT"),
            account("earlier", "fbexport"),
            account("none", "line", "UNCONFIGURED"),
            account("photos", GPhotosNetwork),
            account("phone", ArrivalsNetwork),
        )
        assertEquals(listOf("earlier", "one", "two"),
            accountsInDisplayOrder(accounts).filter { fileImportNetwork(it.network) == "messenger" }.map { it.id })
        val choices = accountSetupChoices(
            accounts,
            setOf("whatsapp", "line", "messenger", GPhotosNetwork, ArrivalsNetwork, "irc"),
            setOf(GPhotosNetwork, ArrivalsNetwork),
            setOf(ArrivalsNetwork),
        )
        assertEquals(listOf(
            AccountSetupChoice("irc", 0),
            AccountSetupChoice("line", 0),
            AccountSetupChoice("whatsapp", 0),
            AccountSetupChoice("messenger", 2),
            AccountSetupChoice(ArrivalsNetwork, 1),
        ), choices)
    }

    @Test
    fun aWatchedFolderCountsAsSetupBeforeTheFirstImport() {
        val empty = FileImportStatus()
        assertEquals("LinkedIn Import" to "Watching export folder", accountImportLabels("LinkedIn", empty, watching = true, legacy = false))
        assertEquals("Set up LinkedIn import" to null, accountImportLabels("LinkedIn", empty, watching = false, legacy = false))
        assertEquals("LinkedIn Import" to null, accountImportLabels("LinkedIn", empty, watching = null, legacy = false))
        assertEquals("Earlier LinkedIn Import" to null, accountImportLabels("LinkedIn", empty, watching = false, legacy = true))
    }

    @Test
    fun aPendingExportUsesItsStateAndKeepsFolderAndProviderIssuesDistinct() {
        val waiting = MostJson.decodeFromString<FileImportStatus>(
            """{"export_state":"waiting","folder_issue":"access"}""")
        assertEquals("LinkedIn Import" to "Check export folder access",
            accountImportLabels("LinkedIn", waiting, watching = true, legacy = false))
        assertEquals("Sign in to continue the import", waiting.copy(exportIssue = "sign_in").progressLabel())
        assertEquals("LinkedIn Import" to "Waiting for export",
            accountImportLabels("LinkedIn", waiting.copy(folderIssue = ""), watching = false, legacy = false))
    }

    @Test
    fun acceptedMetaExportsNeedAnExplicitArchiveType() {
        val waiting = FileImportStatus(exportState = "waiting")
        assertEquals(true, waiting.requiresMetaArchiveType("instagram"))
        assertEquals(true, waiting.copy(exportState = "complete").requiresMetaArchiveType("messenger"))
        assertEquals(false, waiting.requiresMetaArchiveType("linkedin"))
        assertEquals(false, FileImportStatus().requiresMetaArchiveType("instagram"))
    }
}
