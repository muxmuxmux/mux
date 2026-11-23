package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/** The channel view: one conversation, like a normal chat app, with a text composer (views.md). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChannelScreen(api: Api, conversationId: Long, title: String, onBack: () -> Unit, onOpenProfile: (Long) -> Unit = {}, onOpenGroup: (Long) -> Unit = {}) {
    var conv by remember { mutableStateOf<Conversation?>(null) }
    var items by remember { mutableStateOf<List<Item>>(emptyList()) }
    var hasOlder by remember { mutableStateOf(true) }
    var loadingOlder by remember { mutableStateOf(false) }
    var draft by rememberDraft(api, conversationId = conversationId)
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()

    DisposableEffect(conversationId) {
        UiState.visibleConversationId = conversationId
        onDispose { if (UiState.visibleConversationId == conversationId) UiState.visibleConversationId = null }
    }

    suspend fun reloadLatest() {
        // Refresh the newest page and keep older pages already loaded.
        val latest = api.items(conversationId, limit = 50)
        val oldestLatest = latest.firstOrNull()?.ts ?: Long.MAX_VALUE
        val older = items.filter { it.ts < oldestLatest && latest.none { l -> l.id == it.id } }
        items = older + latest
    }

    LaunchedEffect(conversationId) {
        val dirty = Channel<Unit>(CONFLATED)
        launch {
            api.client.events.collect { evt ->
                when (evt.type()) {
                    "item.added", "item.changed" -> if (evt.long("conversation_id") == conversationId) dirty.trySend(Unit)
                    "conversation.changed" ->
                        if ((evt["conversation"] as? kotlinx.serialization.json.JsonObject)?.long("id") == conversationId) dirty.trySend(Unit)
                }
            }
        }
        dirty.trySend(Unit)
        var markedRead = false
        dirty.receiveAsFlow().collect {
            try {
                conv = api.conversation(conversationId)
                reloadLatest()
                if (!markedRead || (conv?.unreadCount ?: 0) > 0) {
                    markedRead = true
                    api.markRead(conversationId)
                }
            } catch (e: Exception) { e.rethrowCancellation();
                error = e.message
            }
            delay(300)
        }
    }

    // Load older items when the user scrolls to the top (the end of the reversed list).
    LaunchedEffect(listState) {
        snapshotFlow { listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (hasOlder && !loadingOlder && items.isNotEmpty() && last >= items.size - 5) {
                loadingOlder = true
                try {
                    val older = api.items(conversationId, beforeTs = items.first().ts, limit = 50)
                    if (older.isEmpty()) hasOlder = false else items = older.filter { o -> items.none { it.id == o.id } } + items
                } catch (e: Exception) { e.rethrowCancellation();
                    error = e.message
                }
                loadingOlder = false
            }
        }
    }

    Scaffold(topBar = {
        TopAppBar(
            title = {
                // In a 1:1, the header opens the other person's contact profile (views.md).
                val dmPerson = conv?.takeIf { it.kind == "dm" }?.threadPersonId
                val isGroup = conv?.kind == "group" && conv?.threadKind == "group"
                Column(when {
                    dmPerson != null -> Modifier.clickable { onOpenProfile(dmPerson) }
                    isGroup -> Modifier.clickable { onOpenGroup(conversationId) }
                    else -> Modifier
                }) {
                    val market = conv?.takeIf { it.threadKind == "marketplace" }?.let { marketplaceParts(it.title) }
                    Text(market?.listing ?: conv?.title?.ifBlank { null } ?: title.ifBlank { "Chat" }, maxLines = 1)
                    if (market != null) MarketplaceLabel(market.party)
                    conv?.let {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            NetworkGlyph(it.network, 12)
                            Text(" " + networkLabel(it.network), style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
            },
            navigationIcon = { TextButton(onClick = onBack) { Text("Back") } },
            actions = {
                ThreadPinButton(api, conversationId)
                if (conv?.kind != "email_thread") ThreadMenuButton(api, conversationId = conversationId)
                EmailThreadMenu(api, conv, onBack)
            },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            LazyColumn(
                state = listState, reverseLayout = true,
                modifier = Modifier.weight(1f).fillMaxWidth().padding(horizontal = 8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                items(items.asReversed(), key = { it.id }) { item ->
                    if (item.kind == "email") EmailBubble(api, item, conv?.title.orEmpty(), onLeave = onBack)
                    else Bubble(api, item, showSender = conv?.kind != "dm", onSender = { ident ->
                        scope.launch { try { onOpenProfile(api.personOfIdentity(ident)) } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
                    })
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            Row(Modifier.fillMaxWidth().padding(8.dp), verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(
                    value = draft, onValueChange = { draft = it }, modifier = Modifier.weight(1f),
                    placeholder = { Text("Message") }, maxLines = 5,
                )
                Spacer(Modifier.width(8.dp))
                Button(enabled = draft.isNotBlank(), onClick = {
                    val text = draft.trim()
                    draft = ""
                    scope.launch {
                        try {
                            api.send(conversationId, text)
                            error = null
                            reloadLatest()
                            listState.scrollToItem(0)
                        } catch (e: Exception) { e.rethrowCancellation();
                            error = e.message
                            draft = text
                        }
                    }
                }) { Text("Send") }
            }
        }
    }
}

@Composable
private fun Bubble(api: Api, item: Item, showSender: Boolean, onSender: (Long) -> Unit = {}) {
    val mine = item.fromMe
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        Column(
            Modifier.sizeIn(maxWidth = 320.dp).clip(RoundedCornerShape(14.dp))
                .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                .padding(horizontal = 10.dp, vertical = 6.dp),
        ) {
            if (showSender && !mine && item.senderName.isNotBlank()) {
                val sender = item.senderIdentityId
                Text(item.senderName, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = if (sender != null) Modifier.clickable { onSender(sender) } else Modifier)
            }
            if (item.blobRef.isNotBlank() && !item.redacted) {
                val image by produceState<ImageBitmap?>(null, item.blobRef) {
                    value = api.mediaPath("mxc://most.local/${item.blobRef}")?.let { loadImageFile(it, 720) }
                }
                image?.let { Image(it, contentDescription = item.summary, modifier = Modifier.sizeIn(maxWidth = 300.dp, maxHeight = 360.dp).clip(RoundedCornerShape(8.dp))) }
            }
            when {
                item.redacted -> Text("Message deleted", fontStyle = FontStyle.Italic)
                item.summary.isNotBlank() -> Text(item.summary)
                else -> Text("(unsupported message)", fontStyle = FontStyle.Italic)
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                val meta = buildString {
                    append(formatTime(item.ts, withTime = true))
                    if (item.edited) append(" · edited")
                    if (mine) when (item.sendStatus) {
                        "pending" -> append(" · sending")
                        "retrying" -> append(" · retrying")
                        "failed" -> append(" · failed")
                        "sent" -> append(" · sent")
                    }
                }
                Text(meta, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (item.sendStatus == "failed" && item.sendError.isNotBlank()) {
                Text(item.sendError, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error)
            }
        }
        if (item.reactions.isNotEmpty()) {
            Text(item.reactions.joinToString("  ") { if (it.count > 1) "${it.key} ${it.count}" else it.key },
                style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(horizontal = 8.dp))
        }
    }
}
