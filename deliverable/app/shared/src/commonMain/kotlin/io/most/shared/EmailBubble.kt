package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.runtime.DisposableEffect
import androidx.compose.foundation.combinedClickable
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.delay
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.horizontalScroll
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.foundation.layout.Column
import kotlinx.coroutines.launch
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.Surface
import androidx.compose.runtime.produceState
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.decodeFromJsonElement

// Email items in the channel view (email.md, Rendering): the stripped text, with the quoted rest
// behind a control. The body is shown as text, so no remote image is ever loaded.

@Serializable
data class EmailAddress(val name: String = "", val addr: String = "") {
    val label: String get() = name.ifBlank { addr }
}

@Serializable
data class EmailAttachment(val name: String = "", val type: String = "", val size: Long = 0)

@Serializable
data class EmailPayload(
    val messageId: String = "",
    val subject: String = "",
    val from: EmailAddress = EmailAddress(),
    val to: List<EmailAddress> = emptyList(),
    val cc: List<EmailAddress> = emptyList(),
    val text: String = "",
    val quoted: String = "",
    val hasHtml: Boolean = false,
    val remoteImages: Boolean = false,
    val attachments: List<EmailAttachment> = emptyList(),
    val calendar: Boolean = false,
    val seen: Boolean = true,
    val starred: Boolean = false,
    val viewHeights: Map<String, ViewHeight> = emptyMap(),
    val labels: List<String> = emptyList(),
    val truncated: Boolean = false,
)

/** A rendered height the app measured earlier, in dp at a width in dp. */
@Serializable
data class ViewHeight(val w: Int = 0, val h: Int = 0, val z: Int = 0)

suspend fun Api.emailViewHeight(itemId: Long, key: String, width: Int, height: Int, zoomPercent: Int = 0) {
    client.call("email.view_height", buildJsonObject {
        put("item_id", itemId); put("key", key); put("width", width); put("height", height); put("zoom", zoomPercent)
    })
}

fun Item.emailPayload(): EmailPayload? =
    payload?.let { runCatching { MostJson.decodeFromJsonElement<EmailPayload>(it) }.getOrNull() }

@Composable
fun EmailBubble(api: Api, item: Item, threadSubject: String = "", onLeave: () -> Unit = {}, images: RemoteImagesScope? = null) {
    val mine = item.fromMe
    val email = remember(item.id, item.payload) { item.emailPayload() } ?: EmailPayload(text = item.summary)
    val html = email.hasHtml && item.blobRef.isNotBlank()
    val replyHook = LocalEmailReply.current
    var replyDialog by remember(item.id) { mutableStateOf<EmailReplyTarget?>(null) }
    val menuOpen = remember(item.id) { mutableStateOf(false) }
    replyDialog?.let { EmailComposeDialog(api, it, onDismiss = { replyDialog = null }) }
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        Column(
            (if (html) Modifier.fillMaxWidth() else Modifier.sizeIn(maxWidth = 340.dp)).clip(RoundedCornerShape(14.dp))
                // Long-press opens the email's menu (Reply, Reply all and the actions).
                .combinedClickable(onClick = {}, onLongClick = { menuOpen.value = true })
                .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                // An HTML email fills the bubble edge to edge (email.md, Width).
                .padding(horizontal = if (html) 4.dp else 10.dp, vertical = 6.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(if (mine) "You" else email.from.label.ifBlank { item.senderName }, style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary, modifier = Modifier.weight(1f, fill = false))
                if (email.starred) Text(" ★", style = MaterialTheme.typography.labelMedium, color = Color(0xFFE0A100))
                // The sender's latest email in the thread carries the Unsubscribe chip (views.md "Channel view").
                LocalUnsubscribeChip.current?.takeIf { it.first == item.id && !mine }?.let { (_, ask) -> UnsubscribeChip(ask) }
                EmailActionsMenu(api, item.conversationId, item.id, starred = email.starred,
                    archived = "\\Inbox" !in email.labels, labelsOfTarget = email.labels, onLeave = onLeave,
                    onReply = { all ->
                        val target = EmailReplyTarget(item.id, item.conversationId, all,
                            label = if (all) (listOf(email.from) + email.to + email.cc).joinToString(", ") { it.label } else email.from.label,
                            subject = email.subject)
                        val hook = replyHook
                        if (hook != null) hook(target) else replyDialog = target
                    },
                    openState = menuOpen)
            }
            val recipients = (email.to + email.cc).joinToString(", ") { it.label }
            if (recipients.isNotBlank()) {
                Text("to $recipients", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
            }
            val subject = email.subject.trim()
            if (subject.isNotBlank() && !sameSubject(subject, threadSubject)) {
                Text(subject, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold)
            }
            if (html) {
                HtmlEmailBody(api, item, email.subject.ifBlank { threadSubject }, images)
            } else {
                PlainEmailBody(email.text, email.quoted, item.id)
            }
            if (email.attachments.isNotEmpty()) EmailAttachmentCards(api, item.id)
            if (email.calendar) Text("Calendar invitation", style = MaterialTheme.typography.labelSmall)
            val meta = buildString {
                append(friendlyTime(item.ts, MinuteClock.now))
                if (mine) when (item.sendStatus) {
                    "pending" -> append(" · sending")
                    "failed" -> append(" · failed")
                    "sent" -> append(" · sent")
                }
            }
            Text(meta, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (item.sendStatus == "failed" && item.sendError.isNotBlank()) {
                Text(item.sendError, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error)
            }
        }
    }
}

private val replyPrefix = Regex("^\\s*((re|fwd?|aw|wg|sv|vs)\\s*:\\s*)+", RegexOption.IGNORE_CASE)

private fun sameSubject(a: String, b: String): Boolean =
    a.replace(replyPrefix, "").trim().equals(b.replace(replyPrefix, "").trim(), ignoreCase = true)

/** A plain-text email: linkified text, with the quoted history behind a control. */
@Composable
private fun PlainEmailBody(text: String, quoted: String, itemId: Long) {
    var showQuoted by rememberSaveable { mutableStateOf(false) }
    if (text.isNotBlank()) LinkText(remember(text) { linkify(text) }, itemId = itemId) else Text("(no text)", fontStyle = FontStyle.Italic)
    if (quoted.isNotBlank()) {
        TextButton(onClick = { showQuoted = !showQuoted }) {
            Text(if (showQuoted) "Hide quoted text" else "Show quoted text", style = MaterialTheme.typography.labelMedium)
        }
        if (showQuoted) {
            LinkText(remember(quoted) { linkify(quoted) }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, itemId = itemId)
        }
    }
}

/**
 * An HTML email rendered inline on a light card (email.md, Rendering), as tall as its content, with
 * the quoted history collapsed, remote images behind a per-message choice, and a full-screen view.
 */
@Composable
private fun HtmlEmailBody(api: Api, item: Item, subject: String, images: RemoteImagesScope?) {
    // One prompt for the whole view decides (email.md, Rendering): Load once, or an approval in the core.
    val allowRemote = images?.loadOnce == true
    val approvals = images?.version ?: 0
    var showQuoted by rememberSaveable(item.id) { mutableStateOf(false) }
    var fullScreen by remember(item.id) { mutableStateOf(false) }
    var error by remember(item.id) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val prepared by produceState(EmailRenderCache.get("${item.id}/$allowRemote"), item.id, allowRemote, approvals) {
        value = try {
            prepareEmail(api, item.id, allowRemote)
        } catch (e: Exception) {
            error = e.message
            null
        }
    }
    val p = prepared
    val remoteOn = p?.response?.remoteAllowed == true
    // Tell the view's banner which emails still have blocked images.
    val blocked = p != null && p.response.rendered.remoteImages && !remoteOn
    LaunchedEffect(images, item.id, blocked) { images?.setBlocked(item.id, blocked) }
    DisposableEffect(images, item.id) { onDispose { images?.setBlocked(item.id, false) } }
    if (p != null && p.response.rendered.plain) {
        PlainEmailBody(p.response.rendered.text, p.response.rendered.quotedText, item.id)
        return
    }
    error?.let { Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error) }
    val heights = remember(item.id, item.payload) { item.emailPayload()?.viewHeights.orEmpty() }
    // Until the email is prepared the view is a placeholder of its stable height (email.md, Rendering).
    InlineEmailView(api, item.id, "main", p?.body, remoteOn, heights, onPinch = { fullScreen = true })
    // One action row of constant height, so buttons appearing never move the thread.
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), verticalAlignment = Alignment.CenterVertically) {
        if (p?.quoted != null) {
            TextButton(onClick = { showQuoted = !showQuoted }) {
                Text(if (showQuoted) "Hide quoted text" else "Show quoted text", style = MaterialTheme.typography.labelMedium)
            }
        }
        TextButton(onClick = { fullScreen = true }, enabled = p != null) { Text("Full screen", style = MaterialTheme.typography.labelMedium) }
    }
    if (p?.quoted != null && showQuoted) InlineEmailView(api, item.id, "quoted", p.quoted, remoteOn, heights, onPinch = { fullScreen = true })
    if (p == null) return
    if (fullScreen) {
        Dialog(onDismissRequest = { fullScreen = false }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            Surface(Modifier.fillMaxSize()) {
                Column(Modifier.fillMaxSize()) {
                    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                        CloseIconButton({ fullScreen = false })
                        Text(subject, style = MaterialTheme.typography.titleSmall, maxLines = 1, modifier = Modifier.weight(1f))
                    }
                    val whole = if (p.quoted != null && showQuoted) {
                        p.body.replace("</body></html>", "") + p.quoted.substringAfter("<body>")
                    } else {
                        p.body
                    }
                    EmailWebView(whole, remoteOn, inline = false, heightPx = 0, onHeight = {}, onLink = { Links.tap(it, itemId = item.id) },
                        modifier = Modifier.fillMaxSize(), onLinkLongPress = { Links.longPress(it, itemId = item.id) })
                }
            }
        }
    }
}

/** The placeholder height of an email that was never measured. */
private val PlaceholderHeight = 180.dp

/** How long after the first measure the size settles, so image and font loads coalesce into one change. */
private const val SETTLE_MS = 1200L

/**
 * One inline web view with a stable height (email.md, Rendering). The list sees the outer height:
 * the height remembered for this email (this session, or stored in the core from an earlier render),
 * else a placeholder. The web view inside grows to its content at once, clipped by the outer box;
 * the outer height then changes once, animated, after the page settled, and afterwards only grows.
 * [document] null shows the placeholder before the email is prepared.
 */
@Composable
private fun InlineEmailView(
    api: Api, itemId: Long, part: String, document: String?, allowRemote: Boolean,
    stored: Map<String, ViewHeight>, onPinch: () -> Unit = {},
) {
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        val widthDp = maxWidth.value.toInt()
        val stateKey = "$itemId/$part"
        val reportKey = viewHeightKey(part, allowRemote)
        val remembered = remember(stateKey) {
            EmailRenderCache.height(stateKey, widthDp)
                ?: (stored[reportKey] ?: stored[viewHeightKey(part, false)])?.takeIf { it.w > 0 && it.h > 0 }?.let {
                    // Measured at another width: text reflows roughly in proportion.
                    if (kotlin.math.abs(it.w - widthDp) <= 24) it.h else it.h * it.w / widthDp.coerceAtLeast(1)
                }
        }
        var settled by remember(stateKey) { mutableStateOf((remembered ?: PlaceholderHeight.value.toInt()).dp) }
        var exact by remember(stateKey) { mutableStateOf(remembered != null) }
        var innerPx by remember(stateKey) { mutableStateOf(0) }
        // The CSS zoom that fits the content to this width (email.md, Fit to width), remembered with the height.
        var zoom by remember(stateKey, widthDp) {
            mutableStateOf(
                EmailRenderCache.zoom(stateKey, widthDp)
                    ?: (stored[reportKey] ?: stored[viewHeightKey(part, false)])?.takeIf { kotlin.math.abs(it.w - widthDp) <= 8 && it.z in 1..99 }?.let { it.z / 100f }
                    ?: 1f,
            )
        }
        val density = LocalDensity.current
        val innerDp = with(density) { innerPx.toDp() }
        val shown by animateDpAsState(settled, animationSpec = tween(220), label = "email height")
        val scope = rememberCoroutineScope()

        fun commit(h: Dp) {
            settled = h
            EmailRenderCache.setHeight(stateKey, widthDp, h.value.toInt())
            val z = if (zoom < 0.999f) (zoom * 100).toInt().coerceIn(1, 99) else 0
            scope.launch { runCatching { api.emailViewHeight(itemId, reportKey, widthDp, h.value.toInt(), z) } }
        }

        LaunchedEffect(stateKey, document) {
            if (document == null) return@LaunchedEffect
            snapshotFlow { innerPx }.first { it > 0 }
            delay(SETTLE_MS)
            val target = with(density) { innerPx.toDp() }
            // A remembered height only grows; a placeholder settles once to the real height.
            commit(if (exact) maxOf(settled, target) else target)
            exact = true
            snapshotFlow { innerPx }.collect { px ->
                val d = with(density) { px.toDp() }
                if (d > settled + 2.dp) commit(d)
            }
        }
        // A long email is capped and fades out, with Show more opening the full-screen viewer.
        val screenDp = with(density) { LocalWindowInfo.current.containerSize.height.toDp() }.value
        val cap = inlineEmailCapDp(screenDp).dp
        val capped = settled > cap
        Box(Modifier.fillMaxWidth().height(minOf(shown, cap)).clipToBounds().clip(RoundedCornerShape(8.dp)).background(Color.White)) {
            if (document != null) {
                EmailWebView(
                    document, allowRemote, inline = true, heightPx = innerPx,
                    onHeight = { if (it > innerPx) innerPx = it },
                    onLink = { Links.tap(it, itemId = itemId) },
                    onLinkLongPress = { Links.longPress(it, itemId = itemId) },
                    // Measured at its natural height: it starts tiny so the page is not stretched.
                    modifier = Modifier.fillMaxWidth().height(if (innerPx > 0) innerDp else 1.dp),
                    zoom = zoom,
                    onZoom = { z ->
                        // The page reloads scaled: its height is measured again from scratch.
                        zoom = z
                        innerPx = 0
                        EmailRenderCache.setZoom(stateKey, widthDp, z)
                    },
                    onPinch = onPinch,
                )
            }
            if (capped && document != null) {
                Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(72.dp)
                    .background(Brush.verticalGradient(listOf(Color.White.copy(alpha = 0f), Color.White))))
                TextButton(onClick = onPinch, modifier = Modifier.align(Alignment.BottomCenter)) { Text("Show more") }
            }
        }
    }
}
