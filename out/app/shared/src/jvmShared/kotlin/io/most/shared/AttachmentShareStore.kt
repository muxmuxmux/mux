package io.most.shared

import java.io.IOException
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.Path
import java.nio.file.StandardCopyOption.ATOMIC_MOVE
import java.nio.file.StandardCopyOption.REPLACE_EXISTING
import java.nio.file.attribute.FileTime
import java.util.concurrent.TimeUnit

internal val emailAttachmentKey = Regex("[a-f0-9]{64}")
private val shareTemporary = Regex("\\.share-[0-9]+\\.tmp")

/** A handoff path stays stable while a recipient or chooser may still need to open it. */
internal class AttachmentShareStore(
    private val root: Path,
    private val maxBytes: Long = 256L * 1024 * 1024,
    private val maxFiles: Int = 128,
    private val now: () -> Long = System::currentTimeMillis,
) {
    private val expiration = TimeUnit.DAYS.toMillis(7)

    @Synchronized fun stage(key: String, filename: String, source: Path): Path {
        require(emailAttachmentKey.matches(key)) { "Invalid attachment cache key" }
        if (Files.isSymbolicLink(root)) throw IOException("Attachment sharing storage is unavailable")
        val directory = root.resolve(key)
        if (Files.isSymbolicLink(directory)) throw IOException("Attachment sharing storage is unavailable")
        val stamp = now()
        val existing = existingShare(directory)
        if (existing != null) {
            Files.setLastModifiedTime(existing, FileTime.fromMillis(stamp))
            cleanup(stamp)
            return existing
        }

        val usage = cleanup(stamp)
        val size = Files.size(source)
        if (usage == null || usage.count >= maxFiles || size > maxBytes - usage.bytes) {
            throw IOException("Attachment sharing storage is full. Try again later or save the file to Downloads.")
        }
        Files.createDirectories(directory)
        val target = directory.resolve(shareFilename(filename))
        try {
            val temporary = Files.createTempFile(directory, ".share-", ".tmp")
            try {
                Files.copy(source, temporary, REPLACE_EXISTING)
                Files.setLastModifiedTime(temporary, FileTime.fromMillis(stamp))
                Files.move(temporary, target, ATOMIC_MOVE)
                return target
            } finally {
                Files.deleteIfExists(temporary)
            }
        } finally {
            runCatching { Files.delete(directory) }
        }
    }

    @Synchronized fun cleanup() {
        cleanup(now())
    }

    private data class Usage(val count: Int, val bytes: Long)

    private fun cleanup(stamp: Long): Usage? {
        if (Files.isSymbolicLink(root)) return null
        var bytes = 0L
        var count = 0
        if (!walkStorage(root) { file ->
                if (file.path.parent?.parent == root && emailAttachmentKey.matches(file.path.parent.fileName.toString())) {
                    val temporary = shareTemporary.matches(file.path.fileName.toString())
                    val expired = file.modified < stamp - expiration
                    val removed = (temporary || expired) && runCatching { Files.deleteIfExists(file.path) }.getOrDefault(false)
                    if (!removed) {
                        bytes += file.size
                        count++
                    }
                }
            }) return null
        if (Files.isDirectory(root, NOFOLLOW_LINKS)) {
            Files.newDirectoryStream(root).use { entries ->
                entries.asSequence().take(maxFiles * 4).forEach { directory ->
                    if (Files.isDirectory(directory, NOFOLLOW_LINKS) && emailAttachmentKey.matches(directory.fileName.toString())) {
                        // Also removes a directory left empty by interruption before the file was created.
                        runCatching { Files.delete(directory) }
                    }
                }
            }
        }
        return Usage(count, bytes)
    }

    private fun existingShare(directory: Path): Path? {
        if (!Files.isDirectory(directory, NOFOLLOW_LINKS)) return null
        return Files.newDirectoryStream(directory).use { files ->
            files.firstOrNull { Files.isRegularFile(it, NOFOLLOW_LINKS) && !shareTemporary.matches(it.fileName.toString()) }
        }
    }
}

private fun shareFilename(name: String): String {
    val basename = name.substringAfterLast('/').substringAfterLast('\\')
        .map { if (it.isISOControl() || it in ":*?\"<>|") '_' else it }.joinToString("").trim()
    if (basename.isBlank() || basename == "." || basename == ".." || shareTemporary.matches(basename)) return "attachment"
    val extension = galleryExtension(basename)
    return if (basename.length <= 60 || extension == null) basename.take(60)
        else basename.substringBeforeLast('.').take(59 - extension.length) + "." + extension
}
