package io.most.shared

import android.Manifest
import android.annotation.SuppressLint
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.BitmapFactory
import android.location.Location
import android.location.LocationManager
import android.media.MediaMetadataRetriever
import android.media.MediaPlayer
import android.net.Uri
import android.os.Build
import android.os.CancellationSignal
import android.os.SystemClock
import android.provider.ContactsContract
import android.provider.OpenableColumns
import android.util.Log
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.ContextCompat
import androidx.core.content.FileProvider
import androidx.core.location.LocationManagerCompat
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import java.io.File
import java.util.UUID
import kotlin.coroutines.resume

// Android pickers, recorder, location, viewer and player (views.md "Attachments and emoji").

internal actual fun reportCameraDraft(accepted: Boolean) {
    Log.i("mux-camera", if (accepted) "draft_result=accepted" else "draft_result=rejected")
}

private fun Context.fileAuthority() = "$packageName.files"

/** The app's scratch folder for picked and recorded files; the core copies them out. Files older
 * than a day are removed. */
internal fun Context.pickDir(): File = File(cacheDir, "picked").apply {
    mkdirs()
    val dayAgo = System.currentTimeMillis() - 24 * 3600_000L
    listFiles()?.filter { it.lastModified() < dayAgo }?.forEach { it.delete() }
}

private fun safeName(name: String): String = name.replace(Regex("[/\\\\:\\u0000]"), "_").take(120).ifBlank { "file" }

/** Copies a picked content URI into the scratch folder and reads what the core needs to know. */
private fun Context.copyPicked(uri: Uri, directory: File = pickDir(), normalizePhoto: Boolean = false): PickedFile? {
    var name = "file"
    contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
        if (c.moveToFirst() && !c.isNull(0)) name = c.getString(0)
    }
    val mime = contentResolver.getType(uri) ?: "application/octet-stream"
    val out = File(directory, UUID.randomUUID().toString() + "-" + safeName(name))
    val input = contentResolver.openInputStream(uri) ?: return null
    try {
        input.use { data -> out.outputStream().use { data.copyTo(it) } }
        if (normalizePhoto) normalizeOutgoingPhoto(out, mime)
        return describe(out, mime, name)
    } catch (e: Exception) {
        out.delete()
        throw e
    }
}

private suspend fun Context.copyGallery(uris: List<Uri>): List<PickedFile> {
    val directory = pickDir()
    val files = ArrayList<PickedFile>(uris.size)
    try {
        for (uri in uris) {
            currentCoroutineContext().ensureActive()
            files += copyPicked(uri, directory, normalizePhoto = true)
                ?: throw IllegalStateException("A selected file couldn’t be read")
        }
        return files
    } catch (e: Exception) {
        files.forEach { File(it.path).delete() }
        throw e
    }
}

/** Adds the dimensions and length of an image or video file. */
private fun describe(file: File, mime: String, name: String): PickedFile {
    var w = 0
    var h = 0
    var dur = 0
    when {
        mime.startsWith("image/") -> {
            val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeFile(file.path, o)
            w = o.outWidth.coerceAtLeast(0); h = o.outHeight.coerceAtLeast(0)
        }
        mime.startsWith("video/") || mime.startsWith("audio/") -> runCatching {
            MediaMetadataRetriever().apply {
                try {
                    setDataSource(file.path)
                    w = extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_WIDTH)?.toIntOrNull() ?: 0
                    h = extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_HEIGHT)?.toIntOrNull() ?: 0
                    dur = extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)?.toIntOrNull() ?: 0
                } finally {
                    release()
                }
            }
        }
    }
    return PickedFile(file.path, mime, name, w, h, dur)
}

/** Builds a vCard from one picked phone contact (no contacts permission needed for the picked row). */
private fun Context.contactCard(uri: Uri): PickedFile? {
    var name = ""
    var number = ""
    contentResolver.query(uri, arrayOf(ContactsContract.CommonDataKinds.Phone.DISPLAY_NAME, ContactsContract.CommonDataKinds.Phone.NUMBER),
        null, null, null)?.use { c ->
        if (c.moveToFirst()) {
            name = c.getString(0).orEmpty()
            number = c.getString(1).orEmpty()
        }
    }
    if (number.isBlank()) return null
    fun esc(s: String) = s.replace("\\", "\\\\").replace(";", "\\;").replace(",", "\\,").replace("\n", "\\n")
    val vcard = "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:${esc(name.ifBlank { number })}\r\nN:${esc(name)};;;;\r\nTEL;TYPE=CELL:${esc(number)}\r\nEND:VCARD\r\n"
    val fileName = safeName(name.ifBlank { "contact" }) + ".vcf"
    val out = File(pickDir(), UUID.randomUUID().toString() + "-" + fileName)
    out.writeText(vcard)
    return PickedFile(out.path, "text/vcard", fileName)
}

@Composable
actual fun rememberPicker(
    imagesOnly: Boolean,
    onPicked: (PickSource, PickedFile?) -> Unit,
    onError: (String) -> Unit,
    onGalleryPicked: ((List<PickedFile>) -> Unit)?,
): (PickSource) -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val latestGallery = rememberUpdatedState(onGalleryPicked)
    val latestPicked = rememberUpdatedState(onPicked)
    val latestError = rememberUpdatedState(onError)
    fun <T> deliver(onResult: (T) -> Unit, work: suspend () -> T) {
        scope.launch {
            try {
                onResult(withContext(Dispatchers.IO) { work() })
            } catch (e: Exception) {
                e.rethrowCancellation()
                latestError.value(e.message ?: "The file cannot be read")
            }
        }
    }
    fun deliver(source: PickSource, work: () -> PickedFile?) = deliver({ latestPicked.value(source, it) }) { work() }
    var cameraPath by rememberSaveable { mutableStateOf<String?>(null) }
    var chatCamera by rememberSaveable { mutableStateOf(false) }
    var cameraAccepted by rememberSaveable { mutableStateOf(false) }
    val camera = rememberLauncherForActivityResult(ActivityResultContracts.TakePicture()) { ok ->
        if (ok) cameraAccepted = true else {
            Log.i("mux-camera", "photo_result=cancelled")
            cameraPath?.let { File(it).delete() }
            cameraPath = null
            cameraAccepted = false
            onPicked(PickSource.Camera, null)
        }
    }
    LaunchedEffect(cameraAccepted) {
        if (!cameraAccepted) return@LaunchedEffect
        val f = cameraPath?.let(::File)
        val normalize = chatCamera
        val missing = "The camera didn’t save a readable photo. Try Camera again or choose Gallery."
        try {
            val photo = withContext(Dispatchers.IO) {
                if (f == null) {
                    Log.w("mux-camera", "photo_result=output_missing")
                    error(missing)
                }
                if (f.length() == 0L) {
                    Log.w("mux-camera", "photo_result=output_empty")
                    error(missing)
                }
                if (normalize) normalizeOutgoingPhoto(f, "image/jpeg")
                describe(f, "image/jpeg", "photo.jpg").also {
                    if (it.width <= 0 || it.height <= 0) {
                        Log.w("mux-camera", "photo_result=output_unreadable")
                        error(missing)
                    }
                }
            }
            cameraPath = null
            cameraAccepted = false
            Log.i("mux-camera", "photo_result=ready")
            latestPicked.value(PickSource.Camera, photo)
        } catch (e: Exception) {
            // Keep the accepted output on cancellation so a recreated composer can finish reading it.
            e.rethrowCancellation()
            cameraPath = null
            cameraAccepted = false
            f?.delete()
            latestError.value(missing)
        }
    }
    val gallery = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri == null) onPicked(PickSource.Gallery, null) else deliver(PickSource.Gallery) {
            context.copyPicked(uri) ?: throw IllegalStateException("Could not read the selected file")
        }
    }
    val galleryBatch = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia()) { uris ->
        if (uris.isEmpty()) latestGallery.value?.invoke(emptyList())
        else deliver({ files -> latestGallery.value?.invoke(files) }) { context.copyGallery(uris) }
    }
    val file = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) onPicked(PickSource.File, null) else deliver(PickSource.File) { context.copyPicked(uri) }
    }
    val contact = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { res ->
        val uri = res.data?.data
        if (uri == null) onPicked(PickSource.Contact, null) else deliver(PickSource.Contact) { context.contactCard(uri) }
    }
    fun launchCamera() {
        if (cameraPath != null || cameraAccepted) return
        val f = File(context.pickDir(), "camera-${UUID.randomUUID()}.jpg")
        cameraPath = f.path
        chatCamera = onGalleryPicked != null
        try {
            camera.launch(FileProvider.getUriForFile(context, context.fileAuthority(), f))
        } catch (e: Exception) {
            e.rethrowCancellation()
            cameraPath = null
            f.delete()
            onError(if (e is ActivityNotFoundException) "No camera app is available" else "Could not open the camera")
        }
    }
    val cameraPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) launchCamera() else onError("Camera permission is needed to take a photo")
    }
    return { source ->
        try {
            when (source) {
                PickSource.Camera -> {
                    if (imagesOnly && context.checkSelfPermission(Manifest.permission.CAMERA) !=
                        PackageManager.PERMISSION_GRANTED
                    ) cameraPermission.launch(Manifest.permission.CAMERA) else launchCamera()
                }
                PickSource.Gallery -> {
                    val media = if (imagesOnly) ActivityResultContracts.PickVisualMedia.ImageOnly
                        else ActivityResultContracts.PickVisualMedia.ImageAndVideo
                    val request = PickVisualMediaRequest(media)
                    if (onGalleryPicked != null) galleryBatch.launch(request) else gallery.launch(request)
                }
                PickSource.File -> file.launch(arrayOf("*/*"))
                // Events come from the device calendar or the quick form (EventPicker), never a file picker.
                PickSource.Event -> onPicked(PickSource.Event, null)
                PickSource.Contact -> contact.launch(Intent(Intent.ACTION_PICK, ContactsContract.CommonDataKinds.Phone.CONTENT_URI))
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
            onError(if (e is ActivityNotFoundException) "No app on this phone can do that" else "Could not open the file picker")
        }
    }
}

private fun LocationManager.enabledMapLocationProviders(): List<String> =
    listOf("fused", LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER)
        .filter { runCatching { isProviderEnabled(it) }.getOrDefault(false) }

@SuppressLint("MissingPermission")
private fun LocationManager.recentMapLocation(providers: List<String>, now: Long, maxAgeNs: Long = 120_000_000_000L): Location? =
    providers.mapNotNull { runCatching { getLastKnownLocation(it) }.getOrNull() }
        .filter { now - it.elapsedRealtimeNanos in 0 until maxAgeNs }
        .maxByOrNull { it.elapsedRealtimeNanos }

@Composable
internal actual fun rememberRecentMapFix(): suspend () -> RecentMapFix? {
    val context = LocalContext.current
    return remember<suspend () -> RecentMapFix?>(context) {
        {
            withContext(Dispatchers.IO) {
                val fine = ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED
                val coarse = ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED
                if (!fine && !coarse || !AppForeground.visible.value) return@withContext null
                val manager = context.getSystemService(LocationManager::class.java) ?: return@withContext null
                val providers = manager.enabledMapLocationProviders().filter { fine || it != LocationManager.GPS_PROVIDER }
                val now = SystemClock.elapsedRealtimeNanos()
                val location = manager.recentMapLocation(providers, now) ?: return@withContext null
                val observedAt = nowMillis() - (now - location.elapsedRealtimeNanos) / 1_000_000
                RecentMapFix(MapPoint(location.latitude, location.longitude), observedAt)
            }
        }
    }
}

@SuppressLint("MissingPermission")
private suspend fun Context.currentLocation(): Location {
    val lm = getSystemService(LocationManager::class.java) ?: throw CoreError("Location is unavailable on this device.")
    val enabled = lm.enabledMapLocationProviders()
    if (!LocationManagerCompat.isLocationEnabled(lm)) throw CoreError("Turn on Location in Android settings, then retry.")
    val fine = ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED
    val providers = if (fine) enabled else enabled.filter { it != LocationManager.GPS_PROVIDER }
    if (providers.isEmpty()) throw CoreError("This device has no available location source with the current permission.")
    lm.recentMapLocation(providers, SystemClock.elapsedRealtimeNanos(), 30_000_000_000L)?.let { return it }
    return firstCurrentLocation(providers, timeoutPerProviderMs = 8_000L) { provider ->
        try {
            suspendCancellableCoroutine<Location?> { result ->
                val cancellation = CancellationSignal()
                result.invokeOnCancellation { cancellation.cancel() }
                LocationManagerCompat.getCurrentLocation(lm, provider, cancellation, mainExecutor) { fix ->
                    if (result.isActive) result.resume(fix)
                }
            }
        } catch (_: IllegalArgumentException) {
            // Availability can change between checking a provider and requesting its fix.
            null
        }
    } ?: throw CoreError("Couldn’t get your current location. Retry where the phone can get a location fix.")
}

@Composable
actual fun rememberLocationRequest(onLocation: (lat: Double, lng: Double) -> Unit, onError: (String) -> Unit,
    permissionError: String): () -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val result by rememberUpdatedState(onLocation)
    val error by rememberUpdatedState(onError)
    val denied by rememberUpdatedState(permissionError)
    var request by remember(context) { mutableStateOf<Job?>(null) }
    fun readLocation() {
        if (request?.isActive == true) return
        request = scope.launch {
            AppForeground.await()
            try {
                val loc = context.currentLocation()
                currentCoroutineContext().ensureActive()
                result(loc.latitude, loc.longitude)
            } catch (e: Exception) {
                e.rethrowCancellation()
                error(if (e is SecurityException) denied else if (e is CoreError) e.message.orEmpty()
                    else "Couldn’t get your current location. Retry to look again.")
            }
        }
    }
    OnAppBackground {
        if (request?.isActive == true) {
            request?.cancel()
            error("Location lookup paused. Retry when Mux is open.")
        }
    }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { granted ->
        if (granted.values.any { it }) readLocation() else error(denied)
    }
    return {
        val fine = ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED
        val coarse = ContextCompat.checkSelfPermission(context, Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED
        if (fine || coarse) readLocation()
        else permission.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION))
    }
}

@Composable
actual fun rememberFileOpener(onError: (String) -> Unit): (path: String, mime: String) -> Unit {
    val context = LocalContext.current
    return { path, mime ->
        try {
            // A Quick Share arrival is opened where it is, with most's read grant passed on (nearby-share.md).
            val uri = if (isContentUri(path)) Uri.parse(path) else FileProvider.getUriForFile(context, context.fileAuthority(), File(path))
            val intent = Intent(Intent.ACTION_VIEW).setDataAndType(uri, mime.substringBefore(';').ifBlank { "*/*" })
                .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(intent)
        } catch (e: ActivityNotFoundException) {
            onError("No app on this phone opens this file")
        } catch (e: IllegalArgumentException) {
            onError("This file cannot be opened")
        }
    }
}

@Composable
actual fun rememberUrlOpener(onError: (String) -> Unit): (url: String) -> Unit {
    val context = LocalContext.current
    return { url ->
        try {
            val uri = Uri.parse(url)
            val intent = if (uri.scheme == "smsto") {
                Intent(Intent.ACTION_SENDTO, uri).apply {
                    android.provider.Telephony.Sms.getDefaultSmsPackage(context)?.let { setPackage(it) }
                }
            } else Intent(Intent.ACTION_VIEW, uri)
            context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        } catch (e: ActivityNotFoundException) {
            onError("No app on this phone opens this link")
        }
    }
}

private class AndroidAudioPlayer : AudioPlayer {
    private var player: MediaPlayer? = null
    private var current: String? = null

    override fun toggle(path: String) {
        val p = player
        if (p != null && current == path) {
            if (p.isPlaying) p.pause() else p.start()
            return
        }
        release()
        val mp = MediaPlayer()
        try {
            mp.setDataSource(path)
            mp.setOnCompletionListener { release() }
            mp.prepare()
            mp.start()
        } catch (e: Exception) {
            mp.release()
            return
        }
        player = mp
        current = path
    }

    override fun isPlaying(path: String): Boolean = current == path && runCatching { player?.isPlaying == true }.getOrDefault(false)

    override fun positionMs(path: String): Int = if (current == path) runCatching { player?.currentPosition ?: 0 }.getOrDefault(0) else 0

    fun release() {
        player?.release()
        player = null
        current = null
    }
}

@Composable
actual fun rememberAudioPlayer(): AudioPlayer {
    val player = remember { AndroidAudioPlayer() }
    DisposableEffect(player) { onDispose { player.release() } }
    return player
}

actual fun loadVideoFrame(path: String, maxSize: Int): ImageBitmap? = if (isContentUri(path)) loadContentThumbnail(path, maxSize, video = true) else runCatching {
    val r = MediaMetadataRetriever()
    try {
        r.setDataSource(path)
        r.getScaledFrameAtTime(0, MediaMetadataRetriever.OPTION_CLOSEST_SYNC, maxSize, maxSize)?.asImageBitmap()
    } finally {
        r.release()
    }
}.getOrNull()

/** The Voice clone page's device pickers (talk-mode.md "The Voice clone page"): any audio or video file, or a gallery video. */
@Composable
actual fun rememberClipPicker(
    onPicked: (PickedFile?) -> Unit,
    onError: (String) -> Unit,
    onImporting: (Boolean) -> Unit,
): (ClipPick) -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val picked by rememberUpdatedState(onPicked)
    val error by rememberUpdatedState(onError)
    val importing by rememberUpdatedState(onImporting)

    fun deliver(uri: Uri?) {
        if (uri == null) { picked(null); return }
        scope.launch {
            var staged: PickedFile? = null
            try {
                importVoiceClip(
                    copy = {
                        withContext(Dispatchers.IO) {
                            context.copyPicked(uri)?.also { staged = it }
                        }
                    },
                    onImporting = { importing(it) },
                    onPicked = {
                        picked(it)
                        staged = null
                    },
                    onError = { error(it) },
                )
            } finally {
                // Leaving the page cancels the result, even if the provider's stream finishes later.
                staged?.let { file ->
                    withContext(NonCancellable + Dispatchers.IO) { File(file.path).delete() }
                }
            }
        }
    }
    val document = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { deliver(it) }
    val video = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { deliver(it) }
    return { pick ->
        try {
            when (pick) {
                ClipPick.Audio -> document.launch(arrayOf("audio/*", "video/*"))
                ClipPick.Video -> video.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.VideoOnly))
            }
        } catch (e: ActivityNotFoundException) {
            error("No app on this phone can do that")
        }
    }
}
