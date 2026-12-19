package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertTrue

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
    fun displayOrderSortsByNetworkAndKeepsSavedDisconnectedAccounts() {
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
    fun earlierImportsKeepTheirOwnersAndDoNotCountAsConnectedAccounts() {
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
    fun configuredAccountsUseNonemptyGroupsInDisplayOrder() {
        val accounts = listOf(
            account("tg2", "telegram", "LOGGED_OUT", "Carol"),
            account("gmail", "gmail").copy(kind = "email"),
            account("quick", ArrivalsNetwork).copy(kind = "files"),
            account("tracking", TrackingNetwork).copy(kind = "tracking"),
            account("sms", PhoneSmsNetwork).copy(kind = "sms"),
            account("tg1", "telegram", name = "Alice"),
            account("photos", GPhotosNetwork).copy(kind = "photos"),
            account("calls", PhoneNetwork).copy(kind = "calls"),
            account("code", "github").copy(kind = "code"),
            account("phone-calendar", "androidcalendar").copy(kind = "calendar"),
            account("phone-contacts", "androidcontacts").copy(kind = "contacts"),
            account("placeholder", "irc", "UNCONFIGURED"),
        )
        val layout = accountsLayout(accountsWithNativeSetup(accounts, mapOf("maccontacts" to "waiting", "maccalendar" to "denied")))
        val groups = AccountGroup.entries.mapNotNull { group -> layout.groups[group]?.let { group to it.map(Account::id) } }
        assertEquals(listOf(
            AccountGroup.Chats to listOf("sms", "tg1", "tg2"),
            AccountGroup.Email to listOf("gmail"),
            AccountGroup.Contacts to listOf("mac-source:maccontacts", "phone-contacts"),
            AccountGroup.Calendar to listOf("mac-source:maccalendar", "phone-calendar"),
            AccountGroup.Photos to listOf("photos"),
            AccountGroup.Code to listOf("code"),
            AccountGroup.Nearby to listOf("quick"),
            AccountGroup.Local to listOf("calls", "tracking"),
        ), groups)
    }

    @Test
    fun importRowsRetainExactOwnersAndDistinguishSameProviderAccounts() {
        val accounts = listOf(
            account("messenger:2", "messenger", "LOGGED_OUT", "Carol").copy(prefs = AccountPrefs(label = "Work")),
            account("messenger:1", "messenger", name = "Alice").copy(prefs = AccountPrefs(label = "Work")),
            account("earlier", "fbexport", name = "Earlier archive"),
            account("instagram", "instagram", "UNCONFIGURED"),
            account("googlephotos", GPhotosNetwork),
        )
        val layout = accountsLayout(accounts)
        assertEquals(listOf("googlephotos", "earlier", "messenger:1", "messenger:2"), layout.imports.map { it.owner.id })
        assertEquals(listOf(null, "Earlier archive", "Work · Alice", "Work · Carol"), layout.imports.map { it.ownerLabel })
        assertEquals(listOf(GPhotosNetwork, "messenger", "messenger", "messenger"), layout.imports.map { it.provider })
        assertFalse(layout.groups.values.flatten().any { it.id == "earlier" })
        assertEquals(layout, accountsLayout(accounts.reversed()))
    }

    @Test
    fun proofGroupsPairedHistoryOnlyWithItsExactLocalAccount() {
        val local = account("matrix:local", "matrix", name = "Same label")
        val different = account("matrix:other", "matrix", name = "Same label")
        val archived = account("archive:linkedin", "linkedin", name = "Same label").copy(importedPlaceholder = true)
        val android = account("history:android", "matrix", name = "Same label").copy(
            peerDeviceId = "android", peerDeviceName = "Android phone", sameProviderAccountId = local.id)
        val tablet = android.copy(id = "history:tablet", state = "DISCONNECTED", peerDeviceId = "tablet", peerDeviceName = "Tablet")
        val differentPeer = android.copy(id = "history:other", sameProviderAccountId = "")
        val unverifiedLinkedIn = android.copy(id = "history:linkedin", network = "linkedin", sameProviderAccountId = archived.id)
        val importedLinkedIn = unverifiedLinkedIn.copy(id = "history:imported-linkedin", sameProviderAccountId = "",
            sameImportedAccountId = archived.id)
        val wrongImportProvider = importedLinkedIn.copy(id = "history:wrong-import-provider", network = "instagram")
        val wrongImportKind = android.copy(id = "history:wrong-import-kind", sameProviderAccountId = "",
            sameImportedAccountId = local.id)
        val archivedMessages = archived.copy(id = "archive:gmessages", network = "gmessages")
        val phoneMessages = android.copy(id = "history:gmessages", network = "gmessages", sameProviderAccountId = "")
        val archiveSummary = phoneMessages.copy(id = "history:archive", remoteName = "Imported archive history")
        val wrongProvider = android.copy(id = "history:gchat", network = "googlechat")
        val unknownProvider = android.copy(id = "history:unknown", network = "unknown-fixture")
        val accounts = listOf(local, different, archived, android, tablet, differentPeer, unverifiedLinkedIn,
            archivedMessages, phoneMessages, archiveSummary, wrongProvider, unknownProvider, importedLinkedIn,
            wrongImportProvider, wrongImportKind)
        val layout = accountsLayout(accounts)

        assertEquals(setOf(local, different, archived, archivedMessages, differentPeer, unverifiedLinkedIn,
            phoneMessages, archiveSummary, wrongProvider, wrongImportProvider, wrongImportKind), layout.groups[AccountGroup.Chats]?.toSet())
        assertEquals(setOf(android, tablet), layout.pairedHistoryByAccount[local.id]?.toSet())
        assertEquals(listOf(importedLinkedIn), layout.pairedHistoryByAccount[archived.id])
        assertEquals(setOf(local.id, archived.id), layout.pairedHistoryByAccount.keys)
        assertEquals(listOf(unknownProvider), layout.groups[AccountGroup.PairedHistory])
        assertEquals(layout, accountsLayout(accounts.reversed()))
    }

    @Test
    fun aWatchedFolderCountsAsSetupBeforeTheFirstImport() {
        val empty = FileImportStatus()
        assertEquals("LinkedIn Import" to "Watching export folder", accountImportLabels("LinkedIn", empty, watching = true, legacy = false))
        assertEquals("LinkedIn Import" to "Not set up", accountImportLabels("LinkedIn", empty, watching = false, legacy = false))
        assertEquals("LinkedIn Import" to null, accountImportLabels("LinkedIn", empty, watching = null, legacy = false))
        assertEquals("Earlier LinkedIn Import" to null, accountImportLabels("LinkedIn", empty, watching = false, legacy = true))
    }

    @Test
    fun aPendingExportUsesItsStateAndKeepsFolderAndProviderIssuesDistinct() {
        val waiting = MostJson.decodeFromString<FileImportStatus>(
            """{"export_state":"waiting","folder_issue":"access"}""")
        assertEquals("LinkedIn Import" to "Check export folder access",
            accountImportLabels("LinkedIn", waiting, watching = true, legacy = false))
        assertEquals("Sign in to continue the import · Check export folder access",
            waiting.copy(exportIssue = "sign_in").progressLabel())
        assertEquals("Check export folder access", waiting.copy(exportDetail = "reading").progressLabel())
        assertEquals("LinkedIn Import" to "Waiting for export",
            accountImportLabels("LinkedIn", waiting.copy(folderIssue = ""), watching = false, legacy = false))
    }

    @Test
    fun legacyAccountImportAttentionIsAPlaceholderUntilImportStatusLoads() {
        val warning = "Export import needs attention"
        assertEquals("Facebook Import" to warning,
            accountImportLabels("Facebook", status = null, watching = null, legacy = false, attentionText = warning))
        val status = FileImportStatus(exportIssue = "reauth_required")
        assertEquals("Facebook Import" to "Confirm your Facebook password to continue",
            accountImportLabels("Facebook", status, watching = false, legacy = false, attentionText = warning))
        assertEquals("Facebook Import" to "Not set up",
            accountImportLabels("Facebook", FileImportStatus(), watching = false, legacy = false, attentionText = warning))
    }

    @Test
    fun importStatusSuppliesProviderAndFolderDiagnostics() {
        val status = FileImportStatus(exportIssue = "error", exportDetail = "instagram_archive_html", folderIssue = "unreadable")
        assertTrue(status.needsAttention)
        assertEquals("Instagram Import" to "Instagram returned a webpage instead of the archive · Couldn't read the export file",
            accountImportLabels("Instagram", status, watching = true, legacy = false))
        assertEquals("Couldn't read the export file", status.folderIssueLabel())
        val checkpoint = FileImportStatus(exportIssue = "reauth_required", exportDetail = "checkpoint")
        assertEquals("Complete verification with the provider to continue", checkpoint.progressLabel())
    }

    @Test
    fun nativeSignInRecoveryIsAvailableInItsAccountDetails() {
        val steam = account("steam:fixture", "steam")
        assertFalse(showsAccountRelogin(steam))
        val signedOut = steam.copy(state = "BAD_CREDENTIALS",
            attention = AccountAttention("bad_credentials", "Logged out by the network", "relogin"))
        assertTrue(showsAccountRelogin(signedOut))
        assertEquals("Logged out by the network", accountHealth(signedOut).label)
        assertTrue(showsAccountRelogin(account("bridge:fixture", "telegram").copy(bridgeId = "telegram")))
        assertTrue(showsAccountRelogin(account("gmail:fixture", "gmail")))
    }

    @Test
    fun localLogoutKeepsTheAccountVisibleWithoutAnAttentionBadge() {
        val active = MostJson.decodeFromString<Account>(
            """{"id":"instagram:fixture","network":"instagram","state":"CONNECTED","can_logout":true}""",
        )
        val loggedOut = MostJson.decodeFromString<Account>(
            """{"id":"instagram:fixture","network":"instagram","state":"LOGGED_OUT","logged_out_locally":true}""",
        )
        assertTrue(active.canLogout)
        assertFalse(active.loggedOutLocally)
        assertFalse(loggedOut.canLogout)
        assertTrue(loggedOut.loggedOutLocally)
        assertEquals(listOf(active.id), accountsInDisplayOrder(listOf(loggedOut)).map(Account::id))
        assertEquals(HealthLevel.Unknown, accountHealth(loggedOut).level)
        assertEquals("Logged out", accountHealth(loggedOut).label)
        assertTrue(showsAccountRelogin(loggedOut))
    }

    @Test
    fun logoutFailurePropagatesAndSendsOnlyTheAccountScopedRequest() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val core = object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()

            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                throw CoreError("Couldn't stop this account.")
            }
        }
        val failure = assertFailsWith<CoreError> { Api(core).logoutAccount("instagram:fixture") }
        assertEquals("Couldn't stop this account.", failure.message)
        assertEquals(listOf("account.logout" to buildJsonObject { put("account_id", "instagram:fixture") }), calls)
    }

    @Test
    fun absentStoriesPreferenceIsOffAndUnsupportedAccountsHaveNoCapability() {
        val supported = MostJson.decodeFromString<Account>(
            """{"id":"instagram:alice","can_use_stories":true,"prefs":{"muted":true}}""",
        )
        assertTrue(supported.canUseStories)
        assertFalse(supported.prefs.storiesEnabled)
        assertTrue(supported.prefs.muted)
        assertFalse(Account("mail:alice").canUseStories)
        assertFalse(Account("instagram:bob").prefs.storiesEnabled)
    }

    @Test
    fun storyToggleSendsOneExactAccountAndSurfacesFailures() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val core = object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()

            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                if (params["stories_enabled"] == JsonPrimitive(false)) throw CoreError("Couldn’t save choices.")
                return buildJsonObject {
                    put("id", "instagram:bob")
                    put("can_use_stories", true)
                    put("prefs", buildJsonObject { put("stories_enabled", true) })
                }
            }
        }
        val api = Api(core)
        val saved = api.setAccountStoriesEnabled("instagram:bob", true)
        assertEquals("instagram:bob", saved.id)
        assertTrue(saved.prefs.storiesEnabled)
        val failure = assertFailsWith<CoreError> { api.setAccountStoriesEnabled("instagram:bob", false) }
        assertEquals("Couldn’t save choices.", failure.message)
        assertEquals(listOf(true, false).map { enabled ->
            "account.set_prefs" to buildJsonObject {
                put("account_id", "instagram:bob")
                put("stories_enabled", enabled)
            }
        }, calls)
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
