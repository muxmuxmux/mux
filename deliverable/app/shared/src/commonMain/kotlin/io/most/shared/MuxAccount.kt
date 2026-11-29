package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.MutableStateFlow

enum class ExchangeFolder { Inbox, Outbox }

data class ExchangeFolders(
    val inbox: String? = null,
    val outbox: String? = null,
    val status: String? = null,
    val busy: Boolean = false,
)

object SettingsExchangeHook {
    val folders = MutableStateFlow(ExchangeFolders())
    var pick: ((ExchangeFolder) -> Unit)? = null
    var clear: ((ExchangeFolder) -> Unit)? = null
    var sync: (() -> Unit)? = null
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun MuxArchiveScreen(folder: ExchangeFolder, onBack: () -> Unit, onImportedArchive: (() -> Unit)? = null) {
    val importing = folder == ExchangeFolder.Inbox
    val title = if (importing) "Import from Mux" else "Export from Mux"
    val exchange by SettingsExchangeHook.folders.collectAsState()
    val settingsFolder = if (importing) exchange.inbox else exchange.outbox
    val folderLabel = if (importing) "Import folder" else "Export folder"
    val folderHint = if (importing) "Choose where to read settings" else "Choose where to send settings"
    val disconnectLabel = if (importing) "Disconnect import folder" else "Disconnect export folder"
    Scaffold(topBar = { TopAppBar(title = { Text(title) }, navigationIcon = { BackIconButton(onBack) }) }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState())) {
            if (importing) {
                StorageBackupHook.importData?.let { open ->
                    SettingsHeader("Mux archive")
                    val description = if (ArchiveInboxHook.pickFolder != null) "Add contacts and messages to this library"
                    else "Review or restore a mux data archive"
                    SettingsRow("Import Mux archive", description, onClick = open)
                }
                if (ArchiveInboxHook.pickFolder != null && onImportedArchive != null) {
                    SettingsRow("Imported archive data", "Contacts and read-only conversations", onClick = onImportedArchive)
                }
                ArchiveFolderImport(exchange.inbox)
            } else {
                val export = StorageBackupHook.export
                val schedule = StorageBackupHook.schedule
                if (export != null || schedule != null) SettingsHeader("Mux archive")
                export?.let { open ->
                    SettingsRow("Export mux archive", "Save a portable backup", onClick = open)
                }
                schedule?.let { open ->
                    SettingsRow("Scheduled backup", "Choose a folder and how many verified copies to keep", onClick = open)
                }
            }

            SettingsExchangeHook.pick?.let { choose ->
                SettingsHeader("Settings exchange")
                SettingsRow(folderLabel, settingsFolder ?: folderHint, enabled = !exchange.busy,
                    onClick = { choose(folder) })
                if (settingsFolder != null) SettingsExchangeHook.clear?.let { clear ->
                    SettingsRow(disconnectLabel, enabled = !exchange.busy, onClick = { clear(folder) })
                }
                val sync = SettingsExchangeHook.sync
                if (sync != null && settingsFolder != null) {
                    SettingsRow("Sync settings now", exchange.status.orEmpty(), enabled = !exchange.busy, onClick = sync)
                } else {
                    exchange.status?.let { message ->
                        Text(message, Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                    }
                }
            }
        }
    }
}
