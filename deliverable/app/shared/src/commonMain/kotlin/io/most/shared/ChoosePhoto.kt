package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

// Choose photo (views.md "Choose photo"): a person's or group's picture from its identities or
// conversations, Automatic, or a photo of the user's own, cropped to a square and kept on the device.

/** The image at [path], decoded at most [maxSize] px on its long side and turned upright. */
expect fun loadImageUpright(path: String, maxSize: Int): ImageBitmap?

/**
 * Writes the square crop of the upright image at [path] (fractions of its width and height) as a
 * JPEG of [outPx] px next to it, and returns its path, or null when it cannot.
 */
expect fun writeSquareCrop(path: String, left: Float, top: Float, width: Float, height: Float, outPx: Int): String?

/**
 * A face found by on-device face detection (google-photos.md "Avatars"): its centre as fractions of
 * the upright image's width and height, and its width as a fraction of the image's shorter side.
 * Detection only: nothing about the face is kept or compared.
 */
data class FaceBox(val cx: Float, val cy: Float, val size: Float)

/**
 * The face a phone photo gives a Google Photos person as their picture (google-photos.md "Every
 * Google Photos name is a person"), from the [faces] detection found, largest first, and how many
 * people are [tagged] in it: alone, the largest face; in a group photo only a single face found
 * (the others out of the frame), never a guess among several faces.
 */
fun faceForPicture(tagged: Int, faces: List<FaceBox>): FaceBox? = when {
    faces.isEmpty() -> null
    tagged <= 1 -> faces.first()
    faces.size == 1 -> faces.single()
    else -> null
}

/** The largest face in the upright image at [path], or null when none is found or detection is unavailable. */
expect suspend fun findFace(path: String): FaceBox?

/** Every face in the upright image at [path], largest first; empty when none is found or detection is unavailable. */
expect suspend fun findFaces(path: String): List<FaceBox>

/** Copies a picture the app may read by its content URI into the app's cache for cropping; null when it cannot. */
expect fun copyContentPhoto(uri: String): String?

/** The crop screen's starting zoom and offsets that frame [face] with a margin, in a viewport of [view] px. */
fun faceFraming(w: Int, h: Int, view: Float, face: FaceBox): Triple<Float, Float, Float> {
    val zoom = (1f / (face.size * 2.2f)).coerceIn(1f, 6f)
    val scale = view / minOf(w, h) * zoom
    val mx = ((w * scale - view) / 2f).coerceAtLeast(0f)
    val my = ((h * scale - view) / 2f).coerceAtLeast(0f)
    val ox = ((0.5f - face.cx) * w * scale).coerceIn(-mx, mx)
    val oy = ((0.5f - face.cy) * h * scale).coerceIn(-my, my)
    return Triple(zoom, ox, oy)
}

/** One candidate picture: its key for the core, its picture, its network badge and a label. */
data class PhotoCandidate(val key: String, val avatar: String, val network: String, val label: String)

/** A person's candidates: each identity's picture, once per picture. */
fun personPhotoCandidates(identities: List<IdentityInfo>): List<PhotoCandidate> =
    identities.filter { it.avatar.isNotBlank() }.distinctBy { it.avatar }.map {
        PhotoCandidate("${it.network}/${it.nativeId}", it.avatar, it.network, it.displayName.ifBlank { networkLabel(it.network) })
    }

/** A group's candidates: each conversation's picture, once per picture. */
fun groupPhotoCandidates(conversations: List<PersonChannel>): List<PhotoCandidate> =
    conversations.filter { it.avatar.isNotBlank() && it.nativeId.isNotBlank() }.distinctBy { it.avatar }.map {
        PhotoCandidate(it.nativeId, it.avatar, it.network, it.title.ifBlank { networkLabel(it.network) })
    }

/** The crop's result in fractions of the image, for [writeSquareCrop]. */
data class CropRect(val left: Float, val top: Float, val width: Float, val height: Float)

/**
 * The visible square of an image of [w]×[h] px shown in a square viewport of [view] px at [zoom]
 * (1 = the image just covers the viewport) moved by ([ox], [oy]) px from centred, as fractions.
 */
fun cropRect(w: Int, h: Int, view: Float, zoom: Float, ox: Float, oy: Float): CropRect {
    val scale = view / minOf(w, h) * zoom
    val side = view / scale
    val left = (w / 2f - (view / 2f + ox) / scale).coerceIn(0f, w - side)
    val top = (h / 2f - (view / 2f + oy) / scale).coerceIn(0f, h - side)
    return CropRect(left / w, top / h, side / w, side / h)
}

/** The largest move from centred that keeps the viewport inside the image, per axis. */
private fun maxOffset(imagePx: Int, other: Int, view: Float, zoom: Float): Float {
    val scale = view / minOf(imagePx, other) * zoom
    return ((imagePx * scale - view) / 2f).coerceAtLeast(0f)
}

/**
 * The Choose photo screen. [current] is the chosen candidate key, "" for Automatic, or null with
 * [ownPhoto] set for a photo of the user's own. [onPick] gets a candidate key, "" for Automatic;
 * [onOwn] gets the cropped file. A person's picker also offers [logoTiles] (sender-logos.md), with
 * the website-icon risk note under the grid when [riskNote].
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChoosePhotoDialog(
    api: Api,
    title: String,
    candidates: List<PhotoCandidate>,
    current: String?,
    ownPhoto: String,
    onPick: suspend (String) -> Unit,
    onOwn: suspend (String) -> Unit,
    onDismiss: () -> Unit,
    logoTiles: List<LogoTile> = emptyList(),
    riskNote: Boolean = false,
    googlePhotos: List<GPhotosLocalPhoto> = emptyList(),
) {
    val scope = rememberCoroutineScope()
    var error by remember { mutableStateOf<String?>(null) }
    var cropping by remember { mutableStateOf<String?>(null) }
    var face by remember { mutableStateOf<FaceBox?>(null) }
    var busy by remember { mutableStateOf(false) }
    fun run(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try { block(); onDismiss() } catch (e: Exception) { e.rethrowCancellation(); error = e.message ?: "Could not set the photo" }
            finally { busy = false }
        }
    }
    val pick = rememberPicker(onPicked = { _, f ->
        when {
            f == null -> {}
            !f.mime.startsWith("image/") -> error = "Pick a photo, not a video."
            else -> { face = null; cropping = f.path }
        }
    }, onError = { error = it })

    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Surface(Modifier.fillMaxSize()) {
            val path = cropping
            if (path != null) {
                CropPhoto(path, face, onCancel = { cropping = null }, onDone = { out -> cropping = null; run { onOwn(out) } }, onError = { error = it; cropping = null })
                return@Surface
            }
            Scaffold(topBar = {
                TopAppBar(
                    title = { Text("Choose photo") },
                    navigationIcon = { IconButton(onClick = onDismiss) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
                )
            }) { padding ->
                Column(Modifier.padding(padding).fillMaxSize().padding(horizontal = 12.dp)) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(vertical = 8.dp)) {
                        OutlinedButton(onClick = { pick(PickSource.Gallery) }, enabled = !busy) { Text("Choose from gallery…") }
                        OutlinedButton(onClick = { pick(PickSource.Camera) }, enabled = !busy) { Text("Take photo") }
                    }
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(bottom = 6.dp)) }
                    LazyVerticalGrid(GridCells.Adaptive(96.dp), modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(12.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        item(key = "auto") {
                            // The best network picture, whichever it is at the time.
                            Tile("Automatic", selected = current == "", onClick = { run { onPick("") } }) {
                                Avatar(title, "", "", api, size = 72)
                            }
                        }
                        if (current == null && ownPhoto.isNotBlank()) {
                            item(key = "own") {
                                Tile("Your photo", selected = true, onClick = onDismiss) { Avatar(title, "", ownPhoto, api, size = 72) }
                            }
                        }
                        items(candidates, key = { it.key }) { c ->
                            Tile(c.label, selected = current == c.key, onClick = { run { onPick(c.key) } }) {
                                Avatar(c.label, c.network, c.avatar, api, size = 72)
                            }
                        }
                        // A person's solo photos on the phone, from Google Photos (google-photos.md "Avatars"):
                        // copied for cropping, framed on the face on-device detection finds.
                        if (googlePhotos.isNotEmpty()) {
                            item(key = "gphotos-header", span = { androidx.compose.foundation.lazy.grid.GridItemSpan(maxLineSpan) }) {
                                Text("From Google Photos", style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 8.dp))
                            }
                        }
                        items(googlePhotos, key = { "gp:" + it.uri }) { g ->
                            Tile(listOf(g.city, shortDate(g.taken)).filter { it.isNotBlank() }.joinToString(" · "), selected = false, onClick = {
                                if (!busy) scope.launch {
                                    busy = true
                                    try {
                                        val copy = withContext(Dispatchers.Default) { copyContentPhoto(g.uri) }
                                        if (copy == null) error = "Could not open this photo" else {
                                            face = findFace(copy)
                                            cropping = copy
                                        }
                                    } finally { busy = false }
                                }
                            }) { Avatar(g.city, "", "mxc://most.local/" + g.uri, api, size = 72) }
                        }
                        // Sender logos and initials (views.md "Choose photo").
                        items(logoTiles, key = { it.key }) { l ->
                            val label = when (l.state) {
                                "loading" -> l.label + "\nLoading…"
                                "none" -> l.label + "\nNo icon"
                                else -> l.label
                            }
                            Tile(label, selected = current == l.key, onClick = { if (l.selectable) run { onPick(l.key) } }) {
                                Box(contentAlignment = Alignment.BottomEnd) {
                                    // Initials and an icon still loading show the person's initial.
                                    Avatar(title, "", l.avatar, api, size = 72)
                                    if (l.verified) VerifiedBadge(22)
                                }
                            }
                        }
                    }
                    if (riskNote) {
                        Text(WEBSITE_ICON_RISK, style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(vertical = 8.dp))
                    }
                }
            }
        }
    }
}

@Composable
private fun Tile(label: String, selected: Boolean, onClick: () -> Unit, picture: @Composable () -> Unit) {
    Column(
        Modifier.clip(RoundedCornerShape(12.dp)).clickable(onClick = onClick)
            .then(if (selected) Modifier.border(2.dp, MaterialTheme.colorScheme.primary, RoundedCornerShape(12.dp)) else Modifier)
            .padding(8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        picture()
        Spacer(Modifier.height(4.dp))
        Text(label + if (selected) " ✓" else "", style = MaterialTheme.typography.labelMedium, maxLines = 2,
            overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center)
    }
}

/** The crop screen: drag to move, pinch to zoom, a square frame with a circle guide. */
@Composable
private fun CropPhoto(path: String, face: FaceBox?, onCancel: () -> Unit, onDone: (String) -> Unit, onError: (String) -> Unit) {
    val image by produceState<ImageBitmap?>(null, path) { value = withContext(Dispatchers.Default) { loadImageUpright(path, 2048) } }
    var zoom by remember { mutableFloatStateOf(1f) }
    var ox by remember { mutableFloatStateOf(0f) }
    var oy by remember { mutableFloatStateOf(0f) }
    var viewPx by remember { mutableFloatStateOf(0f) }
    val scope = rememberCoroutineScope()
    PlatformBackHandler(enabled = true, onBack = onCancel)
    Column(Modifier.fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.Center, horizontalAlignment = Alignment.CenterHorizontally) {
        val img = image
        if (img == null) {
            Text("Loading…")
        } else {
            BoxWithConstraints(Modifier.fillMaxWidth().aspectRatio(1f).clipToBounds()) {
                // A detected face starts framed; the user can still move and zoom.
                val viewWidth = constraints.maxWidth.toFloat()
                androidx.compose.runtime.LaunchedEffect(img, face, viewWidth) {
                    if (face != null && viewWidth > 0f) {
                        val (z, x, y) = faceFraming(img.width, img.height, viewWidth, face)
                        zoom = z; ox = x; oy = y
                    }
                }
                Canvas(Modifier.fillMaxSize().pointerInput(img) {
                    detectTransformGestures { _, pan, gestureZoom, _ ->
                        zoom = (zoom * gestureZoom).coerceIn(1f, 6f)
                        val mx = maxOffset(img.width, img.height, size.width.toFloat(), zoom)
                        val my = maxOffset(img.height, img.width, size.width.toFloat(), zoom)
                        ox = (ox + pan.x).coerceIn(-mx, mx)
                        oy = (oy + pan.y).coerceIn(-my, my)
                    }
                }) {
                    viewPx = size.width
                    val scale = size.width / minOf(img.width, img.height) * zoom
                    val w = img.width * scale
                    val h = img.height * scale
                    drawImage(img, srcOffset = IntOffset.Zero, srcSize = IntSize(img.width, img.height),
                        dstOffset = IntOffset((size.width / 2 + ox - w / 2).toInt(), (size.height / 2 + oy - h / 2).toInt()),
                        dstSize = IntSize(w.toInt(), h.toInt()))
                    // The circle the avatar shows, over a light dim outside it.
                    drawCircle(Color.White, radius = size.width / 2 - 2f, center = Offset(size.width / 2, size.height / 2), style = Stroke(width = 3f))
                }
            }
            Spacer(Modifier.height(16.dp))
            Text("Drag to move, pinch to zoom.", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Spacer(Modifier.height(16.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            TextButton(onClick = onCancel) { Text("Cancel") }
            Button(enabled = img != null && viewPx > 0f, onClick = {
                val i = img ?: return@Button
                val r = cropRect(i.width, i.height, viewPx, zoom, ox, oy)
                scope.launch {
                    val out = withContext(Dispatchers.Default) { writeSquareCrop(path, r.left, r.top, r.width, r.height, 512) }
                    if (out == null) onError("Could not crop this photo") else onDone(out)
                }
            }) { Text("Use photo") }
        }
    }
}

/** The current choice's key for [ChoosePhotoDialog]: a candidate key, "" for Automatic, null for an own photo. */
fun photoKey(photo: PhotoChoice?, group: Boolean): String? = when {
    photo == null -> ""
    photo.blob.isNotBlank() -> null
    !group && photo.logo.isNotBlank() -> logoKey(photo.logo)
    group -> photo.conversation
    else -> photo.identity
}
