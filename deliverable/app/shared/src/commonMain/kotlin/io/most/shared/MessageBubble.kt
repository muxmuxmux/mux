package io.most.shared

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.CoroutineScope
import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.math.roundToInt
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

// Message bubbles and message actions of the channel view (views.md "Message bubbles", "Message
// actions", "Typing and read receipts").

/** How far the message list is swiped left to reveal sent times; it springs back on release. */
class TimeReveal(private val scope: CoroutineScope) {
    val offset = Animatable(0f)

    fun drag(dx: Float, maxPx: Float) {
        scope.launch { offset.snapTo((offset.value + dx).coerceIn(-maxPx, 0f)) }
    }

    fun release() {
        scope.launch { offset.animateTo(0f, spring(dampingRatio = Spring.DampingRatioMediumBouncy)) }
    }
}

val TimeRevealWidth = 84.dp

@Composable
fun rememberTimeReveal(): TimeReveal {
    val scope = rememberCoroutineScope()
    return remember { TimeReveal(scope) }
}

/** Swiping left on the list reveals the sent times (views.md). */
@Composable
fun Modifier.swipeToRevealTimes(reveal: TimeReveal): Modifier {
    val maxPx = with(LocalDensity.current) { TimeRevealWidth.toPx() }
    return pointerInput(reveal) {
        detectHorizontalDragGestures(
            onDragEnd = { reveal.release() },
            onDragCancel = { reveal.release() },
            onHorizontalDrag = { change, dx -> change.consume(); reveal.drag(dx, maxPx) },
        )
    }
}

/** "now", "5 min ago", "3 h ago" for the last day; "" beyond it. */
fun relativeTime(ts: Long, now: Long = nowMillis()): String {
    val minutes = (now - ts) / 60_000
    return when {
        minutes < 1 -> "now"
        minutes < 60 -> "$minutes min ago"
        minutes < 24 * 60 -> "${minutes / 60} h ago"
        else -> ""
    }
}

/** What the long-press menu and chips can do with one message. */
class MessageActions(
    val features: ChatFeatures,
    val onReply: (Item) -> Unit,
    val onEdit: (Item) -> Unit,
    val onReact: (Item, String) -> Unit,
    val onDelete: (Item) -> Unit,
    val onQuoteTap: (String) -> Unit,
    val onSender: (Long) -> Unit,
    /** Forwards a message to the picked conversation; null hides Forward. */
    val onForward: ((Item, Long) -> Unit)? = null,
    /** Removes a message from this device; null hides Delete for me. */
    val onDeleteForMe: ((Item) -> Unit)? = null,
)

/**
 * One message of the channel view: the sender's name above the bubble when it starts a run in a group,
 * the bubble, its reaction chips, and its sent time revealed by a swipe left.
 */
@Composable
fun MessageRow(
    api: Api, item: Item, older: Item?, isGroup: Boolean, reveal: TimeReveal, actions: MessageActions,
    /** Shown before the time, such as the person view's source badge. */
    badge: (@Composable () -> Unit)? = null,
) {
    val mine = item.fromMe
    val shift = reveal.offset.value
    Box(Modifier.fillMaxWidth()) {
        Column(
            Modifier.fillMaxWidth().offset { IntOffset(shift.roundToInt(), 0) },
            horizontalAlignment = if (mine) Alignment.End else Alignment.Start,
        ) {
            val startsRun = older == null || older.fromMe || older.kind == "email" || older.senderIdentityId != item.senderIdentityId
            if (isGroup && !mine && startsRun && item.senderName.isNotBlank()) {
                val sender = item.senderIdentityId
                Text(item.senderName, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.padding(start = 10.dp, top = 4.dp, bottom = 2.dp)
                        .then(if (sender != null) Modifier.clickable { actions.onSender(sender) } else Modifier))
            }
            MessageBubble(api, item, actions, badge)
            if (item.reactions.isNotEmpty() && !item.redacted) ReactionChips(item, actions)
        }
        if (shift < 0f) {
            val alpha = (-shift / with(LocalDensity.current) { TimeRevealWidth.toPx() }).coerceIn(0f, 1f)
            Column(Modifier.align(Alignment.CenterEnd).width(TimeRevealWidth).graphicsLayer { this.alpha = alpha }
                .padding(start = 8.dp), horizontalAlignment = Alignment.End) {
                Text(formatTime(item.ts, withTime = true), style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
                val rel = relativeTime(item.ts)
                if (rel.isNotEmpty()) {
                    Text(rel, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun MessageBubble(api: Api, item: Item, actions: MessageActions, badge: (@Composable () -> Unit)? = null) {
    val mine = item.fromMe
    var menu by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    var confirmDeleteForMe by remember { mutableStateOf(false) }
    var forwarding by remember { mutableStateOf(false) }
    var info by remember { mutableStateOf(false) }
    var reactionPicker by remember { mutableStateOf(false) }
    val hasMedia = (item.isPicture() || item.isVideo()) && item.blobRef.isNotBlank() && !item.redacted
    val shape = RoundedCornerShape(16.dp)
    Box {
        Column(
            (if (hasMedia) Modifier.width(260.dp) else Modifier.sizeIn(maxWidth = 300.dp)).clip(shape)
                .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                .combinedClickable(onClick = {}, onLongClick = { menu = true }),
        ) {
            item.reply?.takeIf { !item.redacted }?.let { ReplyQuote(it, mine) { actions.onQuoteTap(it.nativeId) } }
            if (hasMedia) BubbleMedia(api, item)
            if (isVoiceNote(item) && !item.redacted && item.blobRef.isNotBlank()) VoiceNotePlayer(api, item)
            if (item.hasFileChip()) FileChip(api, item)
            Column(Modifier.padding(horizontal = 10.dp, vertical = 6.dp)) {
                BubbleText(item, hasMedia || item.hasFileChip(), api)
                if (item.isCard() && !item.redacted && actions.features.openUrl.isNotBlank()) CardLink(item, actions.features.openUrl)
                BubbleMeta(item, badge)
            }
        }
        MessageMenu(item, menu, actions, onDismiss = { menu = false }, onDelete = { menu = false; confirmDelete = true },
            extra = { close -> LanguageMenuItems(api, item, close) },
            onForward = { menu = false; forwarding = true }, onDeleteForMe = { menu = false; confirmDeleteForMe = true },
            onInfo = { menu = false; info = true }, onMoreReactions = { menu = false; reactionPicker = true })
    }
    if (confirmDelete) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text("Delete for everyone?") },
            text = { Text("The message is deleted on ${networkLabel(networkOfAccount(item.accountId))} for everyone in the chat.") },
            confirmButton = { TextButton(onClick = { confirmDelete = false; actions.onDelete(item) }) { Text("Delete") } },
            dismissButton = { TextButton(onClick = { confirmDelete = false }) { Text("Cancel") } },
        )
    }
    if (confirmDeleteForMe) {
        AlertDialog(
            onDismissRequest = { confirmDeleteForMe = false },
            title = { Text("Delete for me?") },
            text = { Text("The message is removed from this device only. Others in the chat still see it.") },
            confirmButton = { TextButton(onClick = { confirmDeleteForMe = false; actions.onDeleteForMe?.invoke(item) }) { Text("Delete") } },
            dismissButton = { TextButton(onClick = { confirmDeleteForMe = false }) { Text("Cancel") } },
        )
    }
    if (forwarding) {
        ForwardDialog(api, onPick = { t -> forwarding = false; actions.onForward?.invoke(item, t.conversationId) }, onDismiss = { forwarding = false })
    }
    if (info) MessageInfoDialog(item) { info = false }
    if (reactionPicker) {
        EmojiPickerDialog(allowed = actions.features.allowedReactions, keepOpen = false,
            onPick = { actions.onReact(item, it) }, onDismiss = { reactionPicker = false })
    }
}

private fun networkOfAccount(accountId: String): String = accountId.substringBefore(':')

/**
 * The text of a bubble. Kept as its own function so text transformations (translation) can wrap or
 * replace it without touching the bubble's layout.
 */
@Composable
fun BubbleText(item: Item, hasMedia: Boolean = false, api: Api? = null) {
    when {
        item.redacted -> Text("Message deleted", fontStyle = FontStyle.Italic, color = MaterialTheme.colorScheme.onSurfaceVariant)
        hasMedia -> item.caption().takeIf { it.isNotBlank() }?.let { Text(it) }
        item.summary.isNotBlank() -> if (api != null) MessageText(api, item, ownMenu = false) else Text(item.summary)
        else -> Text("(unsupported message)", fontStyle = FontStyle.Italic)
    }
}

@Composable
private fun ReplyQuote(reply: ReplyPreview, mine: Boolean, onTap: () -> Unit) {
    val bar = MaterialTheme.colorScheme.primary
    Row(
        Modifier.padding(start = 6.dp, end = 6.dp, top = 6.dp).fillMaxWidth().clip(RoundedCornerShape(10.dp))
            .background(MaterialTheme.colorScheme.surface.copy(alpha = if (mine) 0.45f else 0.6f))
            .clickable(enabled = reply.found, onClick = onTap),
    ) {
        Box(Modifier.width(3.dp).height(40.dp).background(bar))
        Column(Modifier.padding(horizontal = 8.dp, vertical = 4.dp)) {
            if (reply.found) {
                Text(if (reply.fromMe) "You" else reply.senderName.ifBlank { "Them" }, style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold, color = bar, maxLines = 1)
                Text(if (reply.redacted) "Message deleted" else reply.summary.ifBlank { "Message" },
                    style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    fontStyle = if (reply.redacted) FontStyle.Italic else FontStyle.Normal)
            } else {
                Text("Original message not loaded", style = MaterialTheme.typography.bodySmall, fontStyle = FontStyle.Italic,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/** Time, "edited" and, for the user's own messages, the status ticks. */
@Composable
private fun BubbleMeta(item: Item, badge: (@Composable () -> Unit)? = null) {
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Row(verticalAlignment = Alignment.CenterVertically) {
        badge?.invoke()
        Text(buildString {
            append(formatTime(item.ts, withTime = true))
            if (item.edited && !item.redacted) append(" · edited")
        }, style = MaterialTheme.typography.labelSmall, color = muted)
        if (item.fromMe) {
            val (mark, color) = when (item.sendStatus) {
                "pending", "retrying" -> "🕓" to muted
                "failed" -> "Not sent" to MaterialTheme.colorScheme.error
                "delivered" -> "✓✓" to muted
                "read" -> "✓✓" to MaterialTheme.colorScheme.primary
                else -> "✓" to muted // sent, or sent from another device
            }
            Spacer(Modifier.width(4.dp))
            Text(mark, style = MaterialTheme.typography.labelSmall, color = color,
                fontWeight = if (item.sendStatus == "read") FontWeight.Bold else FontWeight.Normal)
        }
    }
    if (item.sendStatus == "failed" && item.sendError.isNotBlank()) {
        Text(item.sendError, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error)
    }
}

/** Reaction chips overlapping the bubble's bottom edge; tapping one toggles that reaction. */
@Composable
private fun ReactionChips(item: Item, actions: MessageActions) {
    Row(Modifier.padding(horizontal = 10.dp).offset(y = (-8).dp)) {
        for (r in item.reactions) {
            val own = r.fromMe
            Row(
                Modifier.padding(end = 4.dp).clip(RoundedCornerShape(14.dp))
                    .background(if (own) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surface)
                    .border(1.dp, if (own) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(14.dp))
                    .clickable(enabled = actions.features.react) { actions.onReact(item, r.key) }
                    .padding(horizontal = 7.dp, vertical = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(r.key, fontSize = 18.sp)
                if (r.count > 1) Text(" ${r.count}", fontSize = 13.sp, fontWeight = FontWeight.Medium)
            }
        }
    }
}

/** The long-press menu: quick reactions, then the actions the network supports (views.md). */
@Composable
private fun MessageMenu(
    item: Item, expanded: Boolean, actions: MessageActions, onDismiss: () -> Unit, onDelete: () -> Unit,
    /** More entries, such as transcription and translation (views.md "Voice notes and translation"). */
    extra: @Composable (close: () -> Unit) -> Unit = {},
    onForward: () -> Unit = {},
    onDeleteForMe: () -> Unit = {},
    onInfo: () -> Unit = {},
    onMoreReactions: () -> Unit = {},
) {
    val f = actions.features
    val clipboard = LocalClipboardManager.current
    val now = nowMillis()
    val sent = item.sendStatus != "pending" && item.sendStatus != "failed" && item.kind == "message"
    DropdownMenu(expanded = expanded, onDismissRequest = onDismiss) {
        if (f.react && sent && !item.redacted) {
            val offered = if (f.allowedReactions.isEmpty()) QuickReactions else QuickReactions.filter { it in f.allowedReactions }
            Row(Modifier.padding(horizontal = 8.dp, vertical = 4.dp)) {
                for (key in offered) {
                    val own = item.reactions.any { it.key == key && it.fromMe }
                    Text(key, fontSize = 24.sp, modifier = Modifier.clip(RoundedCornerShape(18.dp))
                        .background(if (own) MaterialTheme.colorScheme.secondaryContainer else MaterialTheme.colorScheme.surface)
                        .clickable { onDismiss(); actions.onReact(item, key) }.padding(6.dp))
                }
                Text("+", fontSize = 22.sp, modifier = Modifier.clip(RoundedCornerShape(18.dp))
                    .clickable { onDismiss(); onMoreReactions() }.padding(horizontal = 10.dp, vertical = 6.dp))
            }
            HorizontalDivider()
        }
        if (f.reply && sent && !item.redacted) DropdownMenuItem(text = { Text("Reply") }, onClick = { onDismiss(); actions.onReply(item) })
        if (item.fromMe && f.edit && sent && !item.redacted && item.editableText() != null && withinAge(item.ts, f.editMaxAgeMs, now)) {
            DropdownMenuItem(text = { Text("Edit") }, onClick = { onDismiss(); actions.onEdit(item) })
        }
        if (!item.redacted && item.summary.isNotBlank()) {
            DropdownMenuItem(text = { Text("Copy") }, onClick = { onDismiss(); clipboard.setText(AnnotatedString(item.caption().ifBlank { item.summary })) })
        }
        if (item.fromMe && f.delete && sent && !item.redacted && withinAge(item.ts, f.deleteMaxAgeMs, now)) {
            DropdownMenuItem(text = { Text("Delete for everyone", color = MaterialTheme.colorScheme.error) }, onClick = onDelete)
        }
        if (actions.onForward != null && sent && !item.redacted) {
            DropdownMenuItem(text = { Text("Forward…") }, onClick = onForward)
        }
        extra(onDismiss)
        if (actions.onDeleteForMe != null && item.kind == "message" && item.sendStatus != "pending") {
            DropdownMenuItem(text = { Text("Delete for me") }, onClick = onDeleteForMe)
        }
        DropdownMenuItem(text = { Text("Info") }, onClick = onInfo)
        if (!sent && item.sendStatus == "failed") {
            DropdownMenuItem(text = { Text("Not sent: ${item.sendError.ifBlank { "unknown error" }}") }, onClick = onDismiss, enabled = false)
        }
    }
}

/** The line where unread messages start when the chat opened (views.md). */
@Composable
fun UnreadDivider(count: Int) {
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        HorizontalDivider(Modifier.weight(1f), color = MaterialTheme.colorScheme.primary)
        Text(if (count > 1) "$count unread" else "New messages", style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(horizontal = 8.dp))
        HorizontalDivider(Modifier.weight(1f), color = MaterialTheme.colorScheme.primary)
    }
}

/** "Replying to Nadja" or "Editing" above the composer, with a close button. */
@Composable
fun ComposeContextBar(title: String, text: String, onClose: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 4.dp).clip(RoundedCornerShape(10.dp))
        .background(MaterialTheme.colorScheme.surfaceVariant), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.width(3.dp).height(40.dp).background(MaterialTheme.colorScheme.primary))
        Column(Modifier.weight(1f).padding(horizontal = 8.dp, vertical = 4.dp)) {
            Text(title, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary, maxLines = 1)
            Text(text, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        TextButton(onClick = onClose) { Text("✕") }
    }
}

/** Who is typing in a conversation, from the core's typing events; entries expire on their timeout. */
@Composable
fun rememberTypers(api: Api, conversationId: Long): List<String> {
    val typers = remember(conversationId) { mutableStateMapOf<Long, Pair<String, Long>>() }
    LaunchedEffect(conversationId) {
        launch {
            api.client.events.collect { evt ->
                if (evt.type() != "typing" || evt.long("conversation_id") != conversationId) return@collect
                val who = evt.long("identity_id") ?: return@collect
                val typing = (evt["typing"] as? kotlinx.serialization.json.JsonPrimitive)?.content == "true"
                val timeout = (evt.long("timeout_ms") ?: 0L).coerceIn(1_000L, 30_000L)
                val name = (evt["sender_name"] as? kotlinx.serialization.json.JsonPrimitive)?.content.orEmpty()
                if (typing) typers[who] = name to nowMillis() + timeout else typers.remove(who)
            }
        }
        while (true) {
            delay(1_000)
            val now = nowMillis()
            typers.entries.filter { it.value.second < now }.forEach { typers.remove(it.key) }
        }
    }
    return typers.values.map { it.first }
}

/** "typing…" in a 1:1, "Nadja is typing…" in a group. */
@Composable
fun TypingLine(names: List<String>, isGroup: Boolean) {
    if (names.isEmpty()) return
    val text = when {
        !isGroup -> "typing…"
        names.size == 1 -> "${names[0].ifBlank { "Someone" }} is typing…"
        else -> "${names.size} people are typing…"
    }
    Text(text, style = MaterialTheme.typography.labelMedium, fontStyle = FontStyle.Italic,
        color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp))
}

/**
 * Sends "typing" while the user types in the composer, at most every 4 seconds, and "stopped" 5
 * seconds after the last keystroke or when the draft empties (views.md). Nothing goes out when the
 * chat has no typing support or Incognito is on (the core also drops it then).
 */
@Composable
fun TypingSender(api: Api, conversationId: Long, draft: String, enabled: Boolean) {
    val lastSent = remember(conversationId) { mutableLongStateOf(0L) }
    var active by remember(conversationId) { mutableStateOf(false) }
    LaunchedEffect(conversationId, draft, enabled) {
        if (!enabled || draft.isBlank()) {
            if (active) {
                active = false
                lastSent.longValue = 0L
                try { api.typing(conversationId, false) } catch (_: Exception) {}
            }
            return@LaunchedEffect
        }
        val now = nowMillis()
        if (now - lastSent.longValue > 4_000) {
            lastSent.longValue = now
            active = true
            try { api.typing(conversationId, true) } catch (_: Exception) {}
        }
        delay(5_000)
        active = false
        lastSent.longValue = 0L
        try { api.typing(conversationId, false) } catch (_: Exception) {}
    }
}

/** Where the unread messages started when the chat opened; fixed while the chat stays open. */
data class UnreadMark(val firstUnreadId: Long, val count: Int)

/** The first of the last [unreadCount] incoming messages, or null when nothing is unread. */
fun unreadMark(items: List<Item>, unreadCount: Int): UnreadMark? {
    if (unreadCount <= 0) return null
    val incoming = items.filter { !it.fromMe }
    val first = incoming.takeLast(unreadCount).firstOrNull() ?: return null
    return UnreadMark(first.id, unreadCount)
}

/** Scrolls so the unread divider sits near the top of the list (it stays at the bottom when all fits). */
suspend fun scrollToUnread(listState: LazyListState, mark: UnreadMark, items: List<Item>) {
    val pos = items.asReversed().indexOfFirst { it.id == mark.firstUnreadId }
    if (pos < 0) return
    val dividerIndex = pos + 2 // the typing line comes first, then the messages up to the divider
    withTimeoutOrNull(2_000) {
        snapshotFlow { listState.layoutInfo.totalItemsCount }.first { it > dividerIndex }
    } ?: return
    listState.scrollToItem(dividerIndex)
    val viewport = listState.layoutInfo.viewportSize.height
    if (viewport > 0) listState.scrollBy(-(viewport * 0.85f))
}

/** Adds the reaction, or removes it when it is already the user's; returns an error message or null. */
suspend fun toggleReaction(api: Api, conversationId: Long, item: Item, key: String): String? = runAction {
    val mine = item.reactions.firstOrNull { it.key == key && it.fromMe && it.myEventId.isNotBlank() }
    if (mine != null) api.unreact(conversationId, mine.myEventId) else api.react(conversationId, item.nativeId, key)
}

/** Runs one message action and turns its failure into the message shown above the composer. */
suspend fun runAction(block: suspend () -> Unit): String? = try {
    block()
    null
} catch (e: Exception) {
    e.rethrowCancellation()
    e.message ?: "Failed"
}
