package io.most.shared

import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.Path
import java.util.concurrent.TimeUnit

private val extractionName = Regex("part-([a-f0-9]{64})-[0-9]+\\.tmp")

/** Only completed or interrupted files from the Core attachment handoff are owned here. */
internal fun attachmentExtractionKey(root: Path, file: Path): String? {
    if (file.parent != root || Files.isSymbolicLink(root) || !Files.isRegularFile(file, NOFOLLOW_LINKS)) return null
    return extractionName.matchEntire(file.fileName.toString())?.groupValues?.get(1)
}

internal fun clearInterruptedAttachmentExtractions(root: Path, now: Long = System.currentTimeMillis()) {
    if (!Files.isDirectory(root, NOFOLLOW_LINKS)) return
    val cutoff = now - TimeUnit.HOURS.toMillis(1)
    walkStorage(root) {
        if (it.modified < cutoff && attachmentExtractionKey(root, it.path) != null) {
            runCatching { Files.deleteIfExists(it.path) }
        }
    }
}
