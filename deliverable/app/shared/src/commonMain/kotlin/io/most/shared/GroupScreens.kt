package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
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
import androidx.compose.runtime.mutableStateListOf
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
 * A merged group (views.md "Merged groups"): one timeline interleaving every member conversation,
 * with source badges and sender names, and a Send button whose dropdown picks the conversation.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GroupScreen(
    api: Api,
    conversationId: Long,
    onBack: () -> Unit,
    onOpenProfile: (Long) -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
) {
    var group by remember { mutableStateOf<GroupDetail?>(null) }
    var entries by remember { mutableStateOf<List<TimelineEntry>>(emptyList()) }
    var hasOlder by remember { mutableStateOf(true) }
    var loadingOlder by remember { mutableStateOf(false) }
    var reply by remember { mutableStateOf<ReplyTarget?>(null) }
    var sending by remember { mutableStateOf(false) }
    var draft by rememberDraft(api, threadId = "c:$conversationId")
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    // Message bubbles, actions and media (views.md "Message bubbles"), shared with the channel view.
    val timeline = rememberTimelineActions(api) { error = it }
    val reveal = rememberTimeReveal()
    val refresh = remember { Channel<Unit>(CONFLATED) }

    suspend fun reload() {
        val g = api.group(conversationId)
        group = g
        val cur = reply
        reply = g.conversations.firstOrNull { cur is ReplyTarget.Existing && it.id == cur.channel.id }?.let { ReplyTarget.Existing(it) }
            ?: g.conversations.firstOrNull { it.id == g.replyConversationId }?.let { ReplyTarget.Existing(it) }
            ?: g.conversations.firstOrNull()?.let { ReplyTarget.Existing(it) }
        val latest = api.groupTimeline(conversationId)
        val oldest = latest.firstOrNull()?.ts ?: Long.MAX_VALUE
        entries = entries.filter { it.ts < oldest && latest.none { l -> l.item?.id == it.item?.id } } + latest
        for (c in g.conversations) if (c.unreadCount > 0) api.markRead(c.id)
    }

    LaunchedEffect(conversationId) {
        launch {
            api.client.events.collect { evt ->
                val t = evt.type()
                if (t == "hub.changed" || t == "people.changed") refresh.trySend(Unit)
                if (t == "item.added" || t == "item.changed" || t == "conversation.changed") {
                    val conv = evt.long("conversation_id") ?: (evt["conversation"] as? JsonObject)?.long("id")
                    val g = group
                    if (conv == null || g == null || g.conversations.any { it.id == conv }) refresh.trySend(Unit)
                }
            }
        }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            try { reload(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
            delay(400)
        }
    }
    LaunchedEffect(listState) {
        snapshotFlow { listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (hasOlder && !loadingOlder && entries.isNotEmpty() && last >= entries.size - 5) {
                loadingOlder = true
                try {
                    val older = api.groupTimeline(conversationId, beforeTs = entries.first().ts)
                    if (older.isEmpty()) hasOlder = false
                    else entries = older.filter { o -> entries.none { it.item?.id == o.item?.id } } + entries
                } catch (e: Exception) { e.rethrowCancellation();
                    error = e.message
                }
                loadingOlder = false
            }
        }
    }

    val g = group
    Scaffold(topBar = {
        TopAppBar(
            title = {
                Row(Modifier.clickable { onOpenProfile(conversationId) }, verticalAlignment = Alignment.CenterVertically) {
                    if (g != null) Avatar(g.title, "", g.avatar, api, size = 34)
                    Spacer(Modifier.width(8.dp))
                    Column {
                        Text(g?.title?.ifBlank { null } ?: "Group", maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (g != null) NetworkBadges(g.conversations.map { it.network }.distinct())
                    }
                }
            },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = { ThreadPinButton(api, conversationId); ThreadMenuButton(api, conversationId = conversationId) },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            LazyColumn(
                state = listState, reverseLayout = true,
                modifier = Modifier.weight(1f).fillMaxWidth().padding(horizontal = 8.dp).swipeToRevealTimes(reveal),
                verticalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                val reversed = entries.asReversed()
                items(reversed.size, key = { i -> "i${reversed[i].item?.id}" }) { i ->
                    val e = reversed[i]
                    val item = e.item ?: return@items
                    val onBadge = { onOpenConversation(item.conversationId, "") }
                    val onSender = { ident: Long -> scope.launch { try { onOpenPerson(api.personOfIdentity(ident)) } catch (ex: Exception) { ex.rethrowCancellation(); error = ex.message } }; Unit }
                    if (item.kind == "message") {
                        MessageRow(api, item, older = reversed.getOrNull(i + 1)?.item, isGroup = true, reveal = reveal,
                            actions = timeline.actionsFor(item,
                                onReply = { r -> g?.conversations?.firstOrNull { it.id == r.conversationId }?.let { reply = ReplyTarget.Existing(it) } },
                                onEdit = { draft = it.editableText().orEmpty() },
                                onSender = onSender),
                            badge = { SourceBadge(e.network, onBadge) })
                    } else GroupBubble(api, item, e.network, onBadge = onBadge, onSender = onSender)
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            val target = reply
            if (g != null && target is ReplyTarget.Existing) {
                timeline.ContextBar(onCancelEdit = { draft = "" })
                val later = rememberSendLater(api, draft, onScheduled = { draft = "" }, onError = { error = it })
                ReplyComposer(g.conversations, emptyList(), target, sending, onPick = { reply = it }, draft = draft, onDraft = { draft = it },
                    leading = {
                        val f = timeline.featuresFor(target.channel.id)
                        ComposerMediaButtons(api, target.channel.id.takeIf { f.chat }, f, onInsertText = { draft += it },
                            replyTo = { timeline.replyingTo?.takeIf { it.conversationId == target.channel.id }?.nativeId },
                            onSent = { timeline.replyingTo = null; refresh.trySend(Unit) }, onError = { error = it })
                    },
                    extraEntries = listOf(later.entry(draft, target.channel.id)), onSend = {
                    val text = draft.trim()
                    draft = ""
                    sending = true
                    scope.launch {
                        try {
                            timeline.send(target.channel.id, text)
                            error = null
                            refresh.trySend(Unit)
                            listState.scrollToItem(0)
                        } catch (e: Exception) { e.rethrowCancellation();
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
}

@Composable
private fun GroupBubble(api: Api, item: Item, network: String, onBadge: () -> Unit, onSender: (Long) -> Unit) {
    val mine = item.fromMe
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        Column(
            Modifier.sizeIn(maxWidth = 320.dp).clip(RoundedCornerShape(14.dp))
                .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                .padding(horizontal = 10.dp, vertical = 6.dp),
        ) {
            val sender = item.senderIdentityId
            if (!mine && item.senderName.isNotBlank()) {
                Text(item.senderName, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = if (sender != null) Modifier.clickable { onSender(sender) } else Modifier)
            }
            when {
                item.redacted -> Text("Message deleted", fontStyle = FontStyle.Italic)
                item.summary.isNotBlank() -> MessageText(api, item)
                item.blobRef.isNotBlank() -> Text("(media)", fontStyle = FontStyle.Italic)
                else -> Text("(unsupported message)", fontStyle = FontStyle.Italic)
            }
            Row(Modifier.clickable(onClick = onBadge), verticalAlignment = Alignment.CenterVertically) {
                NetworkGlyph(network, 12)
                Text(" " + networkLabel(network) + " · " + formatTime(item.ts, withTime = true), style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/** The group profile: member conversations per network with Split, members, Merge… and pin. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GroupProfileScreen(
    api: Api,
    conversationId: Long,
    onBack: () -> Unit,
    onMerge: (Long) -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
) {
    var group by remember { mutableStateOf<GroupDetail?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    suspend fun load() { group = try { api.group(conversationId) } catch (e: Exception) { e.rethrowCancellation(); error = e.message; null } }
    LaunchedEffect(conversationId) {
        load()
        api.client.events.collect { if (it.isPeopleEvent()) load() }
    }
    fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; load() } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    Scaffold(topBar = {
        TopAppBar(
            title = { Text("Group") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
        )
    }) { padding ->
        val g = group
        if (g == null) {
            Text(error ?: "Loading…", modifier = Modifier.padding(padding).padding(16.dp))
            return@Scaffold
        }
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            item {
                Column(Modifier.fillMaxWidth().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    Avatar(g.title, "", g.avatar, api, size = 84)
                    Spacer(Modifier.height(10.dp))
                    Text(g.title.ifBlank { "Unnamed group" }, style = MaterialTheme.typography.headlineSmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    Spacer(Modifier.height(12.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(onClick = { onMerge(g.id) }) { Text("Merge…") }
                        OutlinedButton(onClick = { act { if (g.pinned) api.unpin(g.threadId) else api.pin(g.threadId) } }) {
                            Text(if (g.pinned) "Unpin" else "Pin")
                        }
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp)) }
                HorizontalDivider()
                SectionLabel("Conversations")
            }
            items(g.conversations, key = { "c${it.id}" }) { c ->
                Row(Modifier.fillMaxWidth().clickable { onOpenConversation(c.id, c.title) }.padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    NetworkGlyph(c.network, 20)
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(networkLabel(c.network), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text(c.title.ifBlank { "Unnamed group" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (g.merged) Text("Linked by you", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    if (g.merged) TextButton(onClick = { act { api.splitGroup(c.id) } }) { Text("Split") }
                }
            }
            item {
                HorizontalDivider()
                SectionLabel("${g.members.size} members")
            }
            items(g.members, key = { "p${it.id}" }) { p ->
                PersonRow(p, api, onClick = { onOpenPerson(p.id) })
            }
        }
    }
}

/** Merge groups: pick group threads to merge with the preselected one (views.md "Merged groups"). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GroupMergeScreen(api: Api, preselect: Long, onBack: () -> Unit, onDone: (Long) -> Unit) {
    var query by remember { mutableStateOf("") }
    var groups by remember { mutableStateOf<List<Thread>>(emptyList()) }
    val selected = remember { mutableStateListOf<Long>() }
    var start by remember { mutableStateOf<Thread?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        try {
            val all = api.threads(HubFilter(kinds = listOf("group")), limit = 400).filter { it.conversationKind == "group" }
            start = all.firstOrNull { preselect == it.conversationId || preselect == it.groupId || preselect in it.conversationIds }
            groups = all.filter { it.id != start?.id }
        } catch (e: Exception) { e.rethrowCancellation();
            error = e.message
        }
    }
    Scaffold(topBar = {
        TopAppBar(
            title = { Text("Merge groups") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            start?.let { s ->
                Text("Merge into ${s.title.ifBlank { "this group" }} (${s.networks.joinToString(", ") { networkLabel(it) }})",
                    fontWeight = FontWeight.Medium, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
            }
            OutlinedTextField(value = query, onValueChange = { query = it }, singleLine = true, placeholder = { Text("Search groups") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp))
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
                items(groups.filter { query.isBlank() || it.title.contains(query.trim(), ignoreCase = true) }, key = { it.id }) { t ->
                    val id = t.groupId.takeIf { it != 0L } ?: t.conversationId
                    Row(Modifier.fillMaxWidth().clickable { if (id in selected) selected.remove(id) else selected.add(id) }
                        .padding(horizontal = 12.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = id in selected, onCheckedChange = { if (it) selected.add(id) else selected.remove(id) })
                        Avatar(t.title, t.networks.firstOrNull() ?: "", t.avatar, api, size = 36)
                        Spacer(Modifier.width(10.dp))
                        Column(Modifier.weight(1f)) {
                            Text(t.title.ifBlank { "Unnamed group" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            NetworkBadges(t.networks)
                        }
                    }
                    HorizontalDivider(thickness = 0.5.dp)
                }
            }
            Button(enabled = start != null && selected.isNotEmpty() && !busy, modifier = Modifier.fillMaxWidth().padding(12.dp), onClick = {
                val s = start ?: return@Button
                busy = true
                scope.launch {
                    try {
                        val anchor = api.mergeGroups(listOf(s.groupId.takeIf { it != 0L } ?: s.conversationId) + selected)
                        onDone(anchor)
                    } catch (e: Exception) { e.rethrowCancellation();
                        error = e.message
                    } finally {
                        busy = false
                    }
                }
            }) { Text(if (busy) "Merging…" else "Merge ${selected.size + 1} groups") }
        }
    }
}
