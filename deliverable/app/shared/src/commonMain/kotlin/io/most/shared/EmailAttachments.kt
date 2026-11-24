package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Email attachments (email.md, Attachments): one card each under the body; nothing downloads until
// tapped, and previews come only from MIME already on the device.

@Serializable
data class EmailAttachmentInfo(
    val part: String,
    val name: String = "",
    val type: String = "",
    val size: Long = 0,
    val contentId: String = "",
    val cached: Boolean = false,
    val path: String = "",
)

suspend fun Api.emailAttachments(itemId: Long): List<EmailAttachmentInfo> =
    client.request("email.attachments", buildJsonObject { put("item_id", itemId) })

/** One attachment as a local file; with [preview], only from the cached MIME and never downloaded. */
suspend fun Api.emailAttachment(itemId: Long, part: String, preview: Boolean = false): EmailAttachmentInfo =
    client.request("email.attachment", buildJsonObject { put("item_id", itemId); put("part", part); put("preview", preview) })

/** What can be done with a downloaded attachment, through the platform. */
interface AttachmentActions {
    fun open(path: String, mime: String)
    fun openWith(path: String, mime: String)
    fun share(path: String, mime: String, name: String)
    suspend fun saveToDownloads(path: String, mime: String, name: String)
}

@Composable
expect fun rememberAttachmentActions(onError: (String) -> Unit, onDone: (String) -> Unit): AttachmentActions

/** The first page of a PDF, or null when it cannot be rendered. */
expect fun loadPdfFirstPage(path: String, maxSize: Int): ImageBitmap?

/** A short label for a file type: its extension, else the MIME subtype. */
fun fileTypeLabel(name: String, mime: String): String {
    val ext = name.substringAfterLast('.', "").takeIf { it.isNotBlank() && it.length <= 5 && it != name }
    return (ext ?: mime.substringAfter('/').substringBefore(';').substringAfterLast('.').take(4)).uppercase().ifBlank { "FILE" }
}

private fun typeColor(mime: String): Color = when {
    mime.startsWith("image/") -> Color(0xFF2E9E5B)
    mime == "application/pdf" -> Color(0xFFD93025)
    mime.contains("word") || mime.contains("document") -> Color(0xFF1A73E8)
    mime.contains("sheet") || mime.contains("excel") || mime.contains("csv") -> Color(0xFF188038)
    mime.contains("zip") || mime.contains("compressed") -> Color(0xFF795548)
    else -> Color(0xFF5F6368)
}

/** The attachment cards of one email. */
@Composable
fun EmailAttachmentCards(api: Api, itemId: Long) {
    val list by produceState<List<EmailAttachmentInfo>>(emptyList(), itemId) {
        value = try { api.emailAttachments(itemId) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    if (list.isEmpty()) return
    Column(Modifier.fillMaxWidth().padding(top = 4.dp)) {
        for (a in list) AttachmentCard(api, itemId, a)
    }
}

@Composable
private fun AttachmentCard(api: Api, itemId: Long, initial: EmailAttachmentInfo) {
    var info by remember(itemId, initial.part) { mutableStateOf(initial) }
    var progress by remember(itemId, initial.part) { mutableStateOf<Pair<Long, Long>?>(null) }
    var error by remember(itemId, initial.part) { mutableStateOf<String?>(null) }
    var status by remember(itemId, initial.part) { mutableStateOf<String?>(null) }
    var menu by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val actions = rememberAttachmentActions(onError = { error = it }, onDone = { status = it })
    val name = info.name.ifBlank { "attachment" }

    // Progress events while this attachment downloads.
    LaunchedEffect(itemId, info.part) {
        api.client.events.collect { evt ->
            if (evt.type() == "email.attachment.progress" && evt.long("item_id") == itemId &&
                (evt["part"] as? JsonPrimitive)?.content == info.part
            ) {
                progress = (evt.long("bytes") ?: 0L) to (evt.long("total") ?: 0L)
            }
        }
    }
    // A preview only from MIME already on the device (never a download).
    val preview by produceState<ImageBitmap?>(null, itemId, info.part, info.cached) {
        val previewable = info.type.startsWith("image/") || info.type == "application/pdf"
        if (!info.cached || !previewable || info.size > 10L * 1024 * 1024) return@produceState
        value = try {
            val local = api.emailAttachment(itemId, info.part, preview = true)
            info = info.copy(path = local.path)
            withContext(Dispatchers.Default) {
                if (local.type == "application/pdf") loadPdfFirstPage(local.path, 320) else loadImageFile(local.path, 320)
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
            null
        }
    }

    fun withFile(then: (String) -> Unit) {
        val path = info.path
        if (path.isNotBlank()) {
            then(path)
            return
        }
        scope.launch {
            error = null
            progress = 0L to info.size
            try {
                val local = api.emailAttachment(itemId, info.part)
                info = info.copy(path = local.path, size = local.size)
                then(local.path)
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message ?: "Download failed"
            }
            progress = null
        }
    }

    Column(
        Modifier.fillMaxWidth().padding(vertical = 3.dp).clip(RoundedCornerShape(10.dp))
            .background(MaterialTheme.colorScheme.surface)
            .combinedClickable(onClick = {
                // An image opens the media viewer (views.md "Media viewer"); other files the system app.
                withFile {
                    when {
                        info.type.startsWith("image/") -> MediaViewerState.openFile(it, info.type, info.name)
                        fileKind(info.type, info.name) == FileKind.Pdf -> DocumentViewerState.pdf = it to info.name
                        else -> actions.open(it, info.type)
                    }
                }
            }, onLongClick = { menu = true })
            .padding(8.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            val img = preview
            if (img != null) {
                Image(img, contentDescription = name, contentScale = ContentScale.Crop,
                    modifier = Modifier.size(48.dp).clip(RoundedCornerShape(6.dp)))
            } else {
                Box(Modifier.size(48.dp).clip(RoundedCornerShape(6.dp)).background(typeColor(info.type)), contentAlignment = Alignment.Center) {
                    Text(fileTypeLabel(name, info.type), color = Color.White, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.Bold)
                }
            }
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text(name, style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text(status ?: formatSize(info.size), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Box {
                MoreIconButton({ menu = true })
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Download), text = { Text("Save to Downloads") }, onClick = {
                        menu = false
                        withFile { path -> scope.launch { actions.saveToDownloads(path, info.type, name) } }
                    })
                    DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Share), text = { Text("Share") }, onClick = { menu = false; withFile { actions.share(it, info.type, name) } })
                    DropdownMenuItem(leadingIcon = menuIcon(Glyphs.OpenExternal), text = { Text("Open with") }, onClick = { menu = false; withFile { actions.openWith(it, info.type) } })
                }
            }
        }
        progress?.let { (done, total) ->
            if (total > 0) LinearProgressIndicator(progress = { (done.toFloat() / total).coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth().padding(top = 4.dp))
            else LinearProgressIndicator(modifier = Modifier.fillMaxWidth().padding(top = 4.dp))
        }
        error?.let { Text(it, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error) }
    }
}
