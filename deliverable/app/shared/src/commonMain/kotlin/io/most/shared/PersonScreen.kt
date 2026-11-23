package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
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
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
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
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject

/**
 * The person view (views.md): a header with the person's identities and the merge, split, rename
 * and pin actions; the 1:1 / include-groups toggle; the timeline with source badges and inline
 * group rows; and a composer that replies on the channel last used 1:1.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PersonScreen(
    api: Api,
    personId: Long,
    onBack: () -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onAddContacts: (Long) -> Unit,
) {
    var person by remember { mutableStateOf<PersonDetail?>(null) }
    var entries by remember { mutableStateOf<List<TimelineEntry>>(emptyList()) }
    var hasOlder by remember { mutableStateOf(true) }
    var loadingOlder by remember { mutableStateOf(false) }
    var reply by remember { mutableStateOf<ReplyTarget?>(null) }
    var sending by remember { mutableStateOf(false) }
    var draft by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var showHeader by remember { mutableStateOf(true) }
    var renaming by remember { mutableStateOf(false) }
    var splitting by remember { mutableStateOf(false) }
    val splitSel = remember { mutableStateMapOf<Long, Boolean>() }
    var gone by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    val refresh = remember { Channel<Unit>(CONFLATED) }

    suspend fun reload() {
        val p = try { api.person(personId) } catch (e: CoreError) { gone = true; return }
        person = p
        reply = resolveReply(p, reply)
        val latest = api.timeline(personId, limit = 60)
        val oldest = latest.firstOrNull()?.ts ?: Long.MAX_VALUE
        val older = entries.filter { it.ts < oldest && it.type == "item" && latest.none { l -> l.item?.id == it.item?.id } }
        entries = older + latest
        for (c in p.channels) if (c.unreadCount > 0) api.markRead(c.id)
    }

    LaunchedEffect(personId) {
        launch {
            api.client.events.collect { evt ->
                val t = evt.type()
                if (t == "hub.changed" || t == "people.changed") refresh.trySend(Unit)
                if (t == "item.added" || t == "item.changed" || t == "conversation.changed") {
                    val conv = evt.long("conversation_id") ?: (evt["conversation"] as? JsonObject)?.long("id")
                    val p = person
                    if (conv == null || p == null || p.channels.any { it.id == conv }) refresh.trySend(Unit)
                }
            }
        }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            try { reload(); error = null } catch (e: Exception) { error = e.message }
            delay(400)
        }
    }

    LaunchedEffect(listState) {
        snapshotFlow { listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (hasOlder && !loadingOlder && entries.isNotEmpty() && last >= entries.size - 5) {
                loadingOlder = true
                try {
                    val older = api.timeline(personId, beforeTs = entries.first().ts, limit = 60)
                    if (older.isEmpty()) hasOlder = false
                    else entries = older.filter { o -> entries.none { it.item?.id == o.item?.id } } + entries
                } catch (e: Exception) {
                    error = e.message
                }
                loadingOlder = false
            }
        }
    }

    fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block(); error = null; refresh.trySend(Unit) } catch (e: Exception) { error = e.message }
        }
    }

    if (gone) {
        // The person was merged into another one or no longer exists.
        LaunchedEffect(Unit) { onBack() }
        return
    }

    val p = person
    Scaffold(topBar = {
        TopAppBar(
            title = {
                Row(Modifier.clickable { showHeader = !showHeader }, verticalAlignment = Alignment.CenterVertically) {
                    if (p != null) Avatar(p.displayName, p.networks.firstOrNull { !it.endsWith("contacts") } ?: "", p.avatar, api, size = 34)
                    Spacer(Modifier.width(8.dp))
                    Column {
                        Text(p?.displayName?.ifBlank { null } ?: "Person", maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (p != null) NetworkBadges(p.networks)
                    }
                }
            },
            navigationIcon = { TextButton(onClick = onBack) { Text("Back") } },
            actions = {
                if (p != null) {
                    TextButton(onClick = { act { if (p.pinned) api.unpin(p.threadId) else api.pin(p.threadId) } }) {
                        Text(if (p.pinned) "Unpin" else "Pin")
                    }
                    TextButton(onClick = { showHeader = !showHeader }) { Text(if (showHeader) "Hide" else "Details") }
                }
            },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            if (p != null && showHeader) {
                PersonHeader(
                    p, splitting, splitSel,
                    onRename = { renaming = true },
                    onAdd = { onAddContacts(p.id) },
                    onStartSplit = { splitting = true; splitSel.clear() },
                    onCancelSplit = { splitting = false; splitSel.clear() },
                    onSplit = {
                        val ids = splitSel.filterValues { it }.keys.toList()
                        splitting = false; splitSel.clear()
                        act { api.split(p.id, ids) }
                    },
                )
                HorizontalDivider()
            }
            LazyColumn(
                state = listState, reverseLayout = true,
                modifier = Modifier.weight(1f).fillMaxWidth().padding(horizontal = 8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                items(entries.asReversed(), key = { e -> "i${e.item?.id}" }) { e ->
                    val item = e.item ?: return@items
                    val channel = p?.channels?.firstOrNull { it.id == item.conversationId }
                    PersonBubble(api, item, e.network, onBadge = { onOpenConversation(item.conversationId, channel?.title ?: "") })
                }
                if (entries.isEmpty() && p != null) {
                    item { Text("No messages with ${p.displayName.ifBlank { "this person" }} yet.", modifier = Modifier.padding(16.dp)) }
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            val target = reply
            if (p != null && target != null) {
                ReplyComposer(p, target, sending, onPick = { reply = it }, draft = draft, onDraft = { draft = it }, onSend = {
                    val text = draft.trim()
                    draft = ""
                    sending = true
                    scope.launch {
                        try {
                            // A "new chat" channel starts the 1:1 first; the Send tap is the explicit action.
                            val conv = when (target) {
                                is ReplyTarget.Existing -> target.channel.id
                                is ReplyTarget.New -> api.startChat(target.option.identityId, target.option.accountId).id
                            }
                            api.send(conv, text)
                            reply = ReplyTarget.Existing(PersonChannel(id = conv, network = target.network))
                            error = null
                            refresh.trySend(Unit)
                            listState.scrollToItem(0)
                        } catch (e: Exception) {
                            error = e.message
                            draft = text
                        } finally {
                            sending = false
                        }
                    }
                })
            }
        }
    }

    if (renaming && p != null) {
        var name by remember { mutableStateOf(p.displayName) }
        AlertDialog(
            onDismissRequest = { renaming = false },
            title = { Text("Rename") },
            text = { OutlinedTextField(value = name, onValueChange = { name = it }, singleLine = true, placeholder = { Text("Name") }) },
            confirmButton = { TextButton(onClick = { renaming = false; act { api.rename(p.id, name) } }) { Text("Save") } },
            dismissButton = {
                Row {
                    TextButton(onClick = { renaming = false; act { api.rename(p.id, "") } }) { Text("Automatic") }
                    TextButton(onClick = { renaming = false }) { Text("Cancel") }
                }
            },
        )
    }
}

@Composable
private fun PersonHeader(
    p: PersonDetail,
    splitting: Boolean,
    selection: MutableMap<Long, Boolean>,
    onRename: () -> Unit,
    onAdd: () -> Unit,
    onStartSplit: () -> Unit,
    onCancelSplit: () -> Unit,
    onSplit: () -> Unit,
) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
        for (ident in p.identities) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().let {
                if (splitting) it.clickable { selection[ident.id] = !(selection[ident.id] ?: false) } else it
            }) {
                if (splitting) Checkbox(checked = selection[ident.id] ?: false, onCheckedChange = { selection[ident.id] = it })
                NetworkGlyph(ident.network, 16)
                Text(networkLabel(ident.network), color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier.padding(start = 6.dp).width(78.dp))
                Column(Modifier.weight(1f)) {
                    Text(ident.displayName.ifBlank { ident.handle }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val handles = (ident.phones + ident.emails).ifEmpty { listOf(ident.nativeId) }
                    Text(handles.joinToString(", "), style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    linkLabel(p.identities, ident)?.let {
                        Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            if (splitting) {
                val n = selection.count { it.value }
                Button(enabled = n > 0 && n < p.identities.size, onClick = onSplit) { Text("Split off $n") }
                TextButton(onClick = onCancelSplit) { Text("Cancel") }
            } else {
                TextButton(onClick = onRename) { Text("Rename") }
                TextButton(onClick = onAdd) { Text("Add contacts") }
                if (p.identities.size > 1) TextButton(onClick = onStartSplit) { Text("Split…") }
            }
        }
    }
}

@Composable
private fun PersonBubble(api: Api, item: Item, network: String, onBadge: () -> Unit) {
    val mine = item.fromMe
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        Column(
            Modifier.sizeIn(maxWidth = 320.dp).clip(RoundedCornerShape(14.dp))
                .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                .padding(horizontal = 10.dp, vertical = 6.dp),
        ) {
            when {
                item.redacted -> Text("Message deleted", fontStyle = FontStyle.Italic)
                item.summary.isNotBlank() -> Text(item.summary)
                item.blobRef.isNotBlank() -> Text("(media)", fontStyle = FontStyle.Italic)
                else -> Text("(unsupported message)", fontStyle = FontStyle.Italic)
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                Row(Modifier.clickable(onClick = onBadge).padding(end = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    NetworkGlyph(network, 12)
                    Text(" " + networkLabel(network), style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, fontWeight = FontWeight.SemiBold)
                }
                val meta = buildString {
                    append(formatTime(item.ts, withTime = true))
                    if (item.edited) append(" · edited")
                    if (mine && item.sendStatus == "failed") append(" · failed")
                    if (mine && item.sendStatus == "pending") append(" · sending")
                }
                Text(meta, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (item.reactions.isNotEmpty()) {
            Text(item.reactions.joinToString("  ") { if (it.count > 1) "${it.key} ${it.count}" else it.key },
                style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(horizontal = 8.dp))
        }
    }
}

