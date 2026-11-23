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
 * The person view (views.md): the person's 1:1s on every network merged into one chat, with source
 * badges, and a composer whose Send button picks the reply channel. Tapping the header opens the
 * contact profile.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PersonScreen(
    api: Api,
    personId: Long,
    onBack: () -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenProfile: (Long) -> Unit,
) {
    var person by remember { mutableStateOf<PersonDetail?>(null) }
    var entries by remember { mutableStateOf<List<TimelineEntry>>(emptyList()) }
    var hasOlder by remember { mutableStateOf(true) }
    var loadingOlder by remember { mutableStateOf(false) }
    var reply by remember { mutableStateOf<ReplyTarget?>(null) }
    var sending by remember { mutableStateOf(false) }
    var draft by rememberDraft(api, threadId = "p:$personId")
    var error by remember { mutableStateOf<String?>(null) }
    var gone by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    // Message bubbles, actions and media (views.md "Message bubbles"), shared with the channel view.
    val timeline = rememberTimelineActions(api) { error = it }
    val reveal = rememberTimeReveal()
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
            try { reload(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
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
                } catch (e: Exception) { e.rethrowCancellation();
                    error = e.message
                }
                loadingOlder = false
            }
        }
    }

    fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block(); error = null; refresh.trySend(Unit) } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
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
                Row(Modifier.clickable { if (p != null) onOpenProfile(p.id) }, verticalAlignment = Alignment.CenterVertically) {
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
                    ThreadMenuButton(api, threadId = p.threadId)
                }
            },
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
                    val channel = p?.channels?.firstOrNull { it.id == item.conversationId }
                    val onBadge = { onOpenConversation(item.conversationId, channel?.title ?: "") }
                    if (item.kind == "message") {
                        MessageRow(api, item, older = reversed.getOrNull(i + 1)?.item, isGroup = false, reveal = reveal,
                            actions = timeline.actionsFor(item,
                                onReply = { if (channel != null) reply = ReplyTarget.Existing(channel) },
                                onEdit = { draft = it.editableText().orEmpty() },
                                onSender = {}),
                            badge = { SourceBadge(e.network, onBadge) })
                    } else PersonBubble(api, item, e.network, onBadge = onBadge)
                }
                if (entries.isEmpty() && p != null) {
                    item { Text("No messages with ${p.displayName.ifBlank { "this person" }} yet.", modifier = Modifier.padding(16.dp)) }
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            val target = reply
            if (p != null && target != null) {
                timeline.ContextBar(onCancelEdit = { draft = "" })
                val later = rememberSendLater(api, draft, onScheduled = { draft = "" }, onError = { error = it })
                val targetConv = (target as? ReplyTarget.Existing)?.channel?.id
                ReplyComposer(p, target, sending, onPick = { reply = it }, draft = draft, onDraft = { draft = it },
                    leading = {
                        val f = targetConv?.let { timeline.featuresFor(it) } ?: ChatFeatures()
                        ComposerMediaButtons(api, targetConv?.takeIf { f.chat }, f, onInsertText = { draft += it },
                            replyTo = { timeline.replyingTo?.takeIf { it.conversationId == targetConv }?.nativeId },
                            onSent = { timeline.replyingTo = null; refresh.trySend(Unit) }, onError = { error = it })
                    },
                    extraEntries = listOf(later.entry(draft, (target as? ReplyTarget.Existing)?.channel?.id)), onSend = {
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
                            timeline.send(conv, text)
                            reply = ReplyTarget.Existing(PersonChannel(id = conv, network = target.network))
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
                item.summary.isNotBlank() -> MessageText(api, item)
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

