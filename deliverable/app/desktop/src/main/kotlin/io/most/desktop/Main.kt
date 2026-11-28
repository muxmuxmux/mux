package io.most.desktop

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.*
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.*
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.*
import java.nio.file.Files
import java.nio.file.Path
import java.util.prefs.Preferences

fun main(args: Array<String>) {
    val syntheticSocket = args.firstOrNull()?.takeIf { it.startsWith("/private/tmp/mux-test.") }
    require(args.isEmpty() || (args.size == 1 && syntheticSocket != null))
    val uid = ProcessBuilder("/usr/bin/id", "-u").start().inputReader().use { it.readText().trim() }
    val client = HostClient(Path.of(syntheticSocket ?: "/private/tmp/io.most.desktop-$uid/core.sock"))
    val prefs = Preferences.userNodeForPackage(HostClient::class.java).takeIf { syntheticSocket == null }
    val launcher = System.getProperty("jpackage.app-path")?.let { Path.of(it) }
    val executable = System.getenv("MUX_HOST_EXECUTABLE")?.let { Path.of(it) }
        ?: launcher?.resolveSibling("mux-host")
    application {
        val state = rememberWindowState(
            width = (prefs?.getInt("width", 1160) ?: 1160).coerceIn(760, 2400).dp,
            height = (prefs?.getInt("height", 760) ?: 760).coerceIn(520, 1800).dp,
        )
        Window(onCloseRequest = ::exitApplication, title = "mux", state = state) {
            window.minimumSize = java.awt.Dimension(760, 520)
            LaunchedEffect(state.size) {
                delay(250)
                if (state.placement == WindowPlacement.Floating) {
                    prefs?.putInt("width", state.size.width.value.toInt())
                    prefs?.putInt("height", state.size.height.value.toInt())
                }
            }
            MaterialTheme { Inbox(client, executable, prefs) }
        }
    }
}

private enum class HubFilter(val title: String) { Inbox("Inbox"), Unread("Unread"), Drafts("Drafts") }

internal fun JsonObject.accountName() =
    this["prefs"].obj().string("label").ifBlank { string("remote_name").ifBlank { string("network") } }

private fun JsonObject.title() = string("title").ifBlank { "Conversation" }
private fun JsonObject.conversations() =
    (this["conversation_ids"] as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.longOrNull }.orEmpty()

@Composable
private fun FrameWindowScope.Inbox(client: HostClient, executable: Path?, prefs: Preferences?) {
    val scope = rememberCoroutineScope()
    val searchFocus = remember { FocusRequester() }
    val listFocus = remember { FocusRequester() }
    val updates = remember { Channel<Unit>(Channel.CONFLATED) }
    var connected by remember { mutableStateOf(false) }
    var generation by remember { mutableIntStateOf(0) }
    var error by remember { mutableStateOf("") }
    var paused by remember { mutableStateOf(false) }
    var background by remember { mutableStateOf(false) }
    var account by remember { mutableStateOf(prefs?.get("account", "").orEmpty()) }
    var accounts by remember { mutableStateOf(emptyList<JsonObject>()) }
    var threads by remember { mutableStateOf(emptyList<JsonObject>()) }
    var filter by remember { mutableStateOf(HubFilter.Inbox) }
    var query by remember { mutableStateOf("") }
    var selected by remember(account) { mutableStateOf<JsonObject?>(null) }
    var cursor by remember(account, filter, query) { mutableIntStateOf(0) }
    var showAccounts by remember { mutableStateOf(false) }
    var showCompose by remember { mutableStateOf(false) }
    val senders = accounts.filter {
        it.string("network") == "imap" && it.flag("outgoing_smtp") && (account.isBlank() || it.string("id") == account)
    }
    var showSidebar by remember { mutableStateOf(true) }
    var narrowSidebar by remember { mutableStateOf(false) }
    val listState = rememberLazyListState()

    fun refresh() { updates.trySend(Unit) }
    fun hostAction(method: String, after: () -> Unit = {}) {
        scope.launch {
            try {
                client.call(method)
                after()
                refresh()
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                error = e.message.orEmpty()
            }
        }
    }

    LaunchedEffect(paused) {
        if (paused) return@LaunchedEffect
        var host: Process? = null
        var tried = false
        while (true) {
            try {
                client.events(
                    onConnected = { updates.trySend(Unit) },
                    onEvent = { if (it.string("type") != "desktop.heartbeat") updates.trySend(Unit) },
                )
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                connected = false
                if (!tried && executable != null && Files.isExecutable(executable)) {
                    tried = true
                    host = runCatching { ProcessBuilder(executable.toString()).start() }.getOrNull()
                }
                val stopReason = if (host?.isAlive == false) {
                    "Check Login Items and unlock the login Keychain, then retry."
                } else "Waiting for the Mac sync service…"
                error = stopReason
                delay(1_000)
            }
        }
    }
    LaunchedEffect(Unit) {
        for (signal in updates) {
            try {
                client.call("desktop.ping")
                connected = true
                error = ""
                generation++
                delay(300)
            } catch (e: Exception) {
                if (e is CancellationException) throw e
                connected = false
            }
        }
    }
    LaunchedEffect(connected, generation) {
        if (!connected) return@LaunchedEffect
        try {
            accounts = client.call("accounts.list").rows().filter { it.string("network") in setOf("imap", "telegram") }
            if (account.isNotEmpty() && accounts.none { it.string("id") == account }) account = ""
            background = (client.call("desktop.background.status") as? JsonPrimitive)?.booleanOrNull == true
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            error = e.message.orEmpty()
        }
    }
    LaunchedEffect(connected, generation, account, filter, query) {
        if (!connected) return@LaunchedEffect
        try {
            if (query.isNotBlank()) delay(200)
            val inScope = client.call("hub.threads", buildJsonObject {
                if (account.isNotBlank()) putJsonArray("account_ids") { add(account) }
                putJsonArray("networks") { add("imap"); add("telegram") }
                put("unread_only", filter == HubFilter.Unread)
                put("has_draft", filter == HubFilter.Drafts)
                put("limit", 500)
            }).rows()
            threads = if (query.isBlank()) inScope else {
                val result = client.call("search.query", buildJsonObject {
                    put("query", query.trim())
                    put("scope", "hub")
                    put("limit", 200)
                    putJsonObject("rail") {
                        putJsonArray("networks") { add("imap"); add("telegram") }
                        if (account.isNotBlank()) putJsonArray("account_ids") { add(account) }
                    }
                }).obj()
                val matchingThreads = result["results"].rows().flatMap {
                    listOf(it["chat"].obj().string("thread_id"), it["person_thread"].obj().string("thread_id"))
                }.filter { it.isNotBlank() }.toSet()
                val matchingConversations = result["messages"].rows()
                    .map { it["item"].obj().number("conversation_id") }.toSet()
                inScope.filter { row ->
                    row.string("thread_id") in matchingThreads ||
                        row.title().contains(query.trim(), ignoreCase = true) ||
                        row.conversations().any { it in matchingConversations }
                }
            }
        } catch (e: Exception) {
            if (e is CancellationException) throw e
            error = e.message.orEmpty()
        }
    }

    MenuBar {
        Menu("File") {
            Item("New Email", shortcut = KeyShortcut(Key.N, meta = true), enabled = connected && senders.isNotEmpty()) {
                showCompose = true
            }
            Item("Close Window", shortcut = KeyShortcut(Key.W, meta = true)) {
                window.dispatchEvent(java.awt.event.WindowEvent(window, java.awt.event.WindowEvent.WINDOW_CLOSING))
            }
        }
        Menu("View") {
            Item("Search Inbox", shortcut = KeyShortcut(Key.F, meta = true)) { searchFocus.requestFocus() }
            Item("Toggle Accounts Sidebar") { showSidebar = !showSidebar }
        }
        Menu("Accounts") {
            Item("Link Account", enabled = connected) { showAccounts = true }
            Item("Allow Notifications", enabled = connected) { hostAction("desktop.notifications") }
            Item(if (background) "Disable Launch at Login" else "Enable Launch at Login", enabled = connected) {
                hostAction(if (background) "desktop.background.disable" else "desktop.background.enable")
            }
            Item(if (paused) "Resume Sync" else "Pause Sync", enabled = connected || paused) {
                if (paused) paused = false else hostAction("desktop.stop") {
                    paused = true
                    connected = false
                }
            }
            Item("Retry Connection", enabled = !connected && !paused) {
                if (executable != null) runCatching { ProcessBuilder(executable.toString()).start() }
                refresh()
            }
        }
    }

    Column(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.surface)) {
        Row(Modifier.fillMaxWidth().padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
            TextButton({
                showSidebar = true
                narrowSidebar = !narrowSidebar
            }) { Text("Accounts") }
            OutlinedTextField(
                query, { query = it }, Modifier.weight(1f).focusRequester(searchFocus),
                placeholder = { Text("Search this inbox") }, singleLine = true,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { listFocus.requestFocus() }),
            )
            Spacer(Modifier.width(16.dp))
            Text(if (paused) "Sync paused" else if (connected) "Sync service connected" else "Sync unavailable")
        }
        if (error.isNotBlank() && !paused) {
            Text(error, Modifier.padding(horizontal = 16.dp, vertical = 8.dp), color = MaterialTheme.colorScheme.error)
        }
        HorizontalDivider()
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val wide = maxWidth >= 910.dp
            val sidebarVisible = showSidebar && (wide || narrowSidebar)
            Row(Modifier.fillMaxSize()) {
                if (sidebarVisible) {
                    Column(Modifier.width(195.dp).fillMaxHeight().padding(12.dp)) {
                        Text("Accounts", style = MaterialTheme.typography.titleMedium)
                        ScopeRow("All accounts", account.isBlank()) {
                            account = ""
                            narrowSidebar = false
                            prefs?.put("account", "")
                        }
                        accounts.forEach { row ->
                            val id = row.string("id")
                            ScopeRow(row.accountName(), account == id, row.string("state")) {
                                account = id
                                narrowSidebar = false
                                prefs?.put("account", id)
                            }
                        }
                        TextButton({ showAccounts = true }, enabled = connected) { Text("Link account…") }
                    }
                    VerticalDivider()
                }
                Column(Modifier.width(if (wide) 315.dp else 250.dp).fillMaxHeight()) {
                    Row(Modifier.padding(8.dp), horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                        HubFilter.entries.forEach { value ->
                            FilterChip(filter == value, { filter = value }, { Text(value.title) })
                        }
                    }
                    if (threads.isEmpty()) Text(
                        if (query.isBlank()) "No conversations" else "No matching conversations",
                        Modifier.padding(16.dp), color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                    LazyColumn(
                        Modifier.fillMaxSize().focusRequester(listFocus).onPreviewKeyEvent { key ->
                            if (key.type != KeyEventType.KeyDown || threads.isEmpty()) return@onPreviewKeyEvent false
                            when (key.key) {
                                Key.DirectionUp, Key.DirectionDown -> {
                                    cursor = (cursor + if (key.key == Key.DirectionUp) -1 else 1)
                                        .coerceIn(0, threads.lastIndex)
                                    scope.launch { listState.animateScrollToItem(cursor) }
                                    true
                                }
                                Key.Enter -> {
                                    selected = threads.getOrNull(cursor)
                                    true
                                }
                                Key.Escape -> {
                                    query = ""
                                    searchFocus.requestFocus()
                                    true
                                }
                                else -> false
                            }
                        }.focusable(),
                        state = listState,
                    ) {
                        items(threads.size) { index ->
                            val row = threads[index]
                            val active = selected?.string("thread_id") == row.string("thread_id")
                            ListItem(
                                headlineContent = { Text(row.title(), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                                supportingContent = { Text(row.string("preview"), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                                trailingContent = {
                                    val unread = row.number("unread_count")
                                    if (unread > 0) Text(unread.toString())
                                },
                                colors = ListItemDefaults.colors(
                                    containerColor = if (active || index == cursor)
                                        MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surface,
                                ),
                                modifier = Modifier.clickable {
                                    cursor = index
                                    selected = row
                                    narrowSidebar = false
                                    listFocus.requestFocus()
                                },
                            )
                        }
                    }
                }
                VerticalDivider()
                val row = selected
                if (row == null) {
                    Box(Modifier.weight(1f).fillMaxHeight(), contentAlignment = Alignment.Center) {
                        Text("Select a conversation")
                    }
                } else key(row.string("thread_id"), account) {
                    ThreadPane(
                        client, row, account, accounts, generation, connected,
                        Modifier.weight(1f).fillMaxHeight(), ::refresh,
                    )
                }
            }
        }
    }
    if (showAccounts) LinkAccountDialog(client, onClose = { showAccounts = false; refresh() })
    if (showCompose) ComposeMailDialog(client, senders, connected, onClose = { showCompose = false; refresh() })
}

@Composable
private fun ScopeRow(title: String, selected: Boolean, detail: String = "", action: () -> Unit) {
    ListItem(
        headlineContent = { Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis) },
        supportingContent = if (detail.isNotBlank()) ({ Text(detail.replace('_', ' ')) }) else null,
        colors = ListItemDefaults.colors(containerColor = if (selected) MaterialTheme.colorScheme.secondaryContainer
            else MaterialTheme.colorScheme.surface),
        modifier = Modifier.clickable(onClick = action),
    )
}
