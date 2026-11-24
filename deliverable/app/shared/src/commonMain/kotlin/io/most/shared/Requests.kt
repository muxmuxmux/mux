package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Requests (requests.md): message requests, friend requests and invitations, grouped by network,
// with the actions the core allows for each.

/** One row of the Requests view, as the core's requests.list gives it. */
@Serializable
data class RequestRow(
    val id: String,
    val kind: String = "",
    val network: String = "",
    val accountId: String = "",
    val conversationId: Long = 0,
    val name: String = "",
    val handle: String = "",
    val avatar: String = "",
    val context: String = "",
    val preview: String = "",
    val ts: Long = 0,
    /** The Accept and Decline buttons' labels; empty when most does not offer them. */
    val accept: String = "",
    val decline: String = "",
    val openUrl: String = "",
    val openChat: Boolean = false,
    val dismiss: Boolean = false,
)

@Serializable
data class RequestList(
    val requests: List<RequestRow> = emptyList(),
    val notInContacts: List<RequestRow> = emptyList(),
    val count: Int = 0,
    val notify: Boolean = true,
)

suspend fun Api.requests(): RequestList = client.request("requests.list")

suspend fun Api.answerRequest(id: String, accept: Boolean) {
    client.call(if (accept) "requests.accept" else "requests.decline", buildJsonObject { put("id", id) })
}

suspend fun Api.dismissRequest(id: String) {
    client.call("requests.dismiss", buildJsonObject { put("id", id) })
}

suspend fun Api.refreshRequests() {
    client.call("requests.refresh")
}

suspend fun Api.setRequestsNotify(on: Boolean) {
    client.call("requests.set_notify", buildJsonObject { put("on", on) })
}

/** The events after which Requests reads its list again. */
val RequestEvents = setOf("requests.changed", "request.new", "conversation.changed", "conversation.deleted", "core.ready", "account.changed")

/** The networks in the rail's order, then the rest alphabetically (views.md "Channel rail"). */
private val requestNetworkOrder = listOf("whatsapp", "messenger", "instagram", "telegram", "gmessages", "signal")

/** Groups rows by network in the rail's order; within a network, newest first. */
fun groupRequests(rows: List<RequestRow>): List<Pair<String, List<RequestRow>>> =
    rows.groupBy { it.network }.entries
        .sortedWith(compareBy({ requestNetworkOrder.indexOf(it.key).let { i -> if (i < 0) requestNetworkOrder.size else i } }, { it.key }))
        .map { (n, list) -> n to list.sortedByDescending { it.ts } }

/** The Requests view (requests.md "Requests view"). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RequestsScreen(api: Api, onBack: () -> Unit, onOpenConversation: (Long, String) -> Unit) {
    var list by remember { mutableStateOf<RequestList?>(null) }
    val errors = remember { mutableStateMapOf<String, String>() }
    val busy = remember { mutableStateMapOf<String, Boolean>() }
    val refresh = remember { Channel<Unit>(CONFLATED) }
    val scope = rememberCoroutineScope()
    val uri = androidx.compose.ui.platform.LocalUriHandler.current
    LaunchedEffect(api) {
        launch { api.client.events.collect { if (it.type() in RequestEvents) refresh.trySend(Unit) } }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            list = runCatching { api.requests() }.getOrElse { list ?: RequestList() }
            delay(400)
        }
    }
    fun act(row: RequestRow, block: suspend () -> Unit) {
        if (busy[row.id] == true) return
        busy[row.id] = true
        errors.remove(row.id)
        scope.launch {
            try {
                block()
            } catch (e: Exception) {
                errors[row.id] = e.message ?: "That did not work"
            }
            busy.remove(row.id)
            refresh.trySend(Unit)
        }
    }
    var menu by remember { mutableStateOf(false) }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Requests") }, navigationIcon = { BackIconButton(onBack) }, actions = {
            IconButton(onClick = { menu = true }) { Icon(Glyphs.More, contentDescription = "More", modifier = Modifier.size(22.dp)) }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                val notify = list?.notify ?: true
                DropdownMenuItem(text = {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("Notify about new requests", modifier = Modifier.weight(1f, fill = false))
                        Spacer(Modifier.width(12.dp))
                        Switch(checked = notify, onCheckedChange = null)
                    }
                }, onClick = {
                    menu = false
                    scope.launch { runCatching { api.setRequestsNotify(!notify) }; refresh.trySend(Unit) }
                })
                DropdownMenuItem(text = { Text("Refresh") }, onClick = {
                    menu = false
                    scope.launch { runCatching { api.refreshRequests() } }
                })
            }
        })
    }) { padding ->
        val l = list
        when {
            l == null -> Text("Loading…", modifier = Modifier.padding(padding).padding(16.dp))
            l.requests.isEmpty() && l.notInContacts.isEmpty() -> Text(
                "No requests. Message requests, friend requests and invitations show here.",
                modifier = Modifier.padding(padding).padding(16.dp))
            else -> LazyColumn(Modifier.padding(padding).fillMaxSize()) {
                for ((network, rows) in groupRequests(l.requests)) {
                    item(key = "h:$network") { RequestHeader(networkLabel(network), network) }
                    items(rows, key = { it.id }) { row ->
                        RequestItem(api, row, busy[row.id] == true, errors[row.id],
                            onAccept = { act(row) { api.answerRequest(row.id, true) } },
                            onDecline = { act(row) { api.answerRequest(row.id, false) } },
                            onOpenApp = { runCatching { uri.openUri(row.openUrl) } },
                            onOpenChat = { onOpenConversation(row.conversationId, row.name) },
                            onDismiss = { act(row) { api.dismissRequest(row.id) } })
                    }
                }
                if (l.notInContacts.isNotEmpty()) {
                    item(key = "h:contacts") { RequestHeader("Not in contacts", null) }
                    items(l.notInContacts, key = { "c:" + it.id }) { row ->
                        RequestItem(api, row, busy[row.id] == true, errors[row.id],
                            onAccept = {}, onDecline = {}, onOpenApp = {},
                            onOpenChat = { onOpenConversation(row.conversationId, row.name) },
                            onDismiss = { act(row) { api.dismissRequest(row.id) } })
                    }
                }
            }
        }
    }
}

@Composable
private fun RequestHeader(title: String, network: String?) {
    Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        if (network != null) {
            NetworkIcon(network, 16)
            Spacer(Modifier.width(8.dp))
        }
        Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
    }
}

@Composable
private fun RequestItem(api: Api, row: RequestRow, busy: Boolean, error: String?, onAccept: () -> Unit, onDecline: () -> Unit,
    onOpenApp: () -> Unit, onOpenChat: () -> Unit, onDismiss: () -> Unit) {
    val title = row.name.ifBlank { "Someone" }
    Column(Modifier.fillMaxWidth().then(if (row.openChat) Modifier.clickable(onClick = onOpenChat) else Modifier)
        .padding(horizontal = 12.dp, vertical = 10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            // Only pictures most already holds; a web address would be a request to the network.
            Avatar(title, row.network, if (row.avatar.startsWith("mxc://")) row.avatar else "", api)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(title, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    if (row.handle.isNotBlank() && row.handle != row.name) {
                        Text("  @" + row.handle, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f, fill = false))
                    }
                    Spacer(Modifier.weight(1f))
                    if (row.ts > 0) FriendlyTime(row.ts, style = MaterialTheme.typography.labelSmall)
                }
                if (row.context.isNotBlank()) {
                    Text(row.context, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (row.preview.isNotBlank()) {
                    Text(row.preview.replace('\n', ' '), maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodyMedium)
                }
            }
        }
        Row(Modifier.padding(start = 56.dp, top = 6.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (row.accept.isNotBlank()) Button(onClick = onAccept, enabled = !busy) { Text(row.accept) }
            if (row.decline.isNotBlank()) OutlinedButton(onClick = onDecline, enabled = !busy) { Text(row.decline) }
            if (row.decline.isBlank() && row.openUrl.isNotBlank()) OutlinedButton(onClick = onOpenApp) { Text("Open in app") }
            if (row.openChat) TextButton(onClick = onOpenChat) { Text("Open chat") }
            if (row.dismiss) TextButton(onClick = onDismiss, enabled = !busy) { Text("Dismiss") }
        }
        if (error != null) {
            Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.padding(start = 56.dp, top = 4.dp))
        }
    }
}
