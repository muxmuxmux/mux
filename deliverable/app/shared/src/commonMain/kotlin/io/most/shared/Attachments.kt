package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The composer's attachment, emoji and voice buttons and their sheets (views.md "Attachments and
// emoji"). Screens add them with one call to ComposerMediaButtons.

suspend fun Api.sendMedia(conversationId: Long, kind: String, file: PickedFile, caption: String = "", replyTo: String? = null): Item =
    client.request("channel.send_media", buildJsonObject {
        put("conversation_id", conversationId); put("kind", kind); put("path", file.path); put("mime", file.mime)
        put("name", file.name); put("caption", caption)
        if (!replyTo.isNullOrBlank()) put("reply_to", replyTo)
        if (file.width > 0) put("width", file.width)
        if (file.height > 0) put("height", file.height)
        if (file.durationMs > 0) put("duration_ms", file.durationMs)
        if (file.waveform.isNotEmpty()) put("waveform", JsonArray(file.waveform.map { JsonPrimitive(it) }))
    })

suspend fun Api.sendLocation(conversationId: Long, lat: Double, lng: Double, name: String = ""): Item =
    client.request("channel.send_location", buildJsonObject {
        put("conversation_id", conversationId); put("lat", lat); put("lng", lng); put("name", name)
    })

suspend fun Api.recentStickers(): List<Item> = client.request("media.recent_stickers", buildJsonObject { put("limit", 48) })

/** The kind a picked file is sent as, or null when the network takes none that fits. */
fun sendKind(source: PickSource, file: PickedFile, media: MediaFeatures): String? {
    val m = file.mime
    fun ok(kind: String) = media.kinds[kind]?.let { it.takes(m) || it.mimeTypes.isEmpty() } == true
    return when (source) {
        PickSource.Camera -> "image".takeIf { ok(it) }
        PickSource.Gallery -> when {
            m == "image/gif" && ok("gif") -> "gif"
            m.startsWith("video/") -> "video".takeIf { ok(it) }
            m.startsWith("image/") -> "image".takeIf { ok(it) }
            else -> null
        } ?: "file".takeIf { ok(it) }
        PickSource.File, PickSource.Contact, PickSource.Event -> "file".takeIf { media.kinds.containsKey(it) }
    }
}

/** Reads coordinates from "48.14, 17.10", a geo: URI or a pasted map link; null when there are none. */
fun parseLatLng(text: String): Pair<Double, Double>? {
    val patterns = listOf(
        Regex("!3d(-?\\d+(?:\\.\\d+)?)!4d(-?\\d+(?:\\.\\d+)?)"),
        Regex("(-?\\d{1,2}(?:\\.\\d+)?)\\s*,\\s*(-?\\d{1,3}(?:\\.\\d+)?)"),
    )
    for (re in patterns) {
        val m = re.find(text) ?: continue
        val lat = m.groupValues[1].toDoubleOrNull() ?: continue
        val lng = m.groupValues[2].toDoubleOrNull() ?: continue
        if (lat in -90.0..90.0 && lng in -180.0..180.0 && !(lat == 0.0 && lng == 0.0)) return lat to lng
    }
    return null
}

private fun formatDuration(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    return "${s / 60}:${(s % 60).toString().padStart(2, '0')}"
}

private sealed interface Pending {
    data class File(val source: PickSource, val file: PickedFile, val kind: String) : Pending
    data object Location : Pending
    data object Stickers : Pending
    data object Recording : Pending
    data object Emoji : Pending
}

/**
 * The attachment, emoji and microphone buttons of a composer, with every sheet and dialog they open.
 * [conversationId] null (a chat not started yet) leaves only the emoji button.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComposerMediaButtons(
    api: Api,
    conversationId: Long?,
    features: ChatFeatures,
    onInsertText: (String) -> Unit,
    replyTo: () -> String? = { null },
    onSent: () -> Unit = {},
    onError: (String?) -> Unit,
) {
    val scope = rememberCoroutineScope()
    var sheet by remember { mutableStateOf(false) }
    var pending by remember { mutableStateOf<Pending?>(null) }
    var sending by remember { mutableStateOf(false) }
    val media = features.media ?: MediaFeatures()
    val canAttach = conversationId != null && (media.kinds.isNotEmpty() || media.location)

    val pick = rememberPicker(
        onPicked = { source, file ->
            if (file == null) return@rememberPicker
            val kind = sendKind(source, file, media)
            if (kind == null) onError("This chat does not take this kind of file")
            else pending = Pending.File(source, file, kind)
        },
        onError = { onError(it) },
    )
    val recorder = rememberVoiceRecorder()

    fun send(block: suspend (Long) -> Unit) {
        val conv = conversationId ?: return
        sending = true
        scope.launch {
            val err = runAction { block(conv) }
            sending = false
            if (err == null) { pending = null; onSent() }
            onError(err)
        }
    }

    // The composer toolbar (views.md "Composer"): the supported attachment actions inline as outline
    // icons, then emoji and the microphone; "+" holds everything, stickers and GIFs included.
    Row(verticalAlignment = Alignment.CenterVertically) {
        @Composable
        fun tool(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, show: Boolean, onClick: () -> Unit) {
            if (!show) return
            androidx.compose.material3.IconButton(onClick = onClick, modifier = Modifier.size(36.dp)) {
                androidx.compose.material3.Icon(icon, contentDescription = label, modifier = Modifier.size(20.dp),
                    tint = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        val k = media.kinds
        if (canAttach) {
            tool(Glyphs.Add, "More attachments", true) { sheet = true }
            tool(Glyphs.Camera, "Camera", k.containsKey("image")) { pick(PickSource.Camera) }
            tool(Glyphs.Gallery, "Gallery", k.containsKey("image") || k.containsKey("video")) { pick(PickSource.Gallery) }
            tool(Glyphs.Attach, "File", k.containsKey("file")) { pick(PickSource.File) }
            tool(Glyphs.Place, "Location", media.location) { pending = Pending.Location }
            tool(Glyphs.Contact, "Contact", k.containsKey("file")) { pick(PickSource.Contact) }
            tool(Glyphs.Event, "Event", k.containsKey("file")) { pick(PickSource.Event) }
        }
        tool(Glyphs.Smiley, "Emoji", true) { pending = Pending.Emoji }
        tool(Glyphs.Mic, "Voice message", canAttach && k.containsKey("voice")) {
            recorder.start(onStarted = { pending = Pending.Recording }, onError = { onError(it) })
        }
    }

    if (sheet) {
        ModalBottomSheet(onDismissRequest = { sheet = false }) {
            Column(Modifier.fillMaxWidth().padding(bottom = 24.dp)) {
                @Composable
                fun entry(label: String, glyph: String, enabled: Boolean, onClick: () -> Unit) {
                    if (!enabled) return
                    Row(Modifier.fillMaxWidth().clickable { sheet = false; onClick() }.padding(horizontal = 24.dp, vertical = 14.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Text(glyph, fontSize = 20.sp, modifier = Modifier.width(36.dp))
                        Text(label, style = MaterialTheme.typography.bodyLarge)
                    }
                }
                val k = media.kinds
                entry("Camera", "📷", k.containsKey("image")) { pick(PickSource.Camera) }
                entry("Gallery", "🖼", k.containsKey("image") || k.containsKey("video")) { pick(PickSource.Gallery) }
                entry("File", "📄", k.containsKey("file")) { pick(PickSource.File) }
                entry("Location", "📍", media.location) { pending = Pending.Location }
                entry("Contact", "👤", k.containsKey("file")) { pick(PickSource.Contact) }
                entry("Event", "📅", k.containsKey("file")) { pick(PickSource.Event) }
                entry("Sticker or GIF", "✨", k.containsKey("sticker") || k.containsKey("gif")) { pending = Pending.Stickers }
            }
        }
    }

    when (val p = pending) {
        is Pending.File -> FilePreviewDialog(p, media.kinds[p.kind]?.caption == true, sending,
            onSend = { caption -> send { api.sendMedia(it, p.kind, p.file, caption, replyTo()) } },
            onDismiss = { pending = null })
        Pending.Location -> LocationDialog(sending, onSend = { lat, lng -> send { api.sendLocation(it, lat, lng) } },
            onError = { onError(it) }, onDismiss = { pending = null })
        Pending.Stickers -> StickerDialog(api, media, onSend = { item -> send { api.forward(item.nativeId, it) } }, onDismiss = { pending = null })
        Pending.Recording -> RecordingDialog(recorder, media.kinds["voice"]?.maxDurationS ?: 0, sending,
            onSend = { file -> if (file == null) { pending = null; onError("The recording was too short") } else send { api.sendMedia(it, "voice", file, replyTo = replyTo()) } },
            onCancel = { recorder.cancel(); pending = null })
        Pending.Emoji -> EmojiPickerDialog(allowed = emptyList(), onPick = { onInsertText(it) }, onDismiss = { pending = null })
        null -> {}
    }
}

@Composable
private fun FilePreviewDialog(p: Pending.File, captions: Boolean, sending: Boolean, onSend: (String) -> Unit, onDismiss: () -> Unit) {
    var caption by remember { mutableStateOf("") }
    val f = p.file
    val preview by produceState<ImageBitmap?>(null, f.path) {
        value = when {
            f.mime.startsWith("image/") -> loadImageFile(f.path, 720)
            f.mime.startsWith("video/") -> loadVideoFrame(f.path, 720)
            else -> null
        }
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(when (p.source) {
            PickSource.Contact -> "Send contact card"
            PickSource.Event -> "Send event"
            else -> when (p.kind) { "image" -> "Send photo"; "video" -> "Send video"; "gif" -> "Send GIF"; else -> "Send file" }
        }) },
        text = {
            Column {
                val img = preview
                if (img != null) {
                    Image(img, contentDescription = f.name, contentScale = ContentScale.Fit,
                        modifier = Modifier.fillMaxWidth().heightIn(max = 320.dp).clip(RoundedCornerShape(12.dp)))
                    Spacer(Modifier.height(8.dp))
                }
                if (img == null || p.kind == "file") Text(f.name, maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (f.durationMs > 0) Text(formatDuration(f.durationMs.toLong()), style = MaterialTheme.typography.labelMedium)
                if (captions) {
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(caption, { caption = it }, placeholder = { Text("Add a caption") }, maxLines = 4, modifier = Modifier.fillMaxWidth())
                }
            }
        },
        confirmButton = { TextButton(enabled = !sending, onClick = { onSend(caption) }) { Text(if (sending) "Sending…" else "Send") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

@Composable
private fun LocationDialog(sending: Boolean, onSend: (Double, Double) -> Unit, onError: (String) -> Unit, onDismiss: () -> Unit) {
    var point by remember { mutableStateOf<Pair<Double, Double>?>(null) }
    var text by remember { mutableStateOf("") }
    var locating by remember { mutableStateOf(false) }
    val locate = rememberLocationRequest(
        onLocation = { lat, lng -> locating = false; point = lat to lng; text = "" },
        onError = { locating = false; onError(it) },
    )
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Send location") },
        text = {
            Column {
                TextButton(enabled = !locating, onClick = { locating = true; locate() }) { Text(if (locating) "Finding you…" else "📍 Current location") }
                OutlinedTextField(text, { text = it; point = parseLatLng(it) }, modifier = Modifier.fillMaxWidth(),
                    placeholder = { Text("Or enter a point: 48.1486, 17.1077 or a map link") }, maxLines = 3)
                Spacer(Modifier.height(8.dp))
                val pt = point
                Text(if (pt != null) "Point: ${pt.first.toString().take(9)}, ${pt.second.toString().take(9)}"
                    else if (text.isNotBlank()) "No coordinates found in this text" else "No point chosen yet",
                    style = MaterialTheme.typography.labelMedium,
                    color = if (pt == null && text.isNotBlank()) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        confirmButton = {
            TextButton(enabled = point != null && !sending, onClick = { point?.let { onSend(it.first, it.second) } }) {
                Text(if (sending) "Sending…" else "Send")
            }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

@Composable
private fun StickerDialog(api: Api, media: MediaFeatures, onSend: (Item) -> Unit, onDismiss: () -> Unit) {
    val items by produceState<List<Item>?>(null) {
        value = try {
            api.recentStickers().filter { if (it.eventType == "m.sticker") media.kinds.containsKey("sticker") else media.kinds.containsKey("gif") }
        } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    var confirm by remember { mutableStateOf<Item?>(null) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Stickers and GIFs") },
        text = {
            val list = items
            when {
                list == null -> Text("Loading…")
                list.isEmpty() -> Text("Stickers and GIFs you receive show up here.")
                else -> LazyVerticalGrid(GridCells.Fixed(3), Modifier.heightIn(max = 420.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    items(list, key = { it.id }) { item ->
                        val bmp by produceState<ImageBitmap?>(null, item.blobRef) {
                            value = api.mediaPath("mxc://most.local/${item.blobRef}")?.let {
                                if (item.eventType == "m.sticker") loadImageFile(it, 240) else loadVideoFrame(it, 240)
                            }
                        }
                        Box(Modifier.aspectRatio(1f).clip(RoundedCornerShape(10.dp)).background(MaterialTheme.colorScheme.surfaceVariant)
                            .clickable { confirm = item }, contentAlignment = Alignment.Center) {
                            bmp?.let { Image(it, contentDescription = item.summary, contentScale = ContentScale.Fit, modifier = Modifier.fillMaxWidth()) }
                                ?: Text(if (item.eventType == "m.sticker") "Sticker" else "GIF", style = MaterialTheme.typography.labelSmall)
                        }
                    }
                }
            }
        },
        confirmButton = {},
        dismissButton = { TextButton(onClick = onDismiss) { Text("Close") } },
    )
    confirm?.let { item ->
        AlertDialog(
            onDismissRequest = { confirm = null },
            title = { Text(if (item.eventType == "m.sticker") "Send this sticker?" else "Send this GIF?") },
            confirmButton = { TextButton(onClick = { confirm = null; onSend(item) }) { Text("Send") } },
            dismissButton = { TextButton(onClick = { confirm = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun RecordingDialog(recorder: VoiceRecorder, maxDurationS: Long, sending: Boolean, onSend: (PickedFile?) -> Unit, onCancel: () -> Unit) {
    val elapsed = remember { mutableLongStateOf(0L) }
    val level = remember { mutableIntStateOf(0) }
    var stopped by remember { mutableStateOf<PickedFile?>(null) }
    var done by remember { mutableStateOf(false) }
    LaunchedEffect(recorder) {
        val start = nowMillis()
        while (!done) {
            level.intValue = recorder.level()
            elapsed.longValue = nowMillis() - start
            if (maxDurationS > 0 && elapsed.longValue >= maxDurationS * 1000) {
                // The network's maximum: stop here and let the user send or cancel.
                stopped = recorder.stop()
                done = true
            }
            delay(100)
        }
    }
    AlertDialog(
        onDismissRequest = {},
        title = { Text(if (done) "Voice note" else "Recording") },
        text = {
            Column {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (!done) Box(Modifier.size(10.dp).clip(CircleShape).background(MaterialTheme.colorScheme.error))
                    Text("  " + formatDuration(elapsed.longValue), style = MaterialTheme.typography.titleMedium)
                }
                Spacer(Modifier.height(8.dp))
                LinearProgressIndicator(progress = { if (done) 1f else level.intValue / 100f }, modifier = Modifier.fillMaxWidth())
                if (done && maxDurationS > 0 && elapsed.longValue >= maxDurationS * 1000) {
                    Text("Stopped at this chat's limit of ${formatDuration(maxDurationS * 1000)}.", style = MaterialTheme.typography.labelSmall)
                }
            }
        },
        confirmButton = {
            TextButton(enabled = !sending, onClick = {
                if (!done) { stopped = recorder.stop(); done = true }
                onSend(stopped)
            }) { Text(if (sending) "Sending…" else "Send") }
        },
        dismissButton = { TextButton(onClick = { done = true; onCancel() }) { Text("Cancel") } },
    )
}
