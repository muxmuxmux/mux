package io.most.shared

import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest
import java.util.zip.Inflater
import java.util.zip.InflaterInputStream
import java.util.zip.ZipInputStream

// Downloading and installing the mux voices (talk-mode.md "mux voices", apps.md "Text to speech:
// sherpa-onnx"): pinned files, resumed from the bytes already saved, each checked against its
// SHA-256, unpacked into a staging folder and moved into place in one rename.

/** Byte ranges of a remote file. */
interface RangeSource {
    /** The file's length. */
    fun length(url: String): Long
    /** Bytes [from] to [to] inclusive, or to the end when [to] is null. */
    fun open(url: String, from: Long, to: Long?): InputStream
}

/** HTTPS only, following redirects by hand so they stay on HTTPS (GitHub release assets redirect). */
class HttpRangeSource(private val userAgent: String = "mux") : RangeSource {
    private fun connect(url: String, range: String?): HttpURLConnection {
        var u = URL(url)
        repeat(6) {
            if (u.protocol != "https") throw IOException("Refusing a non-https download")
            val c = u.openConnection() as HttpURLConnection
            c.instanceFollowRedirects = false
            c.connectTimeout = 20_000
            c.readTimeout = 30_000
            c.setRequestProperty("User-Agent", userAgent)
            if (range != null) c.setRequestProperty("Range", range)
            val code = c.responseCode
            if (code in 300..399) {
                val next = c.getHeaderField("Location") ?: throw IOException("Redirect without a location")
                c.disconnect()
                u = URL(u, next)
                return@repeat
            }
            if (code == 200 || code == 206) return c
            c.disconnect()
            throw IOException("Download failed (HTTP $code)")
        }
        throw IOException("Too many redirects")
    }

    override fun length(url: String): Long {
        val c = connect(url, "bytes=0-0")
        try {
            val cr = c.getHeaderField("Content-Range")
            return cr?.substringAfter('/')?.toLongOrNull() ?: c.contentLengthLong
        } finally {
            c.disconnect()
        }
    }

    override fun open(url: String, from: Long, to: Long?): InputStream {
        val c = connect(url, "bytes=$from-${to ?: ""}")
        // A server that ignores the range sends the whole file; only acceptable from the start.
        if (c.responseCode == 200 && from != 0L) {
            c.disconnect()
            throw IOException("The server can't resume this download")
        }
        return c.inputStream
    }
}

/** What to keep from one downloaded file. */
sealed class VoiceAsset {
    abstract val name: String
    abstract val url: String
    /** Bytes transferred for it. */
    abstract val downloadBytes: Long

    /** One entry of a remote zip, read by range ([entry]), checked after inflating, saved as [target]. */
    data class ZipEntry(
        override val name: String, override val url: String, val entry: String, val sha256: String,
        val size: Long, override val downloadBytes: Long, val target: String,
    ) : VoiceAsset()

    /** A whole file checked by [sha256], then unpacked: [keep] maps an entry to its target, or null to skip it. */
    data class Archive(
        override val name: String, override val url: String, val sha256: String, override val downloadBytes: Long,
        val format: Format, val keep: (String) -> String?,
    ) : VoiceAsset()

    enum class Format { TarBz2, Zip }
}

/** The pinned download for each platform (deps.lock). */
object MuxVoicesCatalog {
    private const val RELEASE = "https://github.com/k2-fsa/sherpa-onnx/releases/download"

    /** espeak-ng's English data only (apps.md "Text to speech: sherpa-onnx"). */
    val EnglishEspeak = setOf(
        "espeak-ng-data/phondata", "espeak-ng-data/phonindex", "espeak-ng-data/phontab",
        "espeak-ng-data/intonations", "espeak-ng-data/en_dict",
        "espeak-ng-data/lang/gmw/en", "espeak-ng-data/lang/gmw/en-US",
    )

    private fun voice(id: String, sha: String, bytes: Long, withEspeak: Boolean) = VoiceAsset.Archive(
        name = id, url = "$RELEASE/tts-models/vits-piper-en_US-$id-medium-int8.tar.bz2", sha256 = sha,
        downloadBytes = bytes, format = VoiceAsset.Format.TarBz2,
    ) { entry ->
        val rel = entry.substringAfter('/', "")
        when {
            rel == "en_US-$id-medium.onnx" -> "$id/model.onnx"
            rel == "tokens.txt" -> "$id/tokens.txt"
            withEspeak && rel in EnglishEspeak -> rel
            else -> null
        }
    }

    val voices = listOf(
        voice("kristin", "16289d7ee8e6b2311a0a0af6531a55f498f82499644a1bb6fddb991fe6fa950c", 20_882_061, withEspeak = true),
        voice("john", "2ea2f6cf88bba033be71c941d00cd4d2af35d23655b5d68b7fe8239d519f17b4", 20_800_096, withEspeak = false),
    )

    val android: List<VoiceAsset> = listOf(
        VoiceAsset.ZipEntry(
            name = "engine", url = "$RELEASE/v1.13.8/sherpa-onnx-static-link-onnxruntime-1.13.8.aar",
            entry = "jni/arm64-v8a/libsherpa-onnx-jni.so",
            sha256 = "b4a53d915c19cb6d09b1cdc9a8084be54419b647aab9097ffdfb46f30c3c4dd8",
            size = 24_169_352, downloadBytes = 8_985_687, target = "engine/libsherpa-onnx-jni.so",
        ),
    ) + voices

    val mac: List<VoiceAsset> = listOf(
        VoiceAsset.Archive(
            name = "engine", url = "$RELEASE/v1.13.8/sherpa-onnx-native-lib-osx-aarch64-1.13.8.jar",
            sha256 = "42e272180c8836127f024f3335d7afcdfb30fe0164b78330d5d449034e34ce34", downloadBytes = 9_460_832,
            format = VoiceAsset.Format.Zip,
        ) { entry ->
            when (entry) {
                "sherpa-onnx/native/osx-aarch64/libonnxruntime.dylib" -> "engine/libonnxruntime.dylib"
                "sherpa-onnx/native/osx-aarch64/libsherpa-onnx-jni.dylib" -> "engine/libsherpa-onnx-jni.dylib"
                else -> null
            }
        },
    ) + voices

    /** The install's version: a different one means the files must be downloaded again. */
    const val VERSION = "sherpa-onnx-1.13.8+piper-kristin-john-int8"
}

/**
 * Installs [assets] into [root]/installed. Downloads go to [root]/download as `.part` files and are
 * resumed from what is saved; [shouldStop] is polled between chunks (a cancel, a lost Wi-Fi).
 */
class MuxVoicesInstaller(
    private val root: File,
    private val assets: List<VoiceAsset>,
    private val source: RangeSource,
    private val shouldStop: () -> Boolean = { false },
) {
    val installed = File(root, "installed")
    private val download = File(root, "download")
    private val marker = File(installed, "version")

    val totalDownloadBytes: Long get() = assets.sumOf { it.downloadBytes }

    fun isInstalled(): Boolean = marker.isFile && marker.readText() == MuxVoicesCatalog.VERSION

    /** Bytes saved so far toward the download, for a resumed progress bar. */
    fun downloadedBytes(): Long = assets.sumOf { a -> partFile(a).length().coerceAtMost(a.downloadBytes) }

    private fun partFile(a: VoiceAsset) = File(download, "${a.name}.part")

    /** Downloads, checks and installs; throws [StoppedException] when [shouldStop] asked to stop. */
    fun install(progress: (done: Long, total: Long) -> Unit) {
        download.mkdirs()
        val staging = File(root, "staging")
        staging.deleteRecursively()
        staging.mkdirs()
        val total = totalDownloadBytes
        var before = 0L
        for (a in assets) {
            val base = before
            when (a) {
                is VoiceAsset.ZipEntry -> {
                    val (offset, compressed, method) = zipEntryLocation(a)
                    val part = fetch(a.url, partFile(a), offset, compressed) { progress(base + it, total) }
                    val out = File(staging, a.target).apply { parentFile.mkdirs() }
                    inflateEntry(part, method, out)
                    check(out.length() == a.size && sha256(out) == a.sha256) { "${a.name} failed its integrity check" }
                }
                is VoiceAsset.Archive -> {
                    val length = a.downloadBytes
                    val part = fetch(a.url, partFile(a), 0, length) { progress(base + it, total) }
                    if (sha256(part) != a.sha256) {
                        part.delete()
                        throw IOException("${a.name} failed its integrity check")
                    }
                    unpack(part, a, staging)
                }
            }
            before += a.downloadBytes
        }
        File(staging, "version").writeText(MuxVoicesCatalog.VERSION)
        installed.deleteRecursively()
        if (!staging.renameTo(installed)) throw IOException("Could not install the voices")
        download.deleteRecursively()
        progress(total, total)
    }

    /** Removes the voices and any partial download. */
    fun delete() {
        installed.deleteRecursively()
        download.deleteRecursively()
        File(root, "staging").deleteRecursively()
    }

    /** Bytes of the installed voices on disk. */
    fun installedBytes(): Long = installed.walkBottomUp().filter { it.isFile }.sumOf { it.length() }

    class StoppedException : IOException("Stopped")

    /** Saves bytes [offset]..[offset]+[length] of [url] into [part], continuing from what it holds. */
    private fun fetch(url: String, part: File, offset: Long, length: Long, onBytes: (Long) -> Unit): File {
        if (part.length() > length) part.delete()
        var have = part.length()
        onBytes(have)
        if (have == length) return part
        source.open(url, offset + have, offset + length - 1).use { input ->
            FileOutputStream(part, true).use { out ->
                val buf = ByteArray(256 * 1024)
                var reported = have
                while (have < length) {
                    if (shouldStop()) throw StoppedException()
                    val r = input.read(buf, 0, minOf(buf.size.toLong(), length - have).toInt())
                    if (r < 0) throw IOException("The download ended early")
                    out.write(buf, 0, r)
                    have += r
                    if (have - reported >= 512 * 1024 || have == length) {
                        reported = have
                        onBytes(have)
                    }
                }
            }
        }
        return part
    }

    /** The data offset, compressed size and method of a zip entry, from the remote zip's directory. */
    private fun zipEntryLocation(a: VoiceAsset.ZipEntry): Triple<Long, Long, Int> {
        val total = source.length(a.url)
        val tailStart = maxOf(0L, total - 65_557)
        val tail = source.open(a.url, tailStart, total - 1).use { it.readBytes() }
        val entry = findZipEntry(tail, tailStart) { from, to -> source.open(a.url, from, to).use { it.readBytes() } }
            .firstOrNull { it.name == a.entry } ?: throw IOException("${a.entry} is not in the archive")
        if (entry.compressedSize != a.downloadBytes) throw IOException("${a.name} changed upstream")
        val local = source.open(a.url, entry.localHeaderOffset, entry.localHeaderOffset + 29).use { it.readBytes() }
        if (le32(local, 0) != 0x04034b50L) throw IOException("Bad zip entry header")
        val nameLen = le16(local, 26)
        val extraLen = le16(local, 28)
        return Triple(entry.localHeaderOffset + 30 + nameLen + extraLen, entry.compressedSize, entry.method)
    }

    private fun inflateEntry(part: File, method: Int, out: File) {
        part.inputStream().buffered().use { raw ->
            val input: InputStream = when (method) {
                0 -> raw
                8 -> InflaterInputStream(raw, Inflater(true), 64 * 1024)
                else -> throw IOException("Unsupported zip method $method")
            }
            FileOutputStream(out).use { input.copyTo(it, 256 * 1024) }
        }
    }

    private fun unpack(part: File, a: VoiceAsset.Archive, staging: File) {
        part.inputStream().buffered(256 * 1024).use { raw ->
            when (a.format) {
                VoiceAsset.Format.TarBz2 -> readTar(Bzip2InputStream(raw)) { name, _, data -> save(staging, a.keep(name), data) }
                VoiceAsset.Format.Zip -> ZipInputStream(raw).use { zip ->
                    while (true) {
                        val e = zip.nextEntry ?: break
                        if (!e.isDirectory) save(staging, a.keep(e.name), zip)
                    }
                }
            }
        }
    }

    private fun save(staging: File, target: String?, data: InputStream) {
        if (target == null) return
        val out = File(staging, target).canonicalFile
        if (!out.path.startsWith(staging.canonicalPath + File.separator)) throw IOException("Bad path in archive")
        out.parentFile.mkdirs()
        FileOutputStream(out).use { data.copyTo(it, 256 * 1024) }
    }
}

/** One central-directory record of a zip. */
data class ZipDirEntry(val name: String, val method: Int, val compressedSize: Long, val size: Long, val crc: Long, val localHeaderOffset: Long)

/**
 * The central directory of a zip whose last bytes are [tail] (starting at [tailStart] in the file);
 * [read] fetches the directory when it is not inside the tail.
 */
fun findZipEntry(tail: ByteArray, tailStart: Long, read: (Long, Long) -> ByteArray): List<ZipDirEntry> {
    var eocd = -1
    for (i in tail.size - 22 downTo 0) if (le32(tail, i) == 0x06054b50L) { eocd = i; break }
    if (eocd < 0) throw IOException("Not a zip archive")
    val cdSize = le32(tail, eocd + 12)
    val cdOffset = le32(tail, eocd + 16)
    if (cdSize == 0xffffffffL || cdOffset == 0xffffffffL) throw IOException("zip64 archives are not supported")
    val cd = if (cdOffset >= tailStart && cdOffset + cdSize <= tailStart + tail.size) {
        tail.copyOfRange((cdOffset - tailStart).toInt(), (cdOffset - tailStart + cdSize).toInt())
    } else read(cdOffset, cdOffset + cdSize - 1)
    val out = ArrayList<ZipDirEntry>()
    var p = 0
    while (p + 46 <= cd.size && le32(cd, p) == 0x02014b50L) {
        val n = le16(cd, p + 28)
        val e = le16(cd, p + 30)
        val c = le16(cd, p + 32)
        out += ZipDirEntry(
            name = String(cd, p + 46, n, Charsets.UTF_8), method = le16(cd, p + 10),
            compressedSize = le32(cd, p + 20), size = le32(cd, p + 24), crc = le32(cd, p + 16),
            localHeaderOffset = le32(cd, p + 42),
        )
        p += 46 + n + e + c
    }
    return out
}

private fun le16(b: ByteArray, i: Int): Int = (b[i].toInt() and 0xff) or ((b[i + 1].toInt() and 0xff) shl 8)
private fun le32(b: ByteArray, i: Int): Long = le16(b, i).toLong() or (le16(b, i + 2).toLong() shl 16)

internal fun sha256(f: File): String {
    val md = MessageDigest.getInstance("SHA-256")
    f.inputStream().use { input ->
        val buf = ByteArray(256 * 1024)
        while (true) {
            val r = input.read(buf)
            if (r < 0) break
            md.update(buf, 0, r)
        }
    }
    return md.digest().joinToString("") { "%02x".format(it) }
}
