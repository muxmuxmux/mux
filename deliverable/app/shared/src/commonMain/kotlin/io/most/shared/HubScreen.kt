package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/** The hub list: one row per conversation, sorted by last activity (views.md). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun HubScreen(api: Api, onOpen: (Conversation) -> Unit, onAccounts: () -> Unit) {
    var conversations by remember { mutableStateOf<List<Conversation>?>(null) }
    var accounts by remember { mutableStateOf<List<Account>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    var query by remember { mutableStateOf("") }
    var hits by remember { mutableStateOf<List<SearchHit>>(emptyList()) }

    LaunchedEffect(api) {
        val dirty = Channel<Unit>(CONFLATED)
        launch {
            api.client.events.collect { evt ->
                when (evt.type()) {
                    "item.added", "item.changed", "conversation.changed", "core.ready", "account.changed" -> dirty.trySend(Unit)
                }
            }
        }
        dirty.trySend(Unit)
        dirty.receiveAsFlow().collect {
            try {
                conversations = api.hub()
                accounts = api.accounts()
                error = null
            } catch (e: Exception) {
                error = e.message
            }
            delay(500) // at most two refreshes a second while history is syncing
        }
    }
    LaunchedEffect(query) {
        if (query.isBlank()) {
            hits = emptyList(); return@LaunchedEffect
        }
        delay(250)
        hits = try { api.search(query) } catch (e: Exception) { emptyList() }
    }

    Scaffold(topBar = {
        TopAppBar(title = { Text("most") }, actions = {
            TextButton(onClick = onAccounts) { Text("Accounts") }
        })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            BackgroundHealthCard()
            OutlinedTextField(
                value = query, onValueChange = { query = it }, singleLine = true,
                placeholder = { Text("Search") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
            )
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            val list = conversations
            when {
                query.isNotBlank() -> SearchResults(hits, list.orEmpty(), onOpen)
                list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                list.isEmpty() -> EmptyHub(accounts, onAccounts)
                else -> LazyColumn(Modifier.fillMaxSize()) {
                    items(list, key = { it.id }) { conv ->
                        HubRow(conv, onClick = { onOpen(conv) })
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                }
            }
        }
    }
}

@Composable
private fun EmptyHub(accounts: List<Account>, onAccounts: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        if (accounts.isEmpty()) {
            Text("No accounts yet", style = MaterialTheme.typography.titleMedium)
            Spacer(Modifier.height(8.dp))
            Text("Log in to WhatsApp or Telegram to see your chats here.")
            Spacer(Modifier.height(16.dp))
            TextButton(onClick = onAccounts) { Text("Add an account") }
        } else {
            Text("Waiting for chats to sync…")
        }
    }
}

@Composable
private fun SearchResults(hits: List<SearchHit>, conversations: List<Conversation>, onOpen: (Conversation) -> Unit) {
    val byId = conversations.associateBy { it.id }
    LazyColumn(Modifier.fillMaxSize()) {
        items(hits, key = { "${it.kind}-${it.ref}" }) { hit ->
            val conv = hit.item?.let { byId[it.conversationId] }
            Column(Modifier.fillMaxWidth().clickable(enabled = conv != null) { conv?.let(onOpen) }.padding(12.dp)) {
                Text(conv?.title ?: if (hit.kind == "person") "Person" else "", fontWeight = FontWeight.SemiBold)
                Text(hit.snippet.ifBlank { hit.text }, maxLines = 2, overflow = TextOverflow.Ellipsis)
                hit.item?.let { Text(formatTime(it.ts, withTime = true), style = MaterialTheme.typography.labelSmall) }
            }
            HorizontalDivider(thickness = 0.5.dp)
        }
    }
}

@Composable
fun Avatar(title: String, network: String, size: Int = 44) {
    Box(contentAlignment = Alignment.BottomEnd) {
        Box(
            Modifier.size(size.dp).clip(CircleShape).background(MaterialTheme.colorScheme.secondaryContainer),
            contentAlignment = Alignment.Center,
        ) {
            Text(title.firstOrNull { it.isLetterOrDigit() }?.uppercase() ?: "?", fontSize = (size / 2.4).sp, fontWeight = FontWeight.Bold)
        }
        Box(Modifier.size((size / 3.2).dp).clip(CircleShape).background(networkColor(network)))
    }
}

@Composable
private fun HubRow(conv: Conversation, onClick: () -> Unit) {
    val title = conv.title.ifBlank { "Unnamed chat" }
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Avatar(title, conv.network)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(title, fontWeight = if (conv.unreadCount > 0) FontWeight.Bold else FontWeight.Medium,
                    maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                Text(formatTime(conv.lastActivityTs), style = MaterialTheme.typography.labelSmall)
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                val prefix = when {
                    conv.previewFromMe -> "You: "
                    conv.kind != "dm" && conv.previewSender.isNotBlank() -> "${conv.previewSender.substringBefore(' ')}: "
                    else -> ""
                }
                Text(prefix + conv.preview.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis,
                    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.weight(1f))
                if (conv.muted) Text(" muted", style = MaterialTheme.typography.labelSmall)
                if (conv.unreadCount > 0) {
                    Spacer(Modifier.width(6.dp))
                    Box(Modifier.clip(CircleShape).background(MaterialTheme.colorScheme.primary).padding(horizontal = 7.dp, vertical = 2.dp)) {
                        Text("${conv.unreadCount}", color = Color.White, fontSize = 12.sp)
                    }
                }
            }
            Text(networkLabel(conv.network), style = MaterialTheme.typography.labelSmall, color = networkColor(conv.network))
        }
    }
}
