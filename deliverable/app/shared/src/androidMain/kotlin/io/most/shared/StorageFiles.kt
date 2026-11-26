package io.most.shared

import java.io.IOException
import java.nio.file.FileVisitResult
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.NoSuchFileException
import java.nio.file.Path
import java.nio.file.SimpleFileVisitor
import java.nio.file.StandardCopyOption.ATOMIC_MOVE
import java.nio.file.StandardCopyOption.REPLACE_EXISTING
import java.nio.file.attribute.BasicFileAttributes
import java.util.concurrent.TimeUnit

internal data class StorageFile(val path: Path, val size: Long, val modified: Long)

internal fun walkStorage(root: Path, checkpoint: () -> Unit = {}, visit: (StorageFile) -> Unit): Boolean {
    var complete = true
    var visited = 0
    val started = System.nanoTime()

    fun next(): FileVisitResult {
        checkpoint()
        if (++visited <= 250_000 && System.nanoTime() - started < TimeUnit.SECONDS.toNanos(10)) {
            return FileVisitResult.CONTINUE
        }
        complete = false
        return FileVisitResult.TERMINATE
    }

    try {
        Files.walkFileTree(root, emptySet(), 48, object : SimpleFileVisitor<Path>() {
            override fun preVisitDirectory(dir: Path, attrs: BasicFileAttributes) = next()

            override fun visitFile(file: Path, attrs: BasicFileAttributes): FileVisitResult {
                val result = next()
                if (result == FileVisitResult.CONTINUE) {
                    if (attrs.isRegularFile) visit(StorageFile(file, attrs.size(), attrs.lastModifiedTime().toMillis()))
                    if (attrs.isDirectory) complete = false
                }
                return result
            }

            override fun visitFileFailed(file: Path, exc: IOException): FileVisitResult {
                if (exc !is NoSuchFileException) complete = false
                return next()
            }

            override fun postVisitDirectory(dir: Path, exc: IOException?): FileVisitResult {
                if (exc != null) complete = false
                return next()
            }
        })
    } catch (_: IOException) {
        complete = false
    }
    return complete
}

internal const val MiB = 1024L * 1024
internal data class CachePolicy(val store: Boolean = true, val limitMiB: Int = 0) {
    init { require(limitMiB in 0..1024) }
}

/** One process-wide owner per cache. Reads consume bytes under the lock, never a borrowed path. */
internal class ManagedFileCache(
    private val root: Path,
    private val owns: (Path) -> Boolean,
    private val load: () -> CachePolicy,
    private val save: (CachePolicy) -> Boolean,
) {
    private var generation = 0L
    private var current: CachePolicy? = null
    private var index: CacheIndex? = null

    @Synchronized fun policy(): CachePolicy = current ?: load().also { current = it }

    fun isOwned(file: Path): Boolean {
        if (!file.startsWith(root)) return false
        val relative = root.relativize(file)
        val name = relative.fileName.toString()
        if (owns(relative)) return true
        return TempName.matches(name) && owns(relative.resolveSibling(name.substringBefore(".most-tmp-")))
    }

    @Synchronized fun read(name: String): CacheRead {
        val policy = policy()
        val file = path(name)
        val data = if (policy.store && file != null && Files.isRegularFile(file, NOFOLLOW_LINKS)) {
            try {
                val length = Files.size(file)
                if (length > 5 * MiB) null else CachedBytes(Files.readAllBytes(file), Files.getLastModifiedTime(file, NOFOLLOW_LINKS).toMillis())
            } catch (_: IOException) { null }
        } else null
        return CacheRead(generation, data)
    }

    @Synchronized fun write(name: String, bytes: ByteArray, ticket: CacheRead) {
        if (ticket.generation != generation) return
        val policy = policy()
        if (!policy.store) return
        val file = path(name) ?: return
        val limit = policy.limitMiB * MiB
        if (limit != 0L && (bytes.size > limit || !trim(limit - bytes.size, replacing = file))) return
        try {
            Files.createDirectories(file.parent)
            val temporary = Files.createTempFile(file.parent, "${file.fileName}.most-tmp-", ".tmp")
            try {
                Files.write(temporary, bytes)
                Files.move(temporary, file, REPLACE_EXISTING, ATOMIC_MOVE)
                index?.put(StorageFile(file, bytes.size.toLong(), System.currentTimeMillis()))
            } finally {
                Files.deleteIfExists(temporary)
            }
        } catch (_: IOException) {
            // The caller still has the fetched bytes.
        }
    }

    @Synchronized fun update(policy: CachePolicy): Boolean {
        if (policy.limitMiB != policy().limitMiB) {
            index = null
            if (policy.limitMiB != 0 && !trim(policy.limitMiB * MiB)) return false
        }
        if (!save(policy)) return false
        current = policy
        generation++
        return true
    }

    @Synchronized fun clear(): Boolean {
        generation++
        index = null
        return trim(0, clear = true)
    }

    private fun path(name: String): Path? {
        val file = root.resolve(name).normalize()
        if (!file.startsWith(root) || !owns(root.relativize(file))) return null
        return if (safe(file)) file else null
    }

    private fun safe(file: Path): Boolean {
        var part: Path? = file
        while (part != null && part.startsWith(root)) {
            if (Files.isSymbolicLink(part)) return false
            part = part.parent
        }
        return true
    }

    private fun trim(target: Long, replacing: Path? = null, clear: Boolean = false): Boolean {
        if (Files.isSymbolicLink(root)) return false
        val files = index ?: CacheIndex().also { scanned ->
            if (!walkStorage(root) { if (isOwned(it.path)) scanned.put(it) }) return false
            index = scanned
        }
        val replacedSize = files.entries[replacing]?.size ?: 0
        if (!clear && files.bytes - replacedSize <= target) return true

        for (file in files.entries.values.sortedBy { it.modified }) {
            if (!clear && files.bytes - replacedSize <= target) break
            if (file.path == replacing) continue
            if (!safe(file.path)) {
                index = null
                return false
            }
            try {
                Files.deleteIfExists(file.path)
            } catch (_: IOException) {
                index = null
                return false
            }
            files.remove(file.path)
        }
        return files.bytes - replacedSize <= target
    }

    // Android can evict files independently. Until the next scan this index can overestimate
    // their size. The only app writer is this owner, so it cannot miss newly written files.
    private class CacheIndex {
        val entries = mutableMapOf<Path, StorageFile>()
        var bytes = 0L
            private set

        fun put(file: StorageFile) {
            bytes += file.size - (entries.put(file.path, file)?.size ?: 0)
        }

        fun remove(path: Path) {
            bytes -= entries.remove(path)?.size ?: 0
        }
    }

    private companion object {
        val TempName = Regex(".+\\.most-tmp-[0-9]+\\.tmp")
    }
}

internal data class CachedBytes(val bytes: ByteArray, val modified: Long) {
    fun fresh(maxAgeMs: Long) = System.currentTimeMillis() - modified < maxAgeMs
}

internal data class CacheRead(val generation: Long, val data: CachedBytes?)
