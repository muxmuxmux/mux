package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Icon
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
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
import androidx.compose.runtime.collectAsState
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

/**
 * The Accounts page, grouped by network (login-and-health.md "Accounts page"): each network with
 * accounts is a card listing them with their health, then a small "Add account"; networks without
 * one are listed compactly under "Add a network". Sign-in methods open in a sheet, recommended one
 * first. Problems show inline, only while there is one: failing background checks at the top, and
 * each account's or network's error on its row with the fix.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun AccountsScreen(
    api: Api,
    onBack: () -> Unit,
    onLogin: (String, LoginFlow) -> Unit,
    onTelegramSetup: () -> Unit,
    onLogs: () -> Unit = {},
    onNetworkLogs: (String) -> Unit = {},
    onAccount: (String) -> Unit = {},
    onNetworkSettings: (String) -> Unit = {},
) {
    var accounts by remember { mutableStateOf<List<Account>>(emptyList()) }
    var nets by remember { mutableStateOf<List<NetworkInfo>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    var adding by remember { mutableStateOf<NetworkInfo?>(null) }
    var addingBitchat by remember { mutableStateOf(false) }
    var addingLocalSend by remember { mutableStateOf(false) }
    var addingKdeConnect by remember { mutableStateOf(false) }
    // Whether the core has Tracking, which is added from here rather than signed in to (tracking.md).
    var trackingSupported by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    var addingGPhotos by remember { mutableStateOf(false) }

    LaunchedEffect(api) {
        suspend fun load() {
            try {
                accounts = api.accounts(); nets = api.networks(); error = null
                trackingSupported = runCatching { api.trackingStatus() }.isSuccess
            } catch (e: Exception) {
                error = e.message
            }
        }
        load()
        api.client.events.collect { evt ->
            if (evt.type() in setOf("account.changed", "account.removed", "network.changed", "core.ready", TrackingChangedEvent)) load()
        }
    }

    fun add(net: NetworkInfo) {
        if (net.needsConfig == "telegram_api_keys") onTelegramSetup() else adding = net
    }
    fun reconnect(acc: Account) {
        scope.launch {
            try { api.reconnectAccount(acc.id); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
        }
    }
    // The fix an account's problem offers inline, if any.
    fun fixFor(acc: Account, net: NetworkInfo?): AccountFix? {
        val health = healthOf(acc.state)
        if (health.level != HealthLevel.Bad) return null
        return when {
            acc.state == "CONTACTS_OFF" && PhoneContactsHook.request != null ->
                AccountFix("Use phone contacts") { PhoneContactsHook.request?.invoke() }
            // Google Photos: the browser at Google's sign-in for the stored account (google-photos.md).
            acc.network == GPhotosNetwork && health.relogin && GPhotosHook.openExport != null ->
                AccountFix("Sign in again") { gphotosSignInAgain() }
            health.relogin && net != null && net.flows.isNotEmpty() -> AccountFix("Log in again") { adding = net }
            acc.canReconnect -> AccountFix("Reconnect") { reconnect(acc) }
            else -> null
        }
    }

    Scaffold(topBar = {
        TopAppBar(title = { Text("Accounts") }, navigationIcon = { BackIconButton(onBack) },
            actions = { TextButton(onClick = onLogs) { Text("Logs") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(12.dp)) {
            // The phone's background checks, only those that fail (login-and-health.md "Background checks").
            BackgroundIssues()
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if (nets.isEmpty()) Text("Starting networks…", modifier = Modifier.padding(vertical = 8.dp))
            val known = nets.map { it.id }.toSet()
            for (net in nets) {
                val mine = accounts.filter { it.network == net.id }
                if (mine.isEmpty()) continue
                NetworkCard(net, mine, onAccount = onAccount, onSettings = { onNetworkSettings(net.id) }, onAdd = { add(net) },
                    onLogs = { onNetworkLogs(net.id) }, fixFor = { fixFor(it, net) })
            }
            // Accounts of sources that are not networks one signs in to, such as phone contacts and
            // Bitchat. Bitchat has one account at most, so its card has no Add account (bitchat.md).
            val others = accounts.filter { it.network !in known && it.network != PhoneNetwork && it.network != ArrivalsNetwork && it.network != GPhotosNetwork }
            for ((network, list) in others.groupBy { it.network }) {
                NetworkCard(NetworkInfo(id = network, displayName = networkLabel(network), running = true), list,
                    onAccount = onAccount, onSettings = null, onAdd = null, onLogs = { onNetworkLogs(network) },
                    fixFor = { fixFor(it, null) })
            }
            // The phone's call history is a network like the others, with its own Phone card (phone.md "In the hub").
            val phone = accounts.filter { it.network == PhoneNetwork }
            val callAccess by CallHistoryHook.access.collectAsState()
            if (phone.isNotEmpty() || callHistoryPromptShown(callAccess)) {
                NetworkCard(NetworkInfo(id = PhoneNetwork, displayName = networkLabel(PhoneNetwork), running = true), phone,
                    onAccount = onAccount, onSettings = null, onAdd = null, onLogs = { onNetworkLogs(PhoneNetwork) },
                    fixFor = { fixFor(it, null) }, extra = { CallHistoryPrompt() })
            }
            // Quick Share arrivals, the same way: their own card, with the opt-in inside (nearby-share.md).
            val arrivalAccounts = accounts.filter { it.network == ArrivalsNetwork }
            val arrivalsAccess by ArrivalsHook.access.collectAsState()
            if (arrivalAccounts.isNotEmpty() || arrivalsPromptShown(arrivalsAccess)) {
                NetworkCard(NetworkInfo(id = ArrivalsNetwork, displayName = networkLabel(ArrivalsNetwork), running = true), arrivalAccounts,
                    onAccount = onAccount, onSettings = null, onAdd = null, onLogs = { onNetworkLogs(ArrivalsNetwork) },
                    fixFor = { fixFor(it, null) }, extra = { ArrivalsPrompt() })
            }
            // Google Photos: its own card, opening its settings page (google-photos.md "On the Accounts page").
            val gphotos = accounts.filter { it.network == GPhotosNetwork }
            if (gphotos.isNotEmpty()) {
                NetworkCard(NetworkInfo(id = GPhotosNetwork, displayName = networkLabel(GPhotosNetwork), running = true), gphotos,
                    onAccount = { AppNavigation.request(NavRequest.Settings(SettingsSection.GooglePhotos.key)) }, onSettings = null,
                    onAdd = null, onLogs = { onNetworkLogs(GPhotosNetwork) }, fixFor = { fixFor(it, null) })
            }
            PhoneCalendarCard()
            val unused = nets.filter { n -> accounts.none { it.network == n.id } && n.id != TrackingNetwork }
            val bitchatAddable = BitchatHook.requestPermissions != null && accounts.none { it.network == "bitchat" }
            // LocalSend has one account at most too (localsend.md).
            val localsendAddable = LocalSendHook.available && accounts.none { it.network == "localsend" }
            // KDE Connect has one account at most, like Bitchat (kdeconnect.md).
            val kdeAddable = KdeConnectHook.available && accounts.none { it.network == "kdeconnect" }
            // Tracking has one account at most; adding it turns Tracking on and runs the backfill (tracking.md).
            val trackingAddable = trackingSupported && accounts.none { it.network == TrackingNetwork }
            val gphotosAddable = GPhotosHook.openSetup != null && accounts.none { it.network == GPhotosNetwork }
            if (unused.isNotEmpty() || bitchatAddable || localsendAddable || kdeAddable || trackingAddable || gphotosAddable) {
                Spacer(Modifier.height(16.dp))
                Text("Add a network", style = MaterialTheme.typography.titleMedium)
                Card(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
                    Column {
                        for (net in unused) AddNetworkRow(net, onClick = { add(net) })
                        if (bitchatAddable) AddNetworkRow(
                            NetworkInfo(id = "bitchat", displayName = "Bitchat (nearby mesh)", running = true),
                            onClick = { addingBitchat = true },
                        )
                        if (localsendAddable) AddNetworkRow(
                            NetworkInfo(id = "localsend", displayName = "LocalSend (nearby sharing)", running = true),
                            onClick = { addingLocalSend = true },
                        )
                        if (kdeAddable) AddNetworkRow(
                            NetworkInfo(id = "kdeconnect", displayName = "KDE Connect (your computers)", running = true),
                            onClick = { addingKdeConnect = true },
                        )
                        if (gphotosAddable) AddNetworkRow(
                            NetworkInfo(id = GPhotosNetwork, displayName = "Google Photos (Takeout exports)", running = true),
                            onClick = { addingGPhotos = true },
                        )
                        if (trackingAddable) AddNetworkRow(
                            NetworkInfo(id = TrackingNetwork, displayName = "Tracking (deliveries and flights)", running = true),
                            onClick = {
                                scope.launch {
                                    try { api.trackingSet(enabled = true); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                                }
                            },
                        )
                    }
                }
            }
        }
    }
    adding?.let { net ->
        SignInSheet(net, hasAccount = accounts.any { it.network == net.id }, onDismiss = { adding = null }, onPick = { flow ->
            adding = null
            onLogin(net.id, flow)
        })
    }
    if (addingBitchat) BitchatSetupSheet(api, onDismiss = { addingBitchat = false }, onAdded = { addingBitchat = false })
    if (addingLocalSend) LocalSendSetupSheet(api, onDismiss = { addingLocalSend = false }, onAdded = { addingLocalSend = false })
    if (addingGPhotos) GPhotosWizard(api, onDismiss = { addingGPhotos = false })
    if (addingKdeConnect) KdeConnectSetupSheet(api, onDismiss = { addingKdeConnect = false }, onAdded = { addingKdeConnect = false })
}

/** The inline fix for an account's problem: a short label and what it does. */
private class AccountFix(val label: String, val run: () -> Unit)

/** One network with its accounts and a small "Add account" row. */
@Composable
private fun NetworkCard(
    net: NetworkInfo,
    accounts: List<Account>,
    onAccount: (String) -> Unit,
    onSettings: (() -> Unit)?,
    onAdd: (() -> Unit)?,
    onLogs: () -> Unit,
    fixFor: (Account) -> AccountFix?,
    /** Anything the card offers after its accounts, such as the call history's prompt. */
    extra: @Composable () -> Unit = {},
) {
    Card(Modifier.fillMaxWidth().padding(vertical = 6.dp)) {
        Column(Modifier.padding(vertical = 4.dp)) {
            Row(
                Modifier.fillMaxWidth().then(if (onSettings != null) Modifier.clickable(onClick = onSettings) else Modifier)
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                NetworkIcon(net.id, 30)
                Spacer(Modifier.width(12.dp))
                Text(net.displayName.ifBlank { networkLabel(net.id) }, style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                if (onSettings != null) Text("Settings", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary)
            }
            if (net.startError.isNotBlank()) {
                IssueRow("Failed to start: ${net.startError}", AccountFix("View logs", onLogs))
            }
            for (acc in accounts) AccountRow(acc, fixFor(acc), onClick = { onAccount(acc.id) })
            extra()
            if (onAdd != null) {
                Row(Modifier.padding(start = 6.dp, top = 2.dp, bottom = 4.dp).clip(RoundedCornerShape(8.dp)).clickable(onClick = onAdd)
                    .padding(horizontal = 6.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Glyphs.Add, contentDescription = null, modifier = Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurface)
                    Spacer(Modifier.width(6.dp))
                    Text("Add account", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurface)
                }
            }
        }
    }
}

/** A short warning line with its fix, for a network that failed to start. */
@Composable
private fun IssueRow(text: String, fix: AccountFix?) {
    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 2.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(text, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
        if (fix != null) FixButton(fix)
    }
}

@Composable
private fun FixButton(fix: AccountFix) {
    OutlinedButton(onClick = fix.run, contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
        modifier = Modifier.height(32.dp).padding(start = 8.dp)) {
        Text(fix.label, style = MaterialTheme.typography.labelMedium)
    }
}

@Composable
private fun AddNetworkRow(net: NetworkInfo, onClick: () -> Unit) {
    val status = when {
        net.needsConfig == "telegram_api_keys" -> "Needs your app keys first"
        net.startError.isNotBlank() -> "Failed to start"
        !net.running -> "Starting…"
        else -> ""
    }
    Row(Modifier.fillMaxWidth().clickable(enabled = net.running || net.needsConfig.isNotBlank(), onClick = onClick)
        .padding(horizontal = 12.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
        NetworkIcon(net.id, 18)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(net.displayName.ifBlank { networkLabel(net.id) })
            if (status.isNotBlank()) Text(status, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Icon(Glyphs.Add, contentDescription = "Add", modifier = Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** The name an account goes by: the user's label, else the network's account name. */
fun accountDisplayName(acc: Account): String =
    acc.prefs.label.ifBlank { acc.remoteName.ifBlank { acc.id.substringAfter(':') } }

@Composable
private fun AccountRow(acc: Account, fix: AccountFix?, onClick: () -> Unit) {
    val health = healthOf(acc.state)
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Spacer(Modifier.size(12.dp).clip(CircleShape).background(health.color))
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(accountDisplayName(acc), fontWeight = FontWeight.Medium)
            if (acc.network == "gmessages" && acc.prefs.label.isBlank() && acc.remoteName.isNotBlank()) {
                Text("SMS/RCS, paired via ${acc.remoteName}", style = MaterialTheme.typography.bodySmall)
            }
            val since = if (acc.updatedTs > 0) " · " + friendlyTime(acc.updatedTs, MinuteClock.now) else ""
            // An address book shows when it last synced and how much (contacts.md), not "Connected since".
            val synced = acc.kind == "contacts" && health.level == HealthLevel.Good && acc.stateMessage.isNotBlank()
            Text(if (synced) acc.stateMessage + since else health.label + since,
                style = MaterialTheme.typography.bodySmall, color = health.color)
            if (health.level == HealthLevel.Bad) {
                val detail = listOf(acc.stateMessage, acc.stateError).filter { it.isNotBlank() }.distinct().joinToString(" · ")
                if (detail.isNotBlank()) Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
            }
            if (acc.prefs.muted) Text("Notifications muted", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (fix != null) FixButton(fix)
    }
}

/**
 * A network's sign-in methods (login-and-health.md "Sign-in methods"): the recommended one first,
 * marked, with its reason, and the network's warnings.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SignInSheet(net: NetworkInfo, hasAccount: Boolean, onDismiss: () -> Unit, onPick: (LoginFlow) -> Unit) {
    // Telegram's bot-token and manual-session flows are not personal-account logins.
    val flows = net.flows.filterNot { net.id == "telegram" && it.id in setOf("bot", "manual") }
        .sortedByDescending { it.recommended }
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 24.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                NetworkIcon(net.id, 20)
                Spacer(Modifier.width(10.dp))
                Text("Add ${net.displayName} account", style = MaterialTheme.typography.titleMedium)
            }
            Spacer(Modifier.height(8.dp))
            if (hasAccount) Text(
                "Use this for a different ${net.displayName} account. Logging in the same account again replaces this " +
                    "device's link to it and keeps its chats.",
                style = MaterialTheme.typography.bodySmall,
            )
            if (net.id == "whatsapp" || net.id == "messenger" || net.id == "instagram") Text(
                "Each login is a new linked session. Add Meta accounts one at a time, days apart.",
                style = MaterialTheme.typography.bodySmall,
            )
            if (net.id == "gmessages") Text(
                "Pairing Google Messages may end another active web session (for example Beeper's). " +
                    "Only pair after you decided where Google Messages should run.",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error,
            )
            if (net.id == "googlechat") Text(
                GoogleChatAccountWarning, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error,
            )
            if (net.id == "signal") Text(
                "most links as one of your Signal devices, like Signal Desktop; Signal stays on your phone. " +
                    "On your phone, open Signal → Settings → Linked devices → Link a new device, and scan the code. " +
                    "Signal allows up to 5 linked devices.",
                style = MaterialTheme.typography.bodySmall,
            )
            if (!net.running) Text("${net.displayName} is still starting.", style = MaterialTheme.typography.bodySmall)
            for (flow in flows) {
                Card(Modifier.fillMaxWidth().padding(top = 8.dp).clickable(enabled = net.running) { onPick(flow) }) {
                    Column(Modifier.padding(12.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(flow.name, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                            if (flow.recommended) Text("Recommended", style = MaterialTheme.typography.labelMedium,
                                color = MaterialTheme.colorScheme.primary)
                        }
                        if (flow.recommended && flow.reason.isNotBlank()) Text(flow.reason, style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.primary)
                        if (flow.description.isNotBlank()) Text(flow.description, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }
    }
}

/**
 * An account's title and subtitle. Google Messages carries SMS and RCS; the Google account it is
 * paired through is only a subtitle, so it does not read as an email account.
 */
fun accountTitle(acc: Account): Pair<String, String> {
    val name = acc.remoteName.ifBlank { acc.id.substringAfter(':') }
    return when (acc.network) {
        "gmessages" -> "Google Messages (SMS/RCS)" to if (name.isNotBlank()) "paired via $name" else ""
        else -> "${networkLabel(acc.network)} · $name" to ""
    }
}

enum class HealthLevel { Good, Busy, Bad, Unknown }

/** A health badge: its colour, its words, and whether logging in again is the fix. */
data class Health(val level: HealthLevel, val label: String, val relogin: Boolean = false) {
    val color: Color
        get() = when (level) {
            HealthLevel.Good -> Color(0xFF2E9E5B)
            HealthLevel.Busy -> Color(0xFFE0A100)
            HealthLevel.Bad -> Color(0xFFD03A2F)
            HealthLevel.Unknown -> Color(0xFF888888)
        }
}

/** Maps a bridgev2 BridgeState (or a native source's state) to its badge (login-and-health.md). */
fun healthOf(state: String): Health = when (state) {
    "CONNECTED", "RUNNING" -> Health(HealthLevel.Good, "Connected")
    "BACKFILLING" -> Health(HealthLevel.Good, "Connected, syncing history")
    "CONNECTING", "STARTING", "" -> Health(HealthLevel.Busy, "Connecting")
    "TRANSIENT_DISCONNECT" -> Health(HealthLevel.Busy, "Reconnecting")
    "BRIDGE_UNREACHABLE" -> Health(HealthLevel.Busy, "Waiting for the network")
    // An IRC connection closed while most is not open (irc.md "Battery and connection").
    "PAUSED" -> Health(HealthLevel.Unknown, "Paused while most is closed")
    "BAD_CREDENTIALS" -> Health(HealthLevel.Bad, "Logged out by the network", relogin = true)
    // A working account whose sign-in lacks new permissions (github.md "New permissions").
    "NEEDS_REAUTH" -> Health(HealthLevel.Bad, "Needs new permissions", relogin = true)
    "LOGGED_OUT" -> Health(HealthLevel.Bad, "Logged out", relogin = true)
    "UNCONFIGURED" -> Health(HealthLevel.Bad, "Not set up")
    "UNKNOWN_ERROR" -> Health(HealthLevel.Bad, "Error")
    "CONTACTS_OFF" -> Health(HealthLevel.Bad, "Contacts access off")
    "ACCESS_OFF" -> Health(HealthLevel.Bad, "Access off")
    else -> Health(HealthLevel.Unknown, state.lowercase().replace('_', ' ').replaceFirstChar { it.uppercase() })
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
        TopAppBar(title = { Text("Set up Telegram") }, navigationIcon = { BackIconButton(onDone) })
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
