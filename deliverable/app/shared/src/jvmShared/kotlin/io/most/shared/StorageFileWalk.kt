package io.most.shared

import java.io.IOException
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.FileVisitResult
import java.nio.file.NoSuchFileException
import java.nio.file.SimpleFileVisitor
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

