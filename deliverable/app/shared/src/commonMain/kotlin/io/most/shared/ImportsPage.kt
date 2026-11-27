package io.most.shared

import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ImportsPage(api: Api, nav: SettingsNav) {
    val photosAccess by GPhotosHook.access.collectAsState()
    var accounts by remember(api) { mutableStateOf<List<Account>?>(null) }
    var accountError by remember(api) { mutableStateOf(false) }
    var selected by remember(api) { mutableStateOf<Account?>(null) }
    LaunchedEffect(api) {
        suspend fun load() {
            try {
                accounts = accountsInDisplayOrder(api.accounts()).filter { fileImportNetwork(it.network) != null }
                accountError = false
            } catch (e: Exception) {
                e.rethrowCancellation()
                accountError = true
            }
        }
        load()
        api.client.events.collect { if (it.type() in AccountListEvents) load() }
    }

    SettingsHeader("Photos")
    if (photosAccess == GPhotosAccess.Available) {
        SettingsLinkRow("gphotos", nav, "Set up Takeout, import an archive, or check progress")
    } else {
        SettingsRow("Google Photos", "Takeout import is unavailable on this device")
    }

    SettingsHeader("Account exports")
    val saved = accounts
    for ((network, label, formats) in listOf(
        Triple("linkedin", "LinkedIn", "Connections CSV or ZIP"),
        Triple("messenger", "Facebook", "Friends JSON or ZIP"),
    )) {
        SettingsHeader(label)
        SettingsRow(
            if (network == "messenger") "Friends only" else "Connections only",
            formats,
        )
        val owners = saved.orEmpty().filter { fileImportNetwork(it.network) == network }
        for (owner in owners) {
            FileImportRow(api, owner, network) { selected = owner }
        }
        if (saved != null && owners.none { !isLegacyFileImport(it.network) }) {
            val account = if (network == "messenger") "Messenger" else "LinkedIn"
            SettingsRow("Connect $account", "A saved $account account is needed for a new import",
                onClick = { nav.go(SettingsSection.Accounts.target) })
        }
    }
    if (accountError) SettingsRow("Account imports unavailable", "Couldn't read saved accounts")
    else if (saved == null) SettingsRow("Loading saved accounts…", "")

    StorageBackupHook.importData?.let { open ->
        SettingsHeader("Mux archives")
        SettingsRow("Import mux archive", "Review a data archive or open legacy offline history", onClick = open)
    }

    SettingsHeader("Unavailable formats")
    SettingsRow("Message archives", "Facebook messages, Instagram exports and general chat archives")

    selected?.let { owner ->
        val network = fileImportNetwork(owner.network)
        if (network != null) {
            ModalBottomSheet(onDismissRequest = { selected = null }) {
                FileImportPanel(api, owner.id, network, legacy = isLegacyFileImport(owner.network), onDone = { selected = null })
            }
        }
    }
}
