package io.most.shared

import androidx.compose.foundation.background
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
    val labels: List<String> = emptyList(),
    val truncated: Boolean = false,
)

fun Item.emailPayload(): EmailPayload? =
    payload?.let { runCatching { MostJson.decodeFromJsonElement<EmailPayload>(it) }.getOrNull() }

@Composable
fun EmailBubble(api: Api, item: Item, threadSubject: String = "", onLeave: () -> Unit = {}) {
    val mine = item.fromMe
    val email = remember(item.id, item.payload) { item.emailPayload() } ?: EmailPayload(text = item.summary)
    val html = email.hasHtml && item.blobRef.isNotBlank()
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        Column(
            (if (html) Modifier.fillMaxWidth() else Modifier.sizeIn(maxWidth = 340.dp)).clip(RoundedCornerShape(14.dp))
                .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                .padding(horizontal = 10.dp, vertical = 6.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(if (mine) "You" else email.from.label.ifBlank { item.senderName }, style = MaterialTheme.typography.labelMedium,
                    fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.primary, modifier = Modifier.weight(1f, fill = false))
                if (email.starred) Text(" ★", style = MaterialTheme.typography.labelMedium, color = Color(0xFFE0A100))
                EmailActionsMenu(api, item.conversationId, item.id, starred = email.starred,
                    archived = "\\Inbox" !in email.labels, labelsOfTarget = email.labels, onLeave = onLeave)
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
                HtmlEmailBody(api, item, email.subject.ifBlank { threadSubject })
            } else {
                PlainEmailBody(email.text, email.quoted)
            }
            if (email.attachments.isNotEmpty()) {
                Text(email.attachments.joinToString(", ", prefix = "Attachments: ") { it.name.ifBlank { it.type } },
                    style = MaterialTheme.typography.labelSmall)
            }
            if (email.calendar) Text("Calendar invitation", style = MaterialTheme.typography.labelSmall)
            val meta = buildString {
                append(formatTime(item.ts, withTime = true))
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
private fun PlainEmailBody(text: String, quoted: String) {
    var link by remember { mutableStateOf<String?>(null) }
    var showQuoted by rememberSaveable { mutableStateOf(false) }
    LinkConfirmDialog(link) { link = null }
    if (text.isNotBlank()) Text(linkify(text) { link = it }) else Text("(no text)", fontStyle = FontStyle.Italic)
    if (quoted.isNotBlank()) {
        TextButton(onClick = { showQuoted = !showQuoted }) {
            Text(if (showQuoted) "Hide quoted text" else "Show quoted text", style = MaterialTheme.typography.labelMedium)
        }
        if (showQuoted) {
            Text(linkify(quoted) { link = it }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/**
 * An HTML email rendered inline on a light card (email.md, Rendering), as tall as its content, with
 * the quoted history collapsed, remote images behind a per-message choice, and a full-screen view.
 */
@Composable
private fun HtmlEmailBody(api: Api, item: Item, subject: String) {
    var allowRemote by rememberSaveable(item.id) { mutableStateOf(false) }
    var showQuoted by rememberSaveable(item.id) { mutableStateOf(false) }
    var fullScreen by remember(item.id) { mutableStateOf(false) }
    var link by remember { mutableStateOf<String?>(null) }
    var error by remember(item.id) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val prepared by produceState(EmailRenderCache.get("${item.id}/$allowRemote"), item.id, allowRemote) {
        value = try {
            prepareEmail(api, item.id, allowRemote)
        } catch (e: Exception) {
            error = e.message
            null
        }
    }
    LinkConfirmDialog(link) { link = null }
    val p = prepared
    val remoteOn = p?.response?.remoteAllowed == true
    if (p != null && p.response.rendered.plain) {
        PlainEmailBody(p.response.rendered.text, p.response.rendered.quotedText)
        return
    }
    if (p != null && p.response.rendered.remoteImages && !remoteOn) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Remote images blocked", style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            TextButton(onClick = { allowRemote = true }) { Text("Load", style = MaterialTheme.typography.labelMedium) }
            TextButton(onClick = {
                scope.launch {
                    runCatching { api.emailRemoteImages(item.id, true) }.onFailure { error = it.message }
                    allowRemote = true
                }
            }) { Text("Always for sender", style = MaterialTheme.typography.labelMedium) }
        }
    }
    error?.let { Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error) }
    if (p == null) {
        Text(item.summary, maxLines = 3)
        return
    }
    InlineEmailView(p.body, "${item.id}/main/$remoteOn", remoteOn) { link = it }
    if (p.quoted != null) {
        TextButton(onClick = { showQuoted = !showQuoted }) {
            Text(if (showQuoted) "Hide quoted text" else "Show quoted text", style = MaterialTheme.typography.labelMedium)
        }
        if (showQuoted) InlineEmailView(p.quoted, "${item.id}/quoted/$remoteOn", remoteOn) { link = it }
    }
    TextButton(onClick = { fullScreen = true }) { Text("Full screen", style = MaterialTheme.typography.labelMedium) }
    if (fullScreen) {
        Dialog(onDismissRequest = { fullScreen = false }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            Surface(Modifier.fillMaxSize()) {
                Column(Modifier.fillMaxSize()) {
                    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                        TextButton(onClick = { fullScreen = false }) { Text("Close") }
                        Text(subject, style = MaterialTheme.typography.titleSmall, maxLines = 1, modifier = Modifier.weight(1f))
                    }
                    val whole = if (p.quoted != null && showQuoted) {
                        p.body.replace("</body></html>", "") + p.quoted.substringAfter("<body>")
                    } else {
                        p.body
                    }
                    EmailWebView(whole, remoteOn, inline = false, heightPx = 0, onHeight = {}, onLink = { link = it },
                        modifier = Modifier.fillMaxSize())
                    LinkConfirmDialog(link) { link = null }
                }
            }
        }
    }
}

/** One inline web view, sized to its content; its height is remembered across recompositions. */
@Composable
private fun InlineEmailView(document: String, key: String, allowRemote: Boolean, onLink: (String) -> Unit) {
    var heightPx by remember(key) { mutableStateOf(EmailRenderCache.height(key)) }
    val density = LocalDensity.current
    val height = if (heightPx > 0) with(density) { heightPx.toDp() } else 24.dp
    EmailWebView(
        document, allowRemote, inline = true, heightPx = heightPx,
        onHeight = { if (it != heightPx) { heightPx = it; EmailRenderCache.setHeight(key, it) } },
        onLink = onLink,
        modifier = Modifier.fillMaxWidth().height(height).clip(RoundedCornerShape(8.dp)),
    )
}
