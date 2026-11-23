package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

/** Accounts with their health badges (login-and-health.md), and the networks to add one on. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AccountsScreen(api: Api, onBack: () -> Unit, onLogin: (String, LoginFlow) -> Unit, onTelegramSetup: () -> Unit, onLogs: () -> Unit = {}, onDoctor: () -> Unit = {}) {
    var accounts by remember { mutableStateOf<List<Account>>(emptyList()) }
    var nets by remember { mutableStateOf<List<NetworkInfo>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(api) {
        suspend fun load() {
            try {
                accounts = api.accounts(); nets = api.networks(); error = null
            } catch (e: Exception) {
                error = e.message
            }
        }
        load()
        api.client.events.collect { evt ->
            if (evt.type() in setOf("account.changed", "network.changed", "core.ready")) load()
        }
    }

    Scaffold(topBar = {
        TopAppBar(title = { Text("Accounts") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } },
            actions = { TextButton(onClick = onLogs) { Text("Logs") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(12.dp)) {
            BackgroundHealthCard(onOpenDoctor = onDoctor)
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if (accounts.isEmpty()) {
                Text("No accounts yet.", modifier = Modifier.padding(vertical = 8.dp))
            }
            for (acc in accounts) {
                AccountRow(acc)
                Spacer(Modifier.height(8.dp))
            }
            Spacer(Modifier.height(16.dp))
            Text("Add an account", style = MaterialTheme.typography.titleMedium)
            Text(
                "Each login is a new linked device of your account. Add Meta accounts (WhatsApp, Messenger) one at a time, days apart.",
                style = MaterialTheme.typography.bodySmall,
            )
            Spacer(Modifier.height(8.dp))
            if (nets.isEmpty()) Text("Starting networks…")
            for (net in nets) {
                Card(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                    Column(Modifier.padding(12.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Spacer(Modifier.size(10.dp).clip(CircleShape).background(networkColor(net.id)))
                            Spacer(Modifier.width(8.dp))
                            Text(net.displayName, fontWeight = FontWeight.SemiBold)
                        }
                        when {
                            net.needsConfig == "telegram_api_keys" -> {
                                Text("Telegram needs your own app keys from my.telegram.org.", style = MaterialTheme.typography.bodySmall)
                                OutlinedButton(onClick = onTelegramSetup) { Text("Set up Telegram") }
                            }
                            net.startError.isNotBlank() -> Text("Failed to start: ${net.startError}", color = MaterialTheme.colorScheme.error)
                            !net.running -> Text("Starting…", style = MaterialTheme.typography.bodySmall)
                            // Telegram's bot-token and manual-session flows are not personal-account logins.
                            else -> for (flow in net.flows.filterNot { net.id == "telegram" && it.id in setOf("bot", "manual") }) {
                                if (net.id == "gmessages" && flow == net.flows.first()) {
                                    Text(
                                        "Pairing Google Messages may end another active web session (for example Beeper's). " +
                                            "Only pair after you decided where Google Messages should run.",
                                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error,
                                    )
                                }
                                OutlinedButton(onClick = { onLogin(net.id, flow) }, modifier = Modifier.fillMaxWidth().padding(top = 4.dp)) {
                                    Text(flow.name)
                                }
                                if (flow.description.isNotBlank()) Text(flow.description, style = MaterialTheme.typography.bodySmall)
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun AccountRow(acc: Account) {
    val (color, label) = healthOf(acc.state)
    Card(Modifier.fillMaxWidth()) {
        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
            Spacer(Modifier.size(12.dp).clip(CircleShape).background(color))
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text("${networkLabel(acc.network)} · ${acc.remoteName.ifBlank { acc.id.substringAfter(':') }}", fontWeight = FontWeight.SemiBold)
                Text(label, style = MaterialTheme.typography.bodySmall)
                val detail = listOf(acc.stateError, acc.stateMessage).filter { it.isNotBlank() }.joinToString(": ")
                if (detail.isNotBlank()) Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
            }
        }
    }
}

/** Maps a bridgev2 BridgeState to a badge colour and label. */
fun healthOf(state: String): Pair<Color, String> = when (state) {
    "CONNECTED" -> Color(0xFF2E9E5B) to "Connected"
    "BACKFILLING" -> Color(0xFF2E9E5B) to "Syncing history"
    "CONNECTING", "STARTING", "" -> Color(0xFFE0A100) to "Connecting"
    "TRANSIENT_DISCONNECT" -> Color(0xFFE0A100) to "Reconnecting"
    "BAD_CREDENTIALS" -> Color(0xFFD03A2F) to "Logged out by the network; log in again"
    "LOGGED_OUT" -> Color(0xFFD03A2F) to "Logged out"
    "UNKNOWN_ERROR" -> Color(0xFFD03A2F) to "Error"
    else -> Color(0xFF888888) to state
}

/** Telegram app keys: the user creates them at my.telegram.org; most never creates them (safety.md). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TelegramSetupScreen(api: Api, onDone: () -> Unit) {
    var apiId by remember { mutableStateOf("") }
    var apiHash by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    Scaffold(topBar = {
        TopAppBar(title = { Text("Set up Telegram") }, navigationIcon = { TextButton(onClick = onDone) { Text("Back") } })
    }) { padding ->
        Column(Modifier.padding(padding).padding(16.dp).verticalScroll(rememberScrollState())) {
            Text(
                "1. Open my.telegram.org in a browser and log in with your phone number.\n" +
                    "2. Choose \"API development tools\" and create an app (any name, platform Android).\n" +
                    "3. Copy the api_id and api_hash here. They stay on this device.",
            )
            Spacer(Modifier.height(12.dp))
            OutlinedTextField(apiId, { apiId = it.filter(Char::isDigit) }, label = { Text("api_id") }, singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), modifier = Modifier.fillMaxWidth())
            OutlinedTextField(apiHash, { apiHash = it.trim() }, label = { Text("api_hash") }, singleLine = true, modifier = Modifier.fillMaxWidth())
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Spacer(Modifier.height(12.dp))
            Button(enabled = !busy && apiId.isNotBlank() && apiHash.length >= 16, onClick = {
                busy = true
                scope.launch {
                    try {
                        api.configureTelegram(apiId.toInt(), apiHash)
                        onDone()
                    } catch (e: Exception) {
                        error = e.message
                    }
                    busy = false
                }
            }) { Text(if (busy) "Starting Telegram…" else "Save") }
        }
    }
}
