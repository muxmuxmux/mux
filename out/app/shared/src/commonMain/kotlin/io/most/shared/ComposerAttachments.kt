package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable

internal data class ComposerAttachment(
    val id: Long,
    val source: PickSource,
    val file: PickedFile,
    val kind: String,
    val clipboard: ClipboardImage? = null,
    val unconfirmed: Boolean = false,
)

internal class ComposerAttachments(val route: ComposerAttachmentRoute?) {
    var files by mutableStateOf(emptyList<ComposerAttachment>())
        private set
    var busy by mutableStateOf(false)
    var immediate = false
    var previewSubmission = false
    var recoverable by mutableStateOf<ComposerAttachmentRecovery?>(null)
    var restoreQuote: ((String?) -> Unit)? = null
    var error by mutableStateOf<String?>(null)
    var unconfirmedText by mutableStateOf<String?>(null)
    var submit: (suspend (List<ComposerAttachment>, String) -> ComposerAttachmentResult)? = null
    var startedConversationId: Long? = null
        private set
    private var resolvedRoute: ComposerAttachmentRoute? = null
    private var nextId = 0L

    fun add(source: PickSource, file: PickedFile, kind: String, clipboard: ClipboardImage? = null) {
        files = files + ComposerAttachment(++nextId, source, file, kind, clipboard)
    }

    fun remove(id: Long) {
        val entry = files.firstOrNull { it.id == id } ?: return
        entry.clipboard?.discard()
        files = files.filterNot { it.id == id }
        if (!busy) error = null
    }

    fun markUnconfirmed(id: Long) {
        files = files.map { if (it.id == id) it.copy(unconfirmed = true) else it }
    }

    fun detach(batch: List<ComposerAttachment>) {
        val ids = batch.mapTo(HashSet()) { it.id }
        files = files.filterNot { it.id in ids }
    }

    fun restore(recovery: ComposerAttachmentRecovery) {
        files = recovery.files + files
        recoverable = null
        restoreQuote?.invoke(recovery.quote)
    }

    fun discard() {
        recoverable?.files?.forEach { it.clipboard?.discard() }
        recoverable = null
        restoreQuote = null
        files.forEach { it.clipboard?.discard() }
        files = emptyList()
        submit = null
    }

    fun bindStartedConversation(id: Long) {
        val target = route ?: return
        startedConversationId = id
        resolvedRoute = ComposerAttachmentRoute(id, target.account, target.network)
    }

    fun belongsTo(target: ComposerAttachmentRoute?): Boolean = target == route || target != null && target == resolvedRoute
}

internal class ComposerAttachmentOwner {
    private var draft = ComposerAttachments(null)
    fun select(route: ComposerAttachmentRoute?): ComposerAttachments {
        if (!draft.belongsTo(route)) draft = ComposerAttachments(route)
        return draft
    }
}

internal val LocalComposerAttachments = compositionLocalOf<ComposerAttachments?> { null }

// Numbered items are keyed by the exact destination, even when the selected target has no chat yet.
@Serializable
internal data class ComposerAttachmentRoute(
    val chat: Long?, val account: String, val network: String, val identity: Long = 0, val address: String = "",
)

/** A camera result can outlive the original Android composition. Keep its exact draft destination. */
@Serializable
internal data class ComposerCameraCapture(
    val route: ComposerAttachmentRoute,
    val activeProfile: String,
    val scopeId: String?,
    val photo: PickedFile? = null,
) {
    fun draftFor(
        current: ComposerAttachments?, original: ComposerAttachments?, active: String, scope: String?,
    ): ComposerAttachments? = current?.takeIf {
        it.route == route && activeProfile == active && scopeId == scope && (original == null || original === it)
    }
}

internal fun ReplyTarget?.attachmentRouteKey(): ComposerAttachmentRoute? = when (this) {
    is ReplyTarget.Existing -> ComposerAttachmentRoute(channel.id, channel.accountId, channel.network)
    is ReplyTarget.New -> ComposerAttachmentRoute(null, option.accountId, option.network, option.identityId, option.address)
    else -> null
}

internal data class ComposerAttachmentRecovery(val files: List<ComposerAttachment>, val text: String, val quote: String?)

internal data class ComposerAttachmentResult(
    val accepted: Int = 0,
    val textItem: Item? = null,
    val error: String? = null,
    val textUnconfirmed: Boolean = false,
    val unconfirmedFile: Long? = null,
    val quote: String? = null,
)

private fun rejectedBeforeQueue(e: Exception): Boolean {
    if (e !is CoreError) return false
    if (e.code == NotQueued) return true
    val message = e.message.orEmpty().lowercase()
    return message == "the file is empty" || message.startsWith("the file cannot be read") ||
        message.startsWith("this chat does not take") || message.startsWith("this chat takes") ||
        "mb is larger than the maximum" in message || message.startsWith("unknown media kind") ||
        message == "granite supports text chat without attachments" ||
        message.startsWith("choose a photo or file") || message.startsWith("choose an attachment with a valid name") ||
        message == "mux is still replying; stop it or wait" || message == "nothing to send"
}

/** One explicit send adds items to the original timeline in order and stops at the first rejection. */
internal suspend fun submitComposerAttachments(
    destination: Long,
    files: List<Pair<ComposerAttachment, MediaKind>>,
    text: String,
    reply: String?,
    textAfterFiles: Boolean,
    current: () -> Boolean,
    sendFile: suspend (ComposerAttachment, String, String?) -> Item,
    sendText: suspend (String) -> Item,
    onAccepted: (ComposerAttachment) -> Unit,
    onUnconfirmed: (ComposerAttachment) -> Unit,
): ComposerAttachmentResult {
    val captionIndex = if (textAfterFiles || text.isEmpty()) -1 else files.indexOfFirst { it.second.caption }
    var accepted = 0
    var textItem: Item? = null
    fun error(detail: String, uncertainText: Boolean = false, uncertainFile: Long? = null) = ComposerAttachmentResult(accepted, textItem,
        if (accepted == 0) detail else "Submitted $accepted of ${files.size} attachments. $detail", uncertainText, uncertainFile, quote = reply)
    fun Item.acceptedHere(): Boolean = id > 0 && conversationId == destination
    for ((index, pair) in files.withIndex()) {
        if (!current()) return error("The chat changed before all attachments were submitted.")
        val entry = pair.first
        val caption = text.takeIf { index == captionIndex }.orEmpty()
        try {
            val item = sendFile(entry, caption, reply.takeIf { index == 0 })
            if (!item.acceptedHere()) {
                onUnconfirmed(entry)
                return error("Couldn’t confirm the attachment. Check the conversation before sending it again.", caption.isNotEmpty(), entry.id)
            }
            accepted++
            if (caption.isNotEmpty()) textItem = item
            onAccepted(entry)
        } catch (e: Exception) {
            e.rethrowCancellation()
            if (rejectedBeforeQueue(e)) return error(e.message ?: "The attachment was rejected.")
            onUnconfirmed(entry)
            return error("Couldn’t confirm the attachment. Check the conversation before sending it again.", caption.isNotEmpty(), entry.id)
        }
    }
    if (text.isNotEmpty() && captionIndex < 0) {
        if (!current()) return error("The chat changed before the accompanying text was submitted.")
        try {
            val item = sendText(text)
            if (!item.acceptedHere()) return error("Couldn’t confirm the accompanying text. Check the conversation before sending again.", true)
            textItem = item
        } catch (e: Exception) {
            e.rethrowCancellation()
            if (rejectedBeforeQueue(e)) return error(e.message ?: "The accompanying text was rejected.")
            return error("Couldn’t confirm the accompanying text. Check the conversation before sending again.", true)
        }
    }
    return ComposerAttachmentResult(accepted, textItem, quote = reply)
}

@Composable
internal fun ComposerAttachmentStrip(draft: ComposerAttachments, enabled: Boolean) {
    if (draft.files.isEmpty()) return
    LazyRow(Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 3.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        items(draft.files, key = { it.id }) { entry ->
            Surface(shape = RoundedCornerShape(12.dp), color = MaterialTheme.colorScheme.surfaceVariant) {
                Row(Modifier.padding(start = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(44.dp).clip(RoundedCornerShape(8.dp)), contentAlignment = Alignment.Center) {
                        when (val preview = rememberPickedPreview(entry.file, 144)) {
                            is ContentLoad.Ready -> Image(preview.content, contentDescription = null,
                                contentScale = ContentScale.Crop, modifier = Modifier.matchParentSize())
                            ContentLoad.Loading -> ContentLoadingIndicator("Loading attachment preview")
                            ContentLoad.Unavailable -> Icon(Glyphs.Attach, contentDescription = null, modifier = Modifier.size(20.dp))
                        }
                    }
                    Column(Modifier.widthIn(max = 148.dp).padding(horizontal = 6.dp)) {
                        Text(entry.file.name, style = MaterialTheme.typography.labelMedium, maxLines = 2,
                            overflow = TextOverflow.Ellipsis)
                        if (entry.unconfirmed) Text("Unconfirmed", style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.error)
                    }
                    IconButton(enabled = enabled, onClick = { draft.remove(entry.id) }) {
                        Icon(Glyphs.Close, contentDescription = "Remove ${entry.file.name}", modifier = Modifier.size(18.dp))
                    }
                }
            }
        }
    }
}
