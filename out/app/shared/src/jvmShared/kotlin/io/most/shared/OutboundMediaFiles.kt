package io.most.shared

import java.io.DataInputStream
import java.io.File
import java.io.IOException
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.Path
import kotlin.math.abs
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

private val outboundMediaWorker = Mutex()
private const val MaxPreparationInput = 512L * 1024 * 1024

internal actual suspend fun <T> withPreparedAttachment(
    file: PickedFile,
    kind: String,
    limits: MediaKind,
    videoThumbnail: Boolean,
    submit: suspend (PreparedAttachment) -> T,
): T {
    var scratch: File? = null
    try {
        val prepared = try {
            withTimeoutOrNull(180_000) {
                outboundMediaWorker.withLock {
                    withContext(Dispatchers.IO) {
                        prepareAttachment(file, kind, limits, videoThumbnail) {
                            scratch ?: outboundMediaScratch().also { scratch = it }
                        }
                    }
                }
            } ?: throw CoreError("Preparing this attachment took too long. Choose a smaller file.")
        } catch (_: IOException) {
            throw CoreError("Mux couldn’t read or prepare the attachment. Choose an accessible file and try again.")
        }
        // A failure from here on is the send's own: its outcome may be unknown, so it keeps its error.
        return submit(prepared)
    } finally {
        scratch?.let { directory ->
            withContext(NonCancellable + Dispatchers.IO) { removeMediaScratch(directory.toPath()) }
        }
    }
}

private fun outboundMediaScratch(): File {
    val root = Files.createDirectories(File(outboundMediaScratchRoot()).toPath())
    if (!Files.isDirectory(root, NOFOLLOW_LINKS)) throw IOException("The media cache is unavailable")
    val expiry = System.currentTimeMillis() - 24 * 60 * 60 * 1000
    Files.newDirectoryStream(root, "send-*").use { entries ->
        entries.asSequence().take(64).forEach { entry ->
            if (Files.isDirectory(entry, NOFOLLOW_LINKS) &&
                runCatching { Files.getLastModifiedTime(entry, NOFOLLOW_LINKS).toMillis() < expiry }.getOrDefault(false)
            ) removeMediaScratch(entry)
        }
    }
    return Files.createTempDirectory(root, "send-").toFile()
}

private fun removeMediaScratch(directory: Path) {
    if (!Files.isDirectory(directory, NOFOLLOW_LINKS)) return
    for (name in listOf("photo", "video.mp4", "thumbnail.jpg")) {
        runCatching { Files.deleteIfExists(directory.resolve(name)) }
    }
    runCatching { Files.deleteIfExists(directory) }
}

private suspend fun prepareAttachment(
    source: PickedFile,
    kind: String,
    limits: MediaKind,
    videoThumbnail: Boolean,
    scratch: () -> File,
): PreparedAttachment {
    val original = File(source.path)
    val format = outboundMediaMime(original)?.takeIf { it.startsWith("$kind/") }
        ?: throw CoreError("This attachment isn’t a readable ${if (kind == "image") "photo" else "video"}.")
    val video = if (kind == "video") {
        outboundVideoInfo(source.path) ?: throw CoreError("Mux couldn’t read this video. Choose a playable video file.")
    } else null
    val described = source.copy(
        mime = format,
        width = video?.width ?: source.width,
        height = video?.height ?: source.height,
        durationMs = video?.durationMs ?: source.durationMs,
    )
    if (limits.maxDurationS > 0 && described.durationMs / 1000.0 > limits.maxDurationS) {
        throw CoreError("This chat accepts videos up to ${limits.maxDurationS} seconds. Choose a shorter clip.")
    }
    val size = original.length()
    val file = if (limits.takes(format) && fitsSize(size, limits.maxSize)) described else {
        if (!limits.canFit(kind) || format == "image/gif" || size > MaxPreparationInput) throw attachmentFitError(kind)
        if (video == null) fitPhoto(described, limits, scratch()) else fitVideo(described, video, limits, scratch())
    }
    currentCoroutineContext().ensureActive()
    val thumbnail = if (video != null && videoThumbnail) {
        val output = File(scratch(), "thumbnail.jpg")
        val sentVideo = video.copy(width = file.width, height = file.height, durationMs = file.durationMs)
        if (!writeOutboundVideoThumbnail(file.path, output.path, sentVideo) ||
            output.length() !in 1L..1_000_000L || outboundMediaMime(output) != "image/jpeg"
        ) throw CoreError("Mux couldn’t create the preview Messenger needs for this video. Choose a different clip.")
        output.path
    } else null
    return PreparedAttachment(file, thumbnail)
}

private fun attachmentFitError(kind: String): CoreError = if (kind == "image") {
    CoreError("This photo couldn’t be fitted to this chat. Choose a smaller JPEG or PNG, or use File to send the original if available.")
} else {
    CoreError("This video couldn’t be fitted to this chat. Choose a shorter MP4, or use File to send the original if available.")
}

private fun fitsSize(bytes: Long, maxBytes: Long): Boolean = bytes > 0 && (maxBytes <= 0 || bytes <= maxBytes)

private suspend fun fitPhoto(source: PickedFile, limits: MediaKind, scratch: File): PickedFile {
    val output = File(scratch, "photo")
    for ((side, quality) in listOf(2560 to 90, 1600 to 82, 960 to 72)) {
        currentCoroutineContext().ensureActive()
        val photo = encodeOutboundPhoto(source.path, output.path, side, quality,
            jpegAllowed = limits.takes("image/jpeg"), pngAllowed = limits.takes("image/png"))
            ?: break
        if (outboundMediaMime(output) == photo.mime && limits.takes(photo.mime) && fitsSize(output.length(), limits.maxSize)) {
            return photo.copy(name = fittedFilename(source.name, if (photo.mime == "image/png") "png" else "jpg"))
        }
    }
    throw attachmentFitError("image")
}

private suspend fun fitVideo(
    source: PickedFile, video: OutboundVideo, limits: MediaKind, scratch: File,
): PickedFile {
    val output = File(scratch, "video.mp4")
    for (attempt in 0..1) {
        currentCoroutineContext().ensureActive()
        val fit = outboundVideoFit(video, limits.maxSize, attempt) ?: break
        output.delete()
        if (!encodeOutboundVideo(source.path, output.path, video, fit) ||
            !fitsSize(output.length(), limits.maxSize) || outboundMediaMime(output) != Mp4Mime
        ) continue
        val encoded = outboundVideoInfo(output.path) ?: continue
        // A stopped or size-truncated export must never be queued as if it were the whole clip.
        val durationTolerance = (video.durationMs / 40).coerceIn(100, 750)
        val aspect = video.width.toDouble() / video.height
        val encodedAspect = encoded.width.toDouble() / encoded.height
        if (encoded.hasAudio != video.hasAudio ||
            abs(encoded.durationMs - video.durationMs) > durationTolerance ||
            abs(encodedAspect / aspect - 1) > 0.05 ||
            limits.maxDurationS > 0 && encoded.durationMs / 1000.0 > limits.maxDurationS
        ) continue
        return PickedFile(output.path, Mp4Mime, fittedFilename(source.name, "mp4"),
            encoded.width, encoded.height, encoded.durationMs)
    }
    throw attachmentFitError("video")
}

private fun fittedFilename(name: String, extension: String): String =
    name.substringAfterLast('/').substringAfterLast('\\').substringBeforeLast('.')
        .take(110).ifBlank { "Attachment" } + "." + extension

/** Identify common still/video containers from the actual bytes. A video must also have a readable track. */
internal fun outboundMediaMime(file: File): String? {
    if (!file.isFile || file.length() < 12) return null
    val prefix = ByteArray(minOf(256L, file.length()).toInt())
    DataInputStream(file.inputStream()).use { it.readFully(prefix) }
    fun unsigned(index: Int) = prefix[index].toInt() and 255
    fun ascii(start: Int, size: Int) = prefix.decodeToString(start, start + size)
    return when {
        unsigned(0) == 255 && unsigned(1) == 216 && unsigned(2) == 255 -> "image/jpeg"
        unsigned(0) == 137 && ascii(1, 3) == "PNG" && ascii(4, 4) == "\r\n\u001a\n" -> "image/png"
        ascii(0, 6) in setOf("GIF87a", "GIF89a") -> "image/gif"
        ascii(0, 4) == "RIFF" && ascii(8, 4) == "WEBP" -> "image/webp"
        ascii(0, 4) == "RIFF" && ascii(8, 4) == "AVI " -> "video/x-msvideo"
        ascii(0, 2) == "BM" -> "image/bmp"
        ascii(0, 4) in setOf("II*\u0000", "MM\u0000*") -> "image/tiff"
        ascii(0, 4) == "OggS" -> "video/ogg"
        unsigned(0) == 0x1a && unsigned(1) == 0x45 && unsigned(2) == 0xdf && unsigned(3) == 0xa3 ->
            if ("webm" in ascii(4, prefix.size - 4)) "video/webm" else "video/x-matroska"
        ascii(4, 4) == "ftyp" -> when (val brand = ascii(8, 4)) {
            "heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1" -> "image/heif"
            "avif", "avis" -> "image/avif"
            "qt  " -> "video/quicktime"
            else -> if (brand.startsWith("3gp") || brand.startsWith("3g2")) "video/3gpp" else Mp4Mime
        }
        ascii(4, 4) in setOf("moov", "mdat", "wide") -> "video/quicktime"
        else -> null
    }
}
