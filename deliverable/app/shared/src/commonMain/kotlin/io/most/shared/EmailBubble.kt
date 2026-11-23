package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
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

/** The full email in a sandboxed web view; remote loads only when [allowRemote]. */
@Composable
expect fun EmailHtmlView(html: String, allowRemote: Boolean, modifier: Modifier)

@Serializable
data class EmailHtml(val html: String = "", val remoteImages: Boolean = false)

suspend fun Api.emailHtml(itemId: Long, allowRemote: Boolean): EmailHtml =
    client.request("email.html", buildJsonObject { put("item_id", itemId); put("allow_remote", allowRemote) })

fun Item.emailPayload(): EmailPayload? =
    payload?.let { runCatching { MostJson.decodeFromJsonElement<EmailPayload>(it) }.getOrNull() }

@Composable
fun EmailBubble(api: Api, item: Item, threadSubject: String = "", onLeave: () -> Unit = {}) {
    val mine = item.fromMe
    val email = remember(item.id, item.payload) { item.emailPayload() } ?: EmailPayload(text = item.summary)
    var showQuoted by rememberSaveable(item.id) { mutableStateOf(false) }
    var showFull by remember(item.id) { mutableStateOf(false) }
    if (showFull) FullEmailDialog(api, item, email.subject.ifBlank { threadSubject }) { showFull = false }
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        Column(
            Modifier.sizeIn(maxWidth = 340.dp).clip(RoundedCornerShape(14.dp))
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
            if (email.text.isNotBlank()) Text(email.text) else Text("(no text)", fontStyle = FontStyle.Italic)
            if (email.quoted.isNotBlank()) {
                TextButton(onClick = { showQuoted = !showQuoted }, modifier = Modifier.padding(0.dp)) {
                    Text(if (showQuoted) "Hide quoted text" else "Show quoted text", style = MaterialTheme.typography.labelMedium)
                }
                if (showQuoted) {
                    Text(email.quoted, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (email.attachments.isNotEmpty()) {
                Text(email.attachments.joinToString(", ", prefix = "Attachments: ") { it.name.ifBlank { it.type } },
                    style = MaterialTheme.typography.labelSmall)
            }
            if (email.calendar) Text("Calendar invitation", style = MaterialTheme.typography.labelSmall)
            if (email.hasHtml && item.blobRef.isNotBlank()) {
                TextButton(onClick = { showFull = true }) { Text("View full email", style = MaterialTheme.typography.labelMedium) }
            }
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

@Composable
private fun FullEmailDialog(api: Api, item: Item, subject: String, onClose: () -> Unit) {
    var allowRemote by remember(item.id) { mutableStateOf(false) }
    var error by remember(item.id) { mutableStateOf<String?>(null) }
    val content by produceState<EmailHtml?>(null, item.id, allowRemote) {
        value = try {
            api.emailHtml(item.id, allowRemote)
        } catch (e: Exception) {
            error = e.message
            null
        }
    }
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.fillMaxSize()) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    TextButton(onClick = onClose) { Text("Close") }
                    Text(subject, style = MaterialTheme.typography.titleSmall, maxLines = 1, modifier = Modifier.weight(1f))
                }
                val c = content
                if (c?.remoteImages == true && !allowRemote) {
                    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                        Text("Remote images are blocked.", style = MaterialTheme.typography.bodySmall, modifier = Modifier.weight(1f))
                        TextButton(onClick = { allowRemote = true }) { Text("Load remote images") }
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
                if (c != null) EmailHtmlView(c.html, allowRemote, Modifier.fillMaxSize())
            }
        }
    }
}
