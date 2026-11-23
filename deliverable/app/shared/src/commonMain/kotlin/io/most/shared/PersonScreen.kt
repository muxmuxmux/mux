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
    var includeGroups by remember { mutableStateOf<Boolean?>(null) }
    var hasOlder by remember { mutableStateOf(true) }
    var loadingOlder by remember { mutableStateOf(false) }
    var replyTo by remember { mutableStateOf(0L) }
    var draft by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var showHeader by remember { mutableStateOf(true) }
    var renaming by remember { mutableStateOf(false) }
    var splitting by remember { mutableStateOf(false) }
    val splitSel = remember { mutableStateMapOf<Long, Boolean>() }
    val expanded = remember { mutableStateMapOf<Long, List<Item>>() }
    var gone by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    val refresh = remember { Channel<Unit>(CONFLATED) }

    suspend fun reload() {
        val p = try { api.person(personId) } catch (e: CoreError) { gone = true; return }
        person = p
        val inc = includeGroups ?: p.includeGroups.also { includeGroups = it }
        if (replyTo == 0L || p.channels.none { it.id == replyTo }) replyTo = p.replyConversationId
        val latest = api.timeline(personId, inc, limit = 60)
        val oldest = latest.firstOrNull()?.ts ?: Long.MAX_VALUE
        val older = entries.filter { it.ts < oldest && it.type == "item" && latest.none { l -> l.item?.id == it.item?.id } }
        entries = older + latest
        for ((convId, _) in expanded.toMap()) expanded[convId] = api.items(convId, limit = 5)
        for (c in p.channels) if (c.unreadCount > 0) api.markRead(c.id)
    }

    LaunchedEffect(personId, includeGroups) {
        launch {
            api.client.events.collect { evt ->
                val t = evt.type()
                if (t == "hub.changed" || t == "people.changed") refresh.trySend(Unit)
                if (t == "item.added" || t == "item.changed" || t == "conversation.changed") {
                    val conv = evt.long("conversation_id") ?: (evt["conversation"] as? JsonObject)?.long("id")
                    val p = person
                    if (conv == null || p == null || p.channels.any { it.id == conv } || entries.any { it.group?.id == conv }) refresh.trySend(Unit)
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
            val inc = includeGroups ?: return@collect
            if (hasOlder && !loadingOlder && entries.isNotEmpty() && last >= entries.size - 5) {
                loadingOlder = true
                try {
                    val older = api.timeline(personId, inc, beforeTs = entries.first().ts, limit = 60)
                    if (older.isEmpty()) hasOlder = false
                    else entries = older.filter { o -> entries.none { it.type == o.type && it.ts == o.ts && it.item?.id == o.item?.id && it.group?.id == o.group?.id } } + entries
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
            val inc = includeGroups ?: true
            SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)) {
                SegmentedButton(selected = !inc, onClick = {
                    if (inc) { includeGroups = false; entries = emptyList(); hasOlder = true; act { api.setIncludeGroups(personId, false) } }
                }, shape = SegmentedButtonDefaults.itemShape(0, 2)) { Text("1:1 only") }
                SegmentedButton(selected = inc, onClick = {
                    if (!inc) { includeGroups = true; entries = emptyList(); hasOlder = true; act { api.setIncludeGroups(personId, true) } }
                }, shape = SegmentedButtonDefaults.itemShape(1, 2)) { Text("Include groups") }
            }
            LazyColumn(
                state = listState, reverseLayout = true,
                modifier = Modifier.weight(1f).fillMaxWidth().padding(horizontal = 8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                items(entries.asReversed(), key = { e -> e.item?.let { "i${it.id}" } ?: "g${e.group?.id}" }) { e ->
                    val item = e.item
                    val group = e.group
                    if (item != null) {
                        val channel = p?.channels?.firstOrNull { it.id == item.conversationId }
                        PersonBubble(api, item, e.network, onBadge = { onOpenConversation(item.conversationId, channel?.title ?: "") })
                    } else if (group != null) {
                        GroupRow(api, group, expanded[group.id],
                            onToggle = {
                                if (expanded.containsKey(group.id)) expanded.remove(group.id)
                                else act { expanded[group.id] = api.items(group.id, limit = 5) }
                            },
                            onOpen = { onOpenConversation(group.id, group.title) })
                    }
                }
                if (entries.isEmpty() && p != null) {
                    item { Text("No messages with ${p.displayName.ifBlank { "this person" }} yet.", modifier = Modifier.padding(16.dp)) }
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            if (p != null && p.channels.isNotEmpty()) {
                Composer(p.channels, replyTo, onPick = { replyTo = it }, draft = draft, onDraft = { draft = it }, onSend = {
                    val text = draft.trim()
                    val conv = replyTo
                    draft = ""
                    scope.launch {
                        try {
                            api.send(conv, text)
                            error = null
                            refresh.trySend(Unit)
                            listState.scrollToItem(0)
                        } catch (e: Exception) {
                            error = e.message
                            draft = text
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
                Text(networkLabel(ident.network), color = networkColor(ident.network), style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier.width(84.dp))
                Column(Modifier.weight(1f)) {
                    Text(ident.displayName.ifBlank { ident.handle }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    val handles = (ident.phones + ident.emails).ifEmpty { listOf(ident.nativeId) }
                    Text(handles.joinToString(", "), style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (ident.source == "manual") Text("manual", style = MaterialTheme.typography.labelSmall)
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
                Text(networkLabel(network), style = MaterialTheme.typography.labelSmall, color = networkColor(network),
                    fontWeight = FontWeight.SemiBold, modifier = Modifier.clickable(onClick = onBadge).padding(end = 6.dp))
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

/** A group the person is in, as one row at the group's latest activity that expands inline. */
@Composable
private fun GroupRow(api: Api, group: Conversation, items: List<Item>?, onToggle: () -> Unit, onOpen: () -> Unit) {
    Column(
        Modifier.fillMaxWidth().clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.secondaryContainer)
            .padding(horizontal = 10.dp, vertical = 6.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            val label = if (group.unreadCount > 0) "${group.unreadCount} new in ${group.title.ifBlank { "group" }}" else "in ${group.title.ifBlank { "group" }}"
            Text(label, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).clickable(onClick = onOpen))
            Text(networkLabel(group.network), style = MaterialTheme.typography.labelSmall, color = networkColor(group.network))
            TextButton(onClick = onToggle) { Text(if (items == null) "Show" else "Hide") }
        }
        if (items == null) {
            val prefix = when {
                group.previewFromMe -> "You: "
                group.previewSender.isNotBlank() -> "${group.previewSender.substringBefore(' ')}: "
                else -> ""
            }
            Text(prefix + group.preview.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis,
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        } else {
            for (msg in items) {
                Row(Modifier.padding(vertical = 2.dp)) {
                    Text(if (msg.fromMe) "You" else msg.senderName.ifBlank { "?" }, fontWeight = FontWeight.Medium,
                        style = MaterialTheme.typography.bodySmall, modifier = Modifier.width(90.dp), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(if (msg.redacted) "Message deleted" else msg.summary.ifBlank { "(media)" }, style = MaterialTheme.typography.bodySmall,
                        modifier = Modifier.weight(1f), maxLines = 3, overflow = TextOverflow.Ellipsis)
                    Text(formatTime(msg.ts), style = MaterialTheme.typography.labelSmall)
                }
            }
        }
    }
}

@Composable
private fun Composer(
    channels: List<PersonChannel>,
    selected: Long,
    onPick: (Long) -> Unit,
    draft: String,
    onDraft: (String) -> Unit,
    onSend: () -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    val current = channels.firstOrNull { it.id == selected } ?: channels.first()
    Column(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp)) {
        Box {
            TextButton(onClick = { if (channels.size > 1) menu = true }) {
                Text("Reply on ${channelLabel(current)}" + if (channels.size > 1) "  (change)" else "",
                    color = networkColor(current.network), style = MaterialTheme.typography.labelMedium)
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                for (c in channels) {
                    DropdownMenuItem(text = { Text(channelLabel(c)) }, onClick = { menu = false; onPick(c.id) })
                }
            }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(value = draft, onValueChange = onDraft, modifier = Modifier.weight(1f),
                placeholder = { Text("Message") }, maxLines = 5)
            Spacer(Modifier.width(8.dp))
            Button(enabled = draft.isNotBlank(), onClick = onSend) { Text("Send") }
        }
    }
}

private fun channelLabel(c: PersonChannel): String =
    networkLabel(c.network) + if (c.title.isNotBlank()) " · ${c.title}" else ""
