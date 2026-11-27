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
    for ((network, contents, formats) in listOf(
        Triple("linkedin", "Connections, messages and invitations", "LinkedIn ZIP or Connections CSV"),
        Triple("messenger", "Friends", "JSON or ZIP"),
        Triple("instagram", "Followers and following", "JSON export ZIP"),
    )) {
        SettingsHeader(if (network == "messenger") "Facebook" else networkLabel(network))
        SettingsRow(contents, formats)
        val owners = saved.orEmpty().filter { fileImportNetwork(it.network) == network }
        for (owner in owners) {
            FileImportRow(api, owner, network) { selected = owner }
        }
        if (saved != null && owners.none { !isLegacyFileImport(it.network) }) {
            val account = networkLabel(network)
            SettingsRow("Connect $account", "A saved $account account is needed for a new import",
                onClick = { nav.go(SettingsSection.Accounts.target) })
        }
    }
    if (accountError) SettingsRow("Account imports unavailable", "Couldn't read saved accounts")
    else if (saved == null) SettingsRow("Loading saved accounts…", "")

    StorageBackupHook.importData?.let { open ->
        SettingsHeader("Mux archives")
        SettingsRow("Import mux archive", "Review or restore a mux data archive", onClick = open)
    }

    selected?.let { owner ->
        val network = fileImportNetwork(owner.network)
        if (network != null) {
            ModalBottomSheet(onDismissRequest = { selected = null }) {
                FileImportPanel(api, owner.id, network, legacy = isLegacyFileImport(owner.network), onDone = { selected = null })
            }
        }
    }
}
