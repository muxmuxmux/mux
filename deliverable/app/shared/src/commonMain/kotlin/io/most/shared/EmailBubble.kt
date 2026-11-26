package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalWindowInfo
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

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
fun EmailBubble(
    api: Api,
    item: Item,
    reveal: TimeReveal,
    threadSubject: String = "",
    showSender: Boolean = false,
    onLeave: () -> Unit = {},
    images: RemoteImagesScope? = null,
    onMarkedUnread: (UnreadAction) -> Unit = {},
) {
    val email = remember(item.id, item.payload) { item.emailPayload() } ?: EmailPayload(text = item.summary)
    val hasHtml = email.hasHtml && item.blobRef.isNotBlank()
    val subject = email.subject.trim()
    val replyHook = LocalEmailReply.current
    var replyDialog by remember(item.id) { mutableStateOf<EmailReplyTarget?>(null) }
    val menuOpen = remember(item.id) { mutableStateOf(false) }
    var info by remember(item.id) { mutableStateOf(false) }
    var readerOpen by remember(item.id) { mutableStateOf(false) }
    var showQuoted by rememberSaveable(item.id) { mutableStateOf(false) }
    val allowRemote = images?.loadOnce == true
    val approvals = images?.version ?: 0
    val preparation = if (hasHtml) key(item.id, allowRemote, approvals) {
        val result by produceState(EmailRenderCache.get("${item.id}/$allowRemote")?.let { Result.success(it) }) {
            value = try {
                Result.success(prepareEmail(api, item.id, allowRemote))
            } catch (e: Exception) {
                e.rethrowCancellation()
                Result.failure(e)
            }
        }
        result
    } else null
    val prepared = preparation?.getOrNull()
    val rendered = prepared?.response?.rendered
    val remoteOn = prepared?.response?.remoteAllowed == true
    val blocked = rendered?.remoteImages == true && !remoteOn
    if (hasHtml) {
        LaunchedEffect(images, item.id, blocked) { images?.setBlocked(item.id, blocked) }
        DisposableEffect(images, item.id) { onDispose { images?.setBlocked(item.id, false) } }
    }

    val readerReady = hasHtml && preparation != null
    val sender = email.from.label.ifBlank { item.senderName }
    val account = accountLabel(LocalAccounts.current, item.accountId)
    fun openMenu() { menuOpen.value = true }

    RevealRow(reveal, item.ts, item.accountId.substringBefore(':'), account) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = if (item.fromMe) Alignment.End else Alignment.Start) {
            if (showSender && !item.fromMe && sender.isNotBlank()) {
                Text(sender, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
                    color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(start = 10.dp, top = 4.dp, bottom = 2.dp))
            }
            Box {
                Column(
                    (if (hasHtml) Modifier.fillMaxWidth() else Modifier.sizeIn(maxWidth = 300.dp))
                        .clip(RoundedCornerShape(16.dp))
                        .background(if (item.fromMe) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                        .combinedClickable(onClick = {}, onLongClickLabel = "Email actions", onLongClick = ::openMenu)
                        .then(if (readerReady) Modifier.semantics {
                            customActions = listOf(CustomAccessibilityAction("Open email") { readerOpen = true; true })
                        } else Modifier),
                ) {
                    val unsubscribe = LocalUnsubscribeChip.current?.takeIf { it.first == item.id && !item.fromMe }
                    if (subject.isNotBlank() || email.starred || unsubscribe != null) {
                        Row(Modifier.padding(horizontal = 10.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                            if (subject.isNotBlank()) {
                                Text(subject, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold,
                                    maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                            }
                            if (email.starred) Text("★", style = MaterialTheme.typography.labelMedium,
                                color = Color(0xFFE0A100), modifier = Modifier.padding(start = if (subject.isNotBlank()) 6.dp else 0.dp))
                            unsubscribe?.let { (_, ask) -> UnsubscribeChip(ask) }
                        }
                    }
                    if (hasHtml) {
                        val cap = inlineEmailHeight()
                        if (preparation != null && (rendered == null || rendered.plain)) {
                            // Raw MIME can be evicted independently of its stored plain text.
                            Box(Modifier.fillMaxWidth().height(cap).clipToBounds()) {
                                Column(Modifier.padding(horizontal = 10.dp, vertical = 6.dp)) {
                                    PlainEmailBody(rendered?.text ?: email.text, "", item.id)
                                }
                                TextButton(onClick = { readerOpen = true }, modifier = Modifier.align(Alignment.BottomEnd)
                                    .background(if (item.fromMe) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)) {
                                    Text("Open email")
                                }
                            }
                        } else {
                            InlineEmailView(api, item.id, "main", prepared?.body, remoteOn, email.viewHeights, cap,
                                onOpen = { readerOpen = true }, onLongPress = ::openMenu)
                            prepared?.quoted?.takeIf { showQuoted }?.let { quoted ->
                                InlineEmailView(api, item.id, "quoted", quoted, remoteOn, email.viewHeights, cap,
                                    onOpen = { readerOpen = true }, onLongPress = ::openMenu)
                            }
                        }
                    } else {
                        Column(Modifier.padding(horizontal = 10.dp, vertical = 6.dp)) {
                            PlainEmailBody(email.text, email.quoted, item.id)
                        }
                    }
                    if (email.attachments.isNotEmpty() || email.calendar || item.fromMe || item.edited) {
                        Column(Modifier.padding(horizontal = 10.dp, vertical = 6.dp)) {
                            if (email.attachments.isNotEmpty()) EmailAttachmentCards(api, item.id)
                            if (email.calendar) Text("Calendar invitation", style = MaterialTheme.typography.labelSmall)
                            BubbleMeta(item)
                        }
                    }
                }
                EmailActionsMenu(
                    api, item.conversationId, item.id, starred = email.starred,
                    archived = "\\Inbox" !in email.labels, labelsOfTarget = email.labels, onLeave = onLeave,
                    onReply = { all ->
                        val target = EmailReplyTarget(item.id, item.conversationId, all,
                            label = if (all) (listOf(email.from) + email.to + email.cc).joinToString(", ") { it.label } else email.from.label,
                            subject = subject)
                        if (replyHook != null) replyHook(target) else replyDialog = target
                    },
                    openState = menuOpen,
                    onMarkedUnread = onMarkedUnread,
                    receiveOnly = item.accountId.substringBefore(':') in ReceiveOnlyEmailNetworks,
                    modifier = Modifier.align(Alignment.TopEnd),
                ) { dismiss ->
                    if (readerReady) {
                        DropdownMenuItem(text = { Text("Open email") }, onClick = { dismiss(); readerOpen = true })
                    }
                    if (prepared?.quoted != null) {
                        DropdownMenuItem(text = { Text(if (showQuoted) "Hide quoted text" else "Show quoted text") },
                            onClick = { dismiss(); showQuoted = !showQuoted })
                    }
                    DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Info), text = { Text("Info") },
                        onClick = { dismiss(); info = true })
                }
            }
        }
    }

    replyDialog?.let { EmailComposeDialog(api, it, onDismiss = { replyDialog = null }) }
    if (info) {
        MessageInfoDialog(item.copy(senderName = sender), onDismiss = { info = false }) {
            if (subject.isNotEmpty()) Text("Subject: $subject")
            if (email.to.isNotEmpty()) Text("To: ${email.to.joinToString(", ") { it.label }}")
            if (email.cc.isNotEmpty()) Text("Cc: ${email.cc.joinToString(", ") { it.label }}")
        }
    }
    if (readerOpen && readerReady) {
        EmailReader(item.id, subject.ifBlank { threadSubject }, prepared, email, showQuoted, onClose = { readerOpen = false })
    }
}

/** Plain text with clickable links and the quoted history behind a control. */
@Composable
private fun PlainEmailBody(text: String, quoted: String, itemId: Long) {
    var showQuoted by rememberSaveable(itemId) { mutableStateOf(false) }
    if (text.isNotBlank()) LinkText(remember(text) { linkify(text) }, itemId = itemId) else Text("(no text)", fontStyle = FontStyle.Italic)
    if (quoted.isNotBlank()) {
        TextButton(onClick = { showQuoted = !showQuoted }) {
            Text(if (showQuoted) "Hide quoted text" else "Show quoted text", style = MaterialTheme.typography.labelMedium)
        }
        if (showQuoted) {
            LinkText(remember(quoted) { linkify(quoted) }, style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant, itemId = itemId)
        }
    }
}

@Composable
private fun EmailReader(
    itemId: Long, subject: String, prepared: PreparedEmail?, email: EmailPayload, showQuoted: Boolean, onClose: () -> Unit,
) {
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.fillMaxSize()) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    CloseIconButton(onClose)
                    Text(subject, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f))
                }
                val rendered = prepared?.response?.rendered
                if (prepared != null && rendered?.plain == false) {
                    val whole = if (prepared.quoted != null && showQuoted) {
                        prepared.body.replace("</body></html>", "") + prepared.quoted.substringAfter("<body>")
                    } else {
                        prepared.body
                    }
                    EmailWebView(whole, prepared.response.remoteAllowed, inline = false, heightPx = 0, onHeight = {},
                        onLink = { Links.tap(it, itemId = itemId) }, modifier = Modifier.fillMaxSize(),
                        onLinkLongPress = { Links.longPress(it, itemId = itemId) })
                } else {
                    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp)) {
                        PlainEmailBody(rendered?.text ?: email.text, rendered?.quotedText ?: email.quoted, itemId)
                    }
                }
            }
        }
    }
}

@Composable
private fun inlineEmailHeight(): Dp {
    val screenDp = with(LocalDensity.current) { LocalWindowInfo.current.containerSize.height.toDp() }.value
    return inlineEmailCapDp(screenDp).dp
}

/** Keep the preview's viewport fixed while the web engine reports overflow and a fitted scale. */
@Composable
private fun InlineEmailView(
    api: Api,
    itemId: Long,
    part: String,
    document: String?,
    allowRemote: Boolean,
    stored: Map<String, ViewHeight>,
    height: Dp,
    onOpen: () -> Unit,
    onLongPress: () -> Unit,
) {
    BoxWithConstraints(Modifier.fillMaxWidth().height(height).clipToBounds().background(Color.White)) {
        val widthDp = maxWidth.value.toInt()
        val heightPx = with(LocalDensity.current) { height.roundToPx() }
        val reportKey = viewHeightKey(part, allowRemote)
        val stateKey = "$itemId/$reportKey"
        val storedFit = stored[reportKey]?.takeIf { kotlin.math.abs(it.w - widthDp) <= 8 && it.z in 1..99 }
        var zoom by remember(stateKey, widthDp) {
            mutableStateOf(EmailRenderCache.zoom(stateKey, widthDp) ?: storedFit?.let { it.z / 100f } ?: 1f)
        }
        var measuredPx by remember(stateKey, widthDp, document) { mutableIntStateOf(0) }
        val measuredDp = with(LocalDensity.current) { measuredPx.toDp() }.value.toInt()
        val fitted = measuredPx > 0
        val zoomPercent = (zoom * 100).toInt().coerceIn(1, 99)
        LaunchedEffect(stateKey, widthDp, fitted, zoom) {
            if (!fitted || widthDp <= 0 || measuredDp <= 0 || zoom >= 0.999f || storedFit?.z == zoomPercent) return@LaunchedEffect
            try {
                api.emailViewHeight(itemId, reportKey, widthDp, measuredDp, zoomPercent)
            } catch (e: Exception) {
                e.rethrowCancellation()
            }
        }

        if (document != null) {
            EmailWebView(
                document, allowRemote, inline = true, heightPx = heightPx,
                onHeight = { measuredPx = it },
                onLink = { Links.tap(it, itemId = itemId) },
                onLinkLongPress = { Links.longPress(it, itemId = itemId) },
                modifier = Modifier.fillMaxSize(),
                zoom = zoom,
                onZoom = { z ->
                    zoom = z
                    measuredPx = 0
                    EmailRenderCache.setZoom(stateKey, widthDp, z)
                },
                onPinch = onOpen,
                onBodyLongPress = onLongPress,
            )
        }
        if (document != null && measuredPx > heightPx + 2) {
            Box(Modifier.align(Alignment.BottomCenter).fillMaxWidth().height(72.dp)
                .background(Brush.verticalGradient(listOf(Color.White.copy(alpha = 0f), Color.White))))
            TextButton(onClick = onOpen, modifier = Modifier.align(Alignment.BottomCenter)) { Text("Show more") }
        }
    }
}
