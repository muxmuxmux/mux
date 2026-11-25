package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.coroutines.launch
import kotlin.math.abs

// The full-screen media viewer (views.md "Media viewer").

/** One picture, GIF or sticker the viewer shows. */
data class ViewerMedia(
    val key: String,
    /** A local file, or empty to resolve [blobRef]. */
    val path: String = "",
    val blobRef: String = "",
    val mime: String = "image/*",
    val name: String = "picture",
    val sender: String = "",
    val ts: Long = 0,
    /** The message, for Forward; null for an email attachment. */
    val item: Item? = null,
    /** A photo from the Google Photos index: its place and the people tagged in it (google-photos.md). */
    val photo: GPhotosPersonPhoto? = null,
) {
    val isVideo get() = mime.startsWith("video/")
    /** A GIF sent as a looping video plays silently on repeat; other videos get playback controls. */
    val isGif get() = item?.isGif() == true
    val animated get() = isGif || mime == "image/gif" || mime == "image/webp" && item?.eventType == "m.sticker"
}

/** Whether a message opens in the viewer: pictures, stickers and GIFs stored here. */
fun Item.opensInViewer(): Boolean = !redacted && blobRef.isNotBlank() && !isArrival() && (isPicture() || isGif())

fun Item.toViewerMedia(): ViewerMedia = ViewerMedia(
    key = "i$id", blobRef = blobRef, mime = mime().ifBlank { if (isGif()) "video/mp4" else "image/jpeg" },
    name = fileName().ifBlank { "picture" }, sender = if (fromMe) "You" else senderName, ts = ts, item = this,
)

/** What the viewer is showing: a message (and its conversation's pictures) or one file. */
object MediaViewerState {
    var start by mutableStateOf<ViewerMedia?>(null)
        private set
    /** A given list to swipe through (an album), instead of the conversation's pictures. */
    var list by mutableStateOf<List<ViewerMedia>?>(null)
        private set

    fun open(item: Item) { list = null; start = item.toViewerMedia() }
    fun openList(items: List<ViewerMedia>, index: Int) { if (items.isNotEmpty()) { list = items; start = items[index.coerceIn(0, items.lastIndex)] } }
    fun openFile(path: String, mime: String, name: String, sender: String = "", ts: Long = 0) {
        list = null
        start = ViewerMedia(key = "f$path", path = path, mime = mime, name = name, sender = sender, ts = ts)
    }
    fun close() { start = null; list = null }
}

/** The viewer, placed once at the app's root. */
@Composable
fun MediaViewerHost(api: Api) {
    val first = MediaViewerState.start ?: return
    // The conversation's pictures, oldest first, newest last; a file is shown alone.
    val given = MediaViewerState.list
    val all by produceState(given ?: listOf(first), first.key, given) {
        if (given != null) return@produceState
        val item = first.item ?: return@produceState
        value = try {
            val list = api.items(item.conversationId, limit = 300).filter { it.opensInViewer() }.map { it.toViewerMedia() }
            if (list.any { it.key == first.key }) list else listOf(first)
        } catch (e: Exception) { e.rethrowCancellation(); listOf(first) }
    }
    val startIndex = all.indexOfFirst { it.key == first.key }.coerceAtLeast(0)
    Dialog(onDismissRequest = { MediaViewerState.close() }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            val pager = rememberPagerState(initialPage = startIndex) { all.size }
            var zoomed by remember { mutableStateOf(false) }
            // A new list (the conversation loaded) starts at the opened picture.
            androidx.compose.runtime.LaunchedEffect(all.size) { if (pager.currentPage != startIndex) pager.scrollToPage(startIndex) }
            HorizontalPager(pager, Modifier.fillMaxSize(), userScrollEnabled = !zoomed, key = { all[it].key }) { page ->
                ViewerPage(api, all[page], onZoom = { if (page == pager.currentPage) zoomed = it }, onDismiss = { MediaViewerState.close() })
            }
            all.getOrNull(pager.currentPage)?.let { ViewerTopBar(api, it) }
        }
    }
}

@Composable
private fun ViewerTopBar(api: Api, media: ViewerMedia) {
    val scope = rememberCoroutineScope()
    var note by remember { mutableStateOf<String?>(null) }
    var forwarding by remember { mutableStateOf(false) }
    var more by remember { mutableStateOf(false) }
    val actions = rememberAttachmentActions(onError = { note = it }, onDone = { note = it })
    val save = rememberGallerySaver()
    val path by produceState(media.path.ifBlank { null }, media.key) {
        if (value == null && media.blobRef.isNotBlank()) value = runCatching { api.mediaPath("mxc://most.local/${media.blobRef}") }.getOrNull()
    }
    val fileName = media.name.takeIf { '.' in it } ?: (media.name + "." + media.mime.substringAfter('/').substringBefore(';').replace("*", "jpg"))
    Column(Modifier.fillMaxWidth().background(Color.Black.copy(alpha = 0.55f)).padding(horizontal = 4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            CloseIconButton({ MediaViewerState.close() }, tint = Color.White)
            Column(Modifier.weight(1f)) {
                if (media.sender.isNotBlank()) Text(media.sender, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
                if (media.ts > 0) Text(friendlyTime(media.ts, MinuteClock.now), color = Color.White.copy(alpha = 0.7f),
                    style = androidx.compose.material3.MaterialTheme.typography.labelSmall)
            }
            val p = path
            TextButton(enabled = p != null, onClick = { p?.let { actions.share(it, media.mime, fileName) } }) { Text("Share", color = Color.White) }
            media.photo?.let { ph -> PhotoMenu(api, ph, onNote = { note = it }) }
            Box {
                TextButton(onClick = { more = true }) { Text("⋯", color = Color.White) }
                DropdownMenu(expanded = more, onDismissRequest = { more = false }) {
                    DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Download), text = { Text("Save to gallery") }, enabled = p != null, onClick = {
                        more = false
                        p?.let { scope.launch { note = save(it, media.mime, fileName) ?: "Saved to Pictures" } }
                    })
                    DropdownMenuItem(leadingIcon = menuIcon(Glyphs.OpenExternal), text = { Text(if (media.photo != null) "Open in…" else "Open with") },
                        enabled = p != null, onClick = { more = false; p?.let { actions.openWith(it, media.mime) } })
                    if (media.item != null) DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Forward), text = { Text("Forward…") }, onClick = { more = false; forwarding = true })
                }
            }
        }
        // A photo's place, and the people tagged in it, each opening their profile.
        media.photo?.let { ph -> PhotoInfoRow(api, ph) }
        // Nobody tagged: who may be in it, to accept or dismiss (google-photos.md "May be in this photo").
        media.photo?.takeIf { it.people.isEmpty() && it.uri.isNotBlank() }?.let { ph -> PhotoSuggestionsRow(api, ph.uri) }
        note?.let { Text(it, color = Color.White, style = androidx.compose.material3.MaterialTheme.typography.labelMedium, modifier = Modifier.padding(8.dp)) }
    }
    val item = media.item
    if (forwarding && item != null) {
        ForwardDialog(api, onPick = { t ->
            forwarding = false
            scope.launch { note = runAction { api.forward(item.nativeId, t.conversationId) } ?: "Forwarded" }
        }, onDismiss = { forwarding = false })
    }
}

/** One picture: the bubble's copy first, then the full file; pinch, pan, double tap, swipe down. */
@Composable
private fun ViewerPage(api: Api, media: ViewerMedia, onZoom: (Boolean) -> Unit, onDismiss: () -> Unit) {
    val path by produceState(media.path.ifBlank { null }, media.key) {
        if (value == null && media.blobRef.isNotBlank()) value = runCatching { api.mediaPath("mxc://most.local/${media.blobRef}") }.getOrNull()
    }
    val preview by produceState<ImageBitmap?>(null, path) { value = path?.takeIf { !media.isVideo }?.let { loadImageFile(it, 720) } }
    val full by produceState<ImageBitmap?>(null, path) { value = path?.takeIf { !media.isVideo }?.let { loadImageFile(it, 4096) } }
    var scale by remember { mutableFloatStateOf(1f) }
    var offset by remember { mutableStateOf(Offset.Zero) }
    var drop by remember { mutableFloatStateOf(0f) }
    fun setScale(s: Float, o: Offset) {
        scale = s.coerceIn(1f, 5f)
        offset = if (scale == 1f) Offset.Zero else o
        onZoom(scale > 1f)
    }
    Box(
        Modifier.fillMaxSize()
            .pointerInput(media.key) {
                detectTapGestures(onDoubleTap = { at ->
                    if (scale > 1f) setScale(1f, Offset.Zero)
                    else setScale(2.5f, (Offset(size.width / 2f, size.height / 2f) - at) * 1.5f)
                })
            }
            .pointerInput(media.key) {
                awaitEachGesture {
                    awaitFirstDown(requireUnconsumed = false)
                    do {
                        val event = awaitPointerEvent()
                        val pressed = event.changes.count { it.pressed }
                        val zoom = event.calculateZoom()
                        val pan = event.calculatePan()
                        if (pressed > 1 || scale > 1f) {
                            // Zooming, or panning a zoomed picture: the pager does not get this.
                            val next = (scale * zoom).coerceIn(1f, 5f)
                            val limit = Offset(size.width * (next - 1) / 2f, size.height * (next - 1) / 2f)
                            val o = offset + pan
                            setScale(next, Offset(o.x.coerceIn(-limit.x, limit.x), o.y.coerceIn(-limit.y, limit.y)))
                            event.changes.forEach { if (it.positionChanged()) it.consume() }
                        } else if (abs(pan.y) > abs(pan.x) * 1.5f && (drop != 0f || pan.y > 0)) {
                            // A downward swipe at normal size closes the viewer.
                            drop = (drop + pan.y).coerceAtLeast(0f)
                            event.changes.forEach { if (it.positionChanged()) it.consume() }
                        }
                    } while (event.changes.any { it.pressed })
                    if (drop > size.height * 0.18f) onDismiss()
                    drop = 0f
                }
            }
            .graphicsLayer {
                scaleX = scale; scaleY = scale
                translationX = offset.x; translationY = offset.y + drop
                alpha = 1f - (drop / 1200f).coerceIn(0f, 0.6f)
            },
        contentAlignment = Alignment.Center,
    ) {
        val p = path
        when {
            p != null && media.animated -> AnimatedMedia(p, media.isVideo, Modifier.fillMaxSize())
            p != null && media.isVideo -> VideoPlayer(p, Modifier.fillMaxSize())
            (full ?: preview) != null -> Image((full ?: preview)!!, contentDescription = media.name, contentScale = ContentScale.Fit, modifier = Modifier.fillMaxSize())
            else -> Text("Loading…", color = Color.White)
        }
    }
}
