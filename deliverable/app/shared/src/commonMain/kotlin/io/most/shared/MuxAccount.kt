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
internal fun MuxAccountScreen(onBack: () -> Unit) {
    val exchange by SettingsExchangeHook.folders.collectAsState()
    Scaffold(topBar = { TopAppBar(title = { Text("Mux") }, navigationIcon = { BackIconButton(onBack) }) }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState())) {
            SettingsHeader("Mux archives")
            StorageBackupHook.importData?.let { open ->
                SettingsRow("Import mux archive", "Review or restore a mux data archive", onClick = open)
            }
            StorageBackupHook.export?.let { open ->
                SettingsRow("Export mux archive", "Save a portable backup", onClick = open)
            }
            SettingsExchangeHook.pick?.let { choose ->
                SettingsHeader("Settings exchange")
                SettingsRow("Import folder", exchange.inbox ?: "Choose where to read settings",
                    onClick = { if (!exchange.busy) choose(ExchangeFolder.Inbox) })
                SettingsRow("Export folder", exchange.outbox ?: "Choose where to send settings",
                    onClick = { if (!exchange.busy) choose(ExchangeFolder.Outbox) })
                SettingsExchangeHook.clear?.let { clear ->
                    if (exchange.inbox != null) SettingsRow("Disconnect import folder", onClick = { if (!exchange.busy) clear(ExchangeFolder.Inbox) })
                    if (exchange.outbox != null) SettingsRow("Disconnect export folder", onClick = { if (!exchange.busy) clear(ExchangeFolder.Outbox) })
                }
                val sync = SettingsExchangeHook.sync
                if (sync != null && (exchange.inbox != null || exchange.outbox != null)) {
                    SettingsRow("Sync settings now", exchange.status.orEmpty(), onClick = { if (!exchange.busy) sync() })
                } else {
                    exchange.status?.let { message ->
                        Text(message, Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                    }
                }
            }
        }
    }
}
