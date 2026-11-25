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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.IconButton
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.text.style.TextOverflow

/**
 * The Accounts page (login-and-health.md "Accounts page"): one folding row per network with
 * accounts, its accounts under it with their fix inline, and "Add an account" folded at the bottom.
 * A network with a red or amber account opens when the page loads. Sign-in methods open in a
 * sheet, recommended one first.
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
    var importing by remember { mutableStateOf<Account?>(null) }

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
            if (evt.type() in AccountListEvents || evt.type() in setOf("network.changed", TrackingChangedEvent)) load()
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
    // The fix an account's problem offers inline, if any: the one the core names with its attention.
    fun fixFor(acc: Account, net: NetworkInfo?): AccountFix? {
        val fix = acc.attention?.fix ?: return null
        val label = attentionFixLabel(fix) ?: return null
        return when (fix) {
            "contacts" -> PhoneContactsHook.request?.let { r -> AccountFix(label) { r() } }
            "relogin" -> if (net != null && net.flows.isNotEmpty()) AccountFix(label) { adding = net } else null
            "reconnect" -> AccountFix(label) { reconnect(acc) }
            // Google Photos: the browser at Google's sign-in for the stored account (google-photos.md).
            "gphotos_sign_in" -> if (GPhotosHook.openExport != null) AccountFix(label) { gphotosSignInAgain() } else null
            else -> null
        }
    }

    // Which networks the user opened or closed: saved for the next visit, and this visit's taps,
    // which also fold a network with a problem (login-and-health.md "Accounts page").
    var saved by remember { mutableStateOf<Map<String, Boolean>>(emptyMap()) }
    var session by remember { mutableStateOf<Map<String, Boolean>>(emptyMap()) }
    LaunchedEffect(api) {
        saved = try { decodeAccountSections(api.prefs()[AccountSectionsPref]) } catch (e: Exception) { e.rethrowCancellation(); emptyMap() }
    }
    fun toggle(section: NetworkSection) {
        val open = !section.expanded
        session = session + (section.network to open)
        saved = saved + (section.network to open)
        val value = encodeAccountSections(saved)
        scope.launch { try { api.setPref(0, AccountSectionsPref, value) } catch (e: Exception) { e.rethrowCancellation() } }
    }
    var query by remember { mutableStateOf("") }
    var addOpen by remember { mutableStateOf(false) }
    val netById = nets.associateBy { it.id }
    // Google Photos opens its settings page; every other account its account settings.
    fun open(acc: Account) {
        if (acc.network == GPhotosNetwork) AppNavigation.request(NavRequest.Settings(SettingsSection.GooglePhotos.key))
        else onAccount(acc.id)
    }

    val listState = rememberLazyListState()
    importing?.let { owner ->
        val network = fileImportNetwork(owner.network)
        if (network != null) {
            ModalBottomSheet(onDismissRequest = { importing = null }) {
                FileImportPanel(api, owner.id, network, legacy = isLegacyFileImport(owner.network), onDone = { importing = null })
            }
        }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Accounts") }, navigationIcon = { BackIconButton(onBack) },
            actions = {
                IconButton(onClick = {
                    addOpen = true
                    // The Add an account section is the list's last but one item.
                    scope.launch { listState.animateScrollToItem((listState.layoutInfo.totalItemsCount - 2).coerceAtLeast(0)) }
                }) { Icon(Glyphs.Add, contentDescription = "Add an account", modifier = Modifier.size(22.dp)) }
                TextButton(onClick = onLogs) { Text("Logs") }
            })
    }) { padding ->
        val layout = accountsLayout(accounts, saved, query, session)
        LazyColumn(Modifier.padding(padding).fillMaxSize(), state = listState) {
            // The phone's background checks, only those that fail (login-and-health.md "Background checks").
            item(key = "background") { BackgroundIssues() }
            error?.let { e -> item(key = "error") { Text(e, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp)) } }
            if (nets.isEmpty()) item(key = "starting") { Text("Starting networks…", modifier = Modifier.padding(16.dp)) }
            if (accounts.size > AccountsSearchAfter) item(key = "search") {
                OutlinedTextField(query, { query = it }, singleLine = true, placeholder = { Text("Search accounts") },
                    leadingIcon = { Icon(Glyphs.Search, contentDescription = null, modifier = Modifier.size(18.dp)) },
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp))
            }
            // Networks that failed to start, with their logs.
            for (net in nets.filter { it.startError.isNotBlank() }) item(key = "start:${net.id}") {
                IssueRow("${net.displayName.ifBlank { networkLabel(net.id) }} failed to start: ${net.startError}",
                    AccountFix("View logs") { onNetworkLogs(net.id) })
            }
            for (section in layout) {
                item(key = "net:${section.network}") { NetworkRow(section, onClick = { toggle(section) }) }
                if (section.expanded) {
                    items(section.accounts, key = { "acct:${it.id}" }) { acc ->
                        val network = fileImportNetwork(acc.network)
                        if (network != null && isLegacyFileImport(acc.network)) {
                            FileImportRow(api, acc, network) { importing = acc }
                        } else {
                            AccountListRow(acc, fixFor(acc, netById[acc.network]), onClick = { open(acc) })
                            if (network != null) FileImportRow(api, acc, network) { importing = acc }
                        }
                    }
                    // Networks one signs in to can hold another account; the one-account sources cannot.
                    netById[section.network]?.takeIf { it.id != TrackingNetwork }?.let { net ->
                        item(key = "more:${net.id}") { AddAnotherRow(addAnotherLabel(net.id), onClick = { add(net) }) }
                    }
                }
            }
            if (query.isNotBlank() && layout.isEmpty()) item(key = "nomatch") {
                Text("No account matches", modifier = Modifier.padding(16.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            // Networks that can be added, and the phone's own sources to opt in to, collapsed at the bottom.
            item(key = "add") { SectionHeader("Add an account", dot = null, expanded = addOpen, onClick = { addOpen = !addOpen }) }
            if (addOpen) item(key = "add:list") {
                Column {
                    // Only networks without an account; another account is added under its network.
                    val addable = nets.filter { n -> n.id != TrackingNetwork && accounts.none { it.network == n.id } }
                    for (net in addable) AddNetworkRow(net, onClick = { add(net) })
                    if (BitchatHook.requestPermissions != null && accounts.none { it.network == "bitchat" }) AddNetworkRow(
                        NetworkInfo(id = "bitchat", displayName = "Bitchat (nearby mesh)", running = true),
                        onClick = { addingBitchat = true },
                    )
                    // LocalSend, KDE Connect, Google Photos and Tracking have one account at most.
                    if (LocalSendHook.available && accounts.none { it.network == "localsend" }) AddNetworkRow(
                        NetworkInfo(id = "localsend", displayName = "LocalSend (nearby sharing)", running = true),
                        onClick = { addingLocalSend = true },
                    )
                    if (KdeConnectHook.available && accounts.none { it.network == "kdeconnect" }) AddNetworkRow(
                        NetworkInfo(id = "kdeconnect", displayName = "KDE Connect (your computers)", running = true),
                        onClick = { addingKdeConnect = true },
                    )
                    if (GPhotosHook.openSetup != null && accounts.none { it.network == GPhotosNetwork }) AddNetworkRow(
                        NetworkInfo(id = GPhotosNetwork, displayName = "Google Photos (Takeout exports)", running = true),
                        onClick = { addingGPhotos = true },
                    )
                    if (trackingSupported && accounts.none { it.network == TrackingNetwork }) AddNetworkRow(
                        NetworkInfo(id = TrackingNetwork, displayName = "Tracking (deliveries and flights)", running = true),
                        onClick = {
                            scope.launch {
                                try { api.trackingSet(enabled = true); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                            }
                        },
                    )
                    // The phone's call history, Quick Share arrivals and calendar: opt-ins, not sign-ins.
                    val callAccess by CallHistoryHook.access.collectAsState()
                    if (callHistoryPromptShown(callAccess)) CallHistoryPrompt()
                    val arrivalsAccess by ArrivalsHook.access.collectAsState()
                    if (arrivalsPromptShown(arrivalsAccess)) ArrivalsPrompt()
                    PhoneCalendarCard()
                }
            }
            item(key = "bottom") { Spacer(Modifier.height(24.dp)) }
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

/** An indicator's colour: red or amber. */
private fun indicatorColor(level: HealthLevel): Color = Health(level, "").color

/** One network with accounts, folding: its logo, "Gmail · 3", the worst red or amber among them, and a chevron. */
@Composable
private fun NetworkRow(section: NetworkSection, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        NetworkIcon(section.network, 28)
        Spacer(Modifier.width(14.dp))
        Text(section.title, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold,
            maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        section.indicator?.let { Spacer(Modifier.padding(end = 10.dp).size(10.dp).clip(CircleShape).background(indicatorColor(it))) }
        Icon(SettingsGlyphs.Chevron, contentDescription = if (section.expanded) "Collapse" else "Expand",
            modifier = Modifier.size(20.dp).rotate(if (section.expanded) 90f else 0f), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** The last row of an open network: "+ Add another Gmail account". */
@Composable
private fun AddAnotherRow(label: String, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(onClick = onClick).padding(start = 32.dp, end = 16.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Icon(Glyphs.Add, contentDescription = null, modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.primary)
        Spacer(Modifier.width(14.dp))
        Text(label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.primary,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** A section header: a chevron when it folds, its title with the count, and its summary dot. */
@Composable
private fun SectionHeader(title: String, dot: Color?, expanded: Boolean?, onClick: (() -> Unit)?) {
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).then(if (onClick != null) Modifier.clickable(onClick = onClick) else Modifier)
        .padding(horizontal = 16.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
        if (dot != null) Spacer(Modifier.padding(end = 10.dp).size(8.dp).clip(CircleShape).background(dot))
        if (expanded != null) Icon(SettingsGlyphs.Chevron, contentDescription = if (expanded) "Collapse" else "Expand",
            modifier = Modifier.size(20.dp).rotate(if (expanded) 90f else 0f), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** One account in one 56 dp row: its network's logo, its name, its status in a few words (a dot only for red or amber), and a chevron or its fix. */
@Composable
private fun AccountListRow(acc: Account, fix: AccountFix?, onClick: () -> Unit) {
    val health = accountHealth(acc)
    // An address book shows what it last synced (contacts.md), not "Connected".
    val synced = acc.kind == "contacts" && health.level == HealthLevel.Good && acc.stateMessage.isNotBlank()
    val status = buildList {
        add(if (synced) acc.stateMessage else health.label)
        if (acc.prefs.muted) add("muted")
    }.joinToString(" · ")
    val name = when {
        acc.network == "gmessages" && acc.prefs.label.isBlank() -> "Google Messages (SMS/RCS)"
        acc.network == GPhotosNetwork -> "Google Photos"
        else -> accountDisplayName(acc)
    }
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).clickable(onClick = onClick).padding(start = 32.dp, end = 16.dp, top = 6.dp, bottom = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        NetworkIcon(acc.network, 20)
        Spacer(Modifier.width(14.dp))
        Column(Modifier.weight(1f)) {
            Text(name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Row(verticalAlignment = Alignment.CenterVertically) {
                accountIndicator(acc)?.let {
                    Spacer(Modifier.size(8.dp).clip(CircleShape).background(indicatorColor(it)))
                    Spacer(Modifier.width(6.dp))
                }
                Text(status, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    color = if (health.level == HealthLevel.Bad) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (fix != null) FixButton(fix)
        else Icon(SettingsGlyphs.Chevron, contentDescription = null, modifier = Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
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
