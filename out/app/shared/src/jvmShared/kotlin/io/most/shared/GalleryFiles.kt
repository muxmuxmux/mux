package io.most.shared

import java.io.InputStream
import java.security.DigestInputStream
import java.security.MessageDigest

// Keep the token deterministic across the viewer and album actions, and preserve the format suffix.
internal fun galleryFileName(name: String, extension: String, open: () -> InputStream): String {
    val token = localFileDigest(open).take(24)
    val stem = name.substringAfterLast('/').substringAfterLast('\\').substringBeforeLast('.')
        .replace(Regex("[^\\p{L}\\p{N} _-]"), "_").trim().take(40).ifBlank { "Media" }
    return "$stem-$token.$extension"
}

internal fun localFileDigest(open: () -> InputStream): String {
    val digest = MessageDigest.getInstance("SHA-256")
    DigestInputStream(open(), digest).use { input ->
        val buffer = ByteArray(64 * 1024)
        while (input.read(buffer) != -1) Unit
    }
    return digest.digest().joinToString("") { "%02x".format(it) }
}

internal fun galleryExtension(name: String): String? =
    name.substringAfterLast('.', "").lowercase().takeIf { it.matches(Regex("[a-z0-9]{1,12}")) }

internal data class LocalMediaFormat(val mime: String, val extension: String) {
    fun filename(name: String): String =
        name.substringAfterLast('/').substringAfterLast('\\').substringBeforeLast('.')
            .ifBlank { "Media" } + "." + extension
}

private val mediaExtensions = mapOf(
    "image/jpeg" to "jpg", "image/png" to "png", "image/gif" to "gif",
    "image/webp" to "webp", "image/heic" to "heic", "image/heif" to "heif",
    "image/avif" to "avif", "image/bmp" to "bmp", "image/tiff" to "tiff",
    "image/svg+xml" to "svg", "video/mp4" to "mp4", "video/quicktime" to "mov",
    "video/webm" to "webm", "video/x-matroska" to "mkv", "video/3gpp" to "3gp",
    "video/x-msvideo" to "avi", "video/mpeg" to "mpeg", "video/ogg" to "ogv",
)

internal fun localMediaFormat(name: String, mime: String, open: () -> InputStream): LocalMediaFormat? {
    val header = ByteArray(64)
    val count = open().use { input ->
        var offset = 0
        while (offset < header.size) {
            val read = input.read(header, offset, header.size - offset)
            if (read <= 0) break
            offset += read
        }
        offset
    }
    if (count == 0) return null
    fun tag(offset: Int, text: String) =
        offset + text.length <= count && text.indices.all { header[offset + it].toInt() == text[it].code }
    val declared = mime.substringBefore(';').trim().lowercase()
    val detected = when {
        count >= 3 && header[0] == 0xff.toByte() && header[1] == 0xd8.toByte() &&
            header[2] == 0xff.toByte() -> "image/jpeg"
        count >= 8 && header[0] == 0x89.toByte() && tag(1, "PNG\r\n\u001a\n") -> "image/png"
        tag(0, "GIF87a") || tag(0, "GIF89a") -> "image/gif"
        tag(0, "RIFF") && tag(8, "WEBP") -> "image/webp"
        tag(0, "RIFF") && tag(8, "AVI ") -> "video/x-msvideo"
        tag(4, "ftyp") && count >= 12 -> when {
            tag(8, "avif") || tag(8, "avis") -> "image/avif"
            tag(8, "heic") || tag(8, "heix") || tag(8, "hevc") || tag(8, "hevx") -> "image/heic"
            tag(8, "mif1") || tag(8, "msf1") -> "image/heif"
            tag(8, "qt  ") -> "video/quicktime"
            tag(8, "3gp") -> "video/3gpp"
            declared.startsWith("image/") -> null
            else -> "video/mp4"
        }
        else -> null
    }
    val suffix = galleryExtension(name)
    val format = detected ?: declared.takeIf { (it.startsWith("image/") || it.startsWith("video/")) && '*' !in it }
        ?: if (suffix == "jpeg") "image/jpeg" else mediaExtensions.entries.firstOrNull { it.value == suffix }?.key
    return format?.let {
        val extension = mediaExtensions[it] ?: suffix ?: galleryExtension(".${it.substringAfter('/')}")
        extension?.let { ext -> LocalMediaFormat(format, ext) }
    }
}
