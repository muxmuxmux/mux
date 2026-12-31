package io.most.shared

import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.toComposeImageBitmap
import androidx.compose.ui.window.DialogWindow
import com.google.zxing.BarcodeFormat
import com.google.zxing.EncodeHintType
import com.google.zxing.qrcode.QRCodeWriter
import java.awt.Desktop
import java.awt.FileDialog
import java.awt.Frame
import java.awt.Toolkit
import java.awt.datatransfer.StringSelection
import java.io.File
import java.net.URI
import java.nio.file.Files
import java.text.Normalizer
import java.util.Locale
import javax.imageio.ImageIO
import javax.imageio.stream.ImageInputStream
import javax.imageio.stream.MemoryCacheImageInputStream
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

private const val Unavailable = "Unavailable on this Mac preview."

/** Window keyboard actions enter shared navigation through this stack. */
object DesktopBackActions {
    private val handlers = mutableListOf<() -> Unit>()
    internal fun add(handler: () -> Unit) { handlers.add(handler) }
    internal fun remove(handler: () -> Unit) { handlers.remove(handler) }
    fun back() { handlers.lastOrNull()?.invoke() }
}

@Composable actual fun PlatformBackHandler(enabled: Boolean, onBack: () -> Unit) {
    val current by rememberUpdatedState(onBack)
    DisposableEffect(enabled) {
        val handler = { current() }
        if (enabled) DesktopBackActions.add(handler)
        onDispose { if (enabled) DesktopBackActions.remove(handler) }
    }
}

@Composable actual fun PlatformPredictiveBackHandler(
    enabled: Boolean, onProgress: (Float) -> Unit, onCancel: () -> Unit, onBack: () -> Unit,
) = PlatformBackHandler(enabled, onBack)

@Composable actual fun ViewerDialog(
    edgeToEdge: Boolean, hideSystemBars: Boolean, onDismiss: () -> Unit, content: @Composable () -> Unit,
) = DialogWindow(onCloseRequest = onDismiss, title = "mux") {
    CompositionLocalProvider(LocalMacEmailWindow provides window, content = content)
}

actual fun normalizeNfkc(text: String): String = Normalizer.normalize(text, Normalizer.Form.NFKC)
actual fun platformLanguageName(code: String): String =
    Locale.forLanguageTag(code).getDisplayLanguage(Locale.ENGLISH).ifBlank { code }
@Composable actual fun rememberReducedMotion(): Boolean = false

internal fun desktopAppBuildInfo(launcherPath: String?, packagedVersion: String?): AppBuildInfo =
    if (!launcherPath.isNullOrBlank() && !packagedVersion.isNullOrBlank()) {
        AppBuildInfo(packagedVersion, 0, null)
    } else {
        AppBuildInfo("1.0.0", 1, null)
    }

@Composable actual fun rememberAppBuildInfo(): AppBuildInfo = remember {
    desktopAppBuildInfo(System.getProperty("jpackage.app-path"), System.getProperty("io.most.desktop.packageVersion"))
}
actual fun readBundledLicences(): String? = null

private fun openFile(path: String): String? =
    runCatching { Desktop.getDesktop().open(File(path)) }.exceptionOrNull()?.localizedMessage

private fun browse(url: String): String? = runCatching {
    val uri = URI(url)
    require(uri.scheme?.lowercase() in setOf("https", "http")) { "Unsupported link type." }
    Desktop.getDesktop().browse(uri)
}.exceptionOrNull()?.localizedMessage

@Composable actual fun rememberLinkPlatform(): LinkPlatform = remember {
    object : LinkPlatform {
        override fun open(url: String, how: LinkOpenHow, inAppBrowser: Boolean): String? =
            if (how == LinkOpenHow.AppOnly) Unavailable else browse(url)

        override fun share(url: String) {
            Toolkit.getDefaultToolkit().systemClipboard.setContents(StringSelection(url), null)
        }
    }
}

@Composable actual fun rememberUrlOpener(onError: (String) -> Unit): (String) -> Unit =
    { url -> browse(url)?.let(onError) }
@Composable actual fun rememberFileOpener(onError: (String) -> Unit): (String, String) -> Unit =
    { path, _ -> openFile(path)?.let(onError) }

internal actual fun reportCameraDraft(accepted: Boolean) = Unit

@Composable actual fun rememberPicker(
    imagesOnly: Boolean,
    onPicked: (PickSource, PickedFile?) -> Unit,
    onError: (String) -> Unit,
    onGalleryPicked: ((List<PickedFile>) -> Unit)?,
): (PickSource) -> Unit = { source ->
    if (source != PickSource.File && source != PickSource.Gallery) onError(Unavailable)
    else runCatching {
        val dialog = FileDialog(null as Frame?, "Choose a file", FileDialog.LOAD)
        try {
            val gallery = onGalleryPicked.takeIf { source == PickSource.Gallery }
            dialog.isMultipleMode = gallery != null
            dialog.isVisible = true
            if (gallery != null) gallery(dialog.files.map(::desktopPickedFile))
            else onPicked(source, dialog.files.firstOrNull()?.let(::desktopPickedFile))
        } finally {
            dialog.dispose()
        }
    }.onFailure { onError(it.localizedMessage ?: "Could not open the file picker.") }
}

internal fun desktopPickedFile(file: File): PickedFile =
    PickedFile(file.absolutePath, Files.probeContentType(file.toPath()) ?: "application/octet-stream", file.name)

actual fun decodeImage(bytes: ByteArray): ImageBitmap? =
    // From memory: ImageIO copies any other stream through a temporary file.
    runCatching { ImageIO.read(MemoryCacheImageInputStream(bytes.inputStream()))?.toComposeImageBitmap() }.getOrNull()

actual fun loadImageFile(path: String, maxSize: Int): ImageBitmap? {
    val file = File(path)
    val sampled = runCatching {
        ImageIO.createImageInputStream(file)?.use { readSampledDesktopImage(it, maxSize) }
    }.getOrNull()
    return sampled ?: loadMacHeifPreview(file, maxSize)
}

private fun readSampledDesktopImage(input: ImageInputStream, maxSize: Int): ImageBitmap? {
    val reader = ImageIO.getImageReaders(input).asSequence().firstOrNull() ?: return null
    try {
        reader.input = input
        val sample = (maxOf(reader.getWidth(0), reader.getHeight(0)) / maxSize.coerceAtLeast(1)).coerceAtLeast(1)
        val options = reader.defaultReadParam.apply { setSourceSubsampling(sample, sample, 0, 0) }
        return reader.read(0, options).toComposeImageBitmap()
    } finally {
        reader.dispose()
    }
}

/** An upright PNG of a HEIF [file], which ImageIO cannot read; null for any other file. */
internal fun macHeifPreview(file: File, maxSize: Int): ByteArray? {
    // Stored chat attachments are addressed by hash. Read their header to detect HEIF.
    val format = localMediaFormat("", "", file::inputStream) ?: return null
    if (!isHeifMime(format.mime) || !MacEmailNative.available) return null
    return MacMediaActions.heifPreview(file.path, maxSize)
}

private fun loadMacHeifPreview(file: File, maxSize: Int): ImageBitmap? = runCatching {
    val preview = macHeifPreview(file, maxSize) ?: return null
    MemoryCacheImageInputStream(preview.inputStream()).use { readSampledDesktopImage(it, maxSize) }
}.getOrNull()

actual fun loadImageUpright(path: String, maxSize: Int): ImageBitmap? =
    readDesktopPhoto(path, maxSize, upright = true)?.toComposeImageBitmap()

internal actual val profileCameraAvailable = false

actual fun writeSquareCrop(path: String, left: Float, top: Float, width: Float, height: Float, outPx: Int): String? =
    writeDesktopPhotoCrop(path, CropRect(left, top, width, height), outPx)
actual suspend fun findFace(path: String): FaceBox? = null
actual suspend fun findFaces(path: String): List<FaceBox> = emptyList()
actual fun copyContentPhoto(uri: String): String? = null
actual fun viewerImageInfo(path: String): ViewerImageInfo? = null
actual fun decodeViewerImage(path: String, info: ViewerImageInfo, sample: Int): ImageBitmap? = loadImageFile(path, 2048)
actual fun openViewerRegionSource(path: String): ViewerRegionSource? = null
actual fun fileSizeOf(path: String): Long = File(path).length()
actual fun loadVideoFrame(path: String, maxSize: Int): ImageBitmap? = null
actual fun pdfPageCount(path: String): Int = 0
actual fun renderPdfPage(path: String, index: Int, width: Int): ImageBitmap? = null
actual fun loadPdfFirstPage(path: String, maxSize: Int): ImageBitmap? = null
@Composable actual fun AnimatedMedia(path: String, isVideo: Boolean, modifier: Modifier) {
    if (isVideo) VideoPlayer(path, modifier)
    else {
        var image by remember(path) { mutableStateOf<ImageBitmap?>(null) }
        LaunchedEffect(path) { image = withContext(Dispatchers.IO) { loadImageFile(path, 1024) } }
        val loaded = image
        if (loaded != null) androidx.compose.foundation.Image(loaded, contentDescription = null, modifier = modifier)
        else androidx.compose.foundation.layout.Box(modifier)
    }
}

@Composable internal actual fun VideoPlayer(
    path: String, modifier: Modifier, onPlayback: ((Boolean) -> Unit)?, photoPlayback: PhotoVideoPlayback?,
    waitForFirstFrame: Boolean,
    onPresented: (() -> Unit)?,
    playing: Boolean,
    onPlayerError: ((Int, Int) -> Unit)?,
    onProgress: ((Long, Long) -> Unit)?,
    onEnded: (() -> Unit)?,
    loopSilently: Boolean,
) {
    if (waitForFirstFrame) androidx.compose.runtime.LaunchedEffect(path) { onPlayback?.invoke(true) }
    androidx.compose.material3.TextButton(onClick = {
        if (openFile(path) == null) onPresented?.invoke()
    }, modifier = modifier) { Text("Open video") }
}

@Composable internal actual fun rememberEmailAttachmentFiles(api: Api): EmailAttachmentFiles = remember(api) {
    EmailAttachmentFiles { id, attachment, preview ->
        val file = api.emailAttachment(id, attachment.part, preview)
        file.path.takeIf { it.isNotBlank() }?.let { EmailAttachmentFile(file, it) }
    }
}

private val macAttachmentShares by lazy {
    AttachmentShareStore(File(System.getProperty("user.home"), "Library/Caches/io.most/attachment-shares").toPath())
}

internal object MacMediaActions {
    external fun heifPreview(path: String, maxSize: Int): ByteArray?
    external fun share(owner: java.awt.Window, jawt: String, path: String): Boolean
    external fun openVideo(owner: java.awt.Window, jawt: String, path: String, loop: Boolean): Long
    external fun placeVideo(handle: Long, x: Int, y: Int, width: Int, height: Int)
    external fun videoState(handle: Long): Int
    external fun playVideo(handle: Long, playing: Boolean)
    external fun closeVideo(handle: Long)
}

@Composable actual fun rememberAttachmentActions(onError: (String) -> Unit, onDone: (String) -> Unit): AttachmentActions {
    val owner = LocalMacEmailWindow.current
    return object : AttachmentActions {
        override fun open(path: String, mime: String) { openFile(path)?.let(onError) }
        override fun openWith(path: String, mime: String) = open(path, mime)
        override suspend fun share(path: String, mime: String, name: String) {
            try {
                if (owner == null || !MacEmailNative.available) throw IllegalStateException()
                val file = withContext(Dispatchers.IO) {
                    val source = File(path)
                    val format = if (mime.startsWith("image/") || mime.startsWith("video/")) {
                        localMediaFormat(name, mime, source::inputStream)
                    } else null
                    val displayName = format?.filename(name) ?: name
                    val digest = localFileDigest(source::inputStream)
                    macAttachmentShares.stage(digest, displayName, source.toPath()).toString()
                }
                if (!MacMediaActions.share(owner, MacEmailNative.jawt, file)) onError("This file cannot be shared")
            } catch (e: Exception) {
                e.rethrowCancellation()
                onError("This file cannot be shared")
            } catch (_: UnsatisfiedLinkError) {
                onError("Sharing is unavailable in this build")
            }
        }
        override suspend fun saveToDownloads(path: String, mime: String, name: String) {
            withContext(Dispatchers.IO) {
                runCatching {
                    copyWithFreeName(File(path), File(System.getProperty("user.home"), "Downloads"), File(name).name)
                }
            }.fold({ onDone("Saved to Downloads") }, { onError(it.localizedMessage ?: "Could not save the file.") })
        }
    }
}

/** Copies [source] into [folder] as [name], or as "name (1)" and so on when that file is already there. */
internal fun copyWithFreeName(source: File, folder: File, name: String): File {
    val dot = name.lastIndexOf('.').takeIf { it > 0 } ?: name.length
    for (copy in 0..999) {
        val target = folder.resolve(if (copy == 0) name else "${name.substring(0, dot)} ($copy)${name.substring(dot)}")
        if (target.exists()) continue
        try {
            return source.copyTo(target)
        } catch (_: FileAlreadyExistsException) {
            // Another save took this name first.
        }
    }
    throw FileAlreadyExistsException(folder.resolve(name))
}

actual fun encodeQr(text: String): QrMatrix? = runCatching {
    // UTF-8 (with its ECI marker) only when the text needs it; plain ASCII stays readable everywhere.
    val hints = if (text.all { it.code < 128 }) emptyMap<EncodeHintType, String>() else mapOf(EncodeHintType.CHARACTER_SET to "UTF-8")
    val qr = QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 1, 1, hints)
    QrMatrix(qr.width, BooleanArray(qr.width * qr.height) { qr[it % qr.width, it / qr.width] })
}.getOrNull()

internal actual suspend fun logStoryVideoFailure(
    stage: StoryVideoFailure, path: String?, mime: String, what: Int?, extra: Int?,
) = Unit

/** Friends' voices are Android only (talk-mode.md "Platforms"). */
@Composable actual fun rememberClipPicker(
    onPicked: (PickedFile?) -> Unit,
    onError: (String) -> Unit,
    onImporting: (Boolean) -> Unit,
): (ClipPick) -> Unit = { onError(Unavailable) }
