package io.most.shared

import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.attribute.FileTime
import kotlin.io.path.createTempDirectory
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class StorageFilesTest {
    private fun fixture(block: (Path) -> Unit) {
        val root = createTempDirectory("most-storage")
        try {
            block(root)
        } finally {
            Files.walk(root).use { paths -> paths.sorted(Comparator.reverseOrder()).forEach { Files.delete(it) } }
        }
    }

    @Test
    fun scanIsCancellableAndSkipsFileAndDirectorySymlinks() = fixture { root ->
        val owned = Files.createDirectory(root.resolve("owned"))
        val external = Files.createDirectory(root.resolve("external"))
        val original = Files.write(external.resolve("original"), "original".toByteArray())
        Files.write(owned.resolve("entry"), "123".toByteArray())
        Files.createSymbolicLink(owned.resolve("file-link"), original)
        Files.createSymbolicLink(owned.resolve("dir-link"), external)
        val sizes = mutableListOf<Long>()
        assertTrue(walkStorage(owned) { sizes.add(it.size) })
        assertEquals(listOf(3L), sizes)
        assertFailsWith<InterruptedException> {
            walkStorage(owned, checkpoint = { throw InterruptedException() }) { error("Should stop before reading files") }
        }
    }

    @Test
    fun sharedLimitKeepsRecentlyUsedTilesAndEvictsAcrossBuckets() = fixture { root ->
        val maps = CacheBucket(Files.createDirectory(root.resolve("maps")), Regex("entry"))
        val previews = CacheBucket(Files.createDirectory(root.resolve("previews")), Regex("entry"))
        val logs = CacheBucket(Files.createDirectory(root.resolve("logs")), Regex("most\\.log\\.1"), temporary = false)
        val tile = Files.write(maps.root.resolve("entry"), byteArrayOf(1))
        java.io.RandomAccessFile(previews.root.resolve("entry").toFile(), "rw").use { it.setLength(16 * MiB) }
        java.io.RandomAccessFile(logs.root.resolve("most.log.1").toFile(), "rw").use { it.setLength(16 * MiB) }
        Files.setLastModifiedTime(tile, FileTime.fromMillis(1))
        Files.setLastModifiedTime(previews.root.resolve("entry"), FileTime.fromMillis(2))
        Files.setLastModifiedTime(logs.root.resolve("most.log.1"), FileTime.fromMillis(3))
        var settings = 64
        fun open() = CacheBudget(listOf(maps, previews, logs), { settings }, { settings = it; true }, { 10 })
        val budget = open()
        assertNotNull(budget.read(maps, "entry").data)
        assertTrue(budget.update(32))
        assertTrue(Files.exists(tile))
        assertFalse(Files.exists(previews.root.resolve("entry")))
        assertTrue(Files.exists(logs.root.resolve("most.log.1")))
        assertEquals(32, open().limitMiB())
    }

    @Test
    fun clearInvalidatesPendingWritesAndPreservesActiveLogAndBorrowedFiles() = fixture { root ->
        val owned = Files.createDirectory(root.resolve("owned"))
        val logDir = Files.createDirectory(root.resolve("logs"))
        val bucket = CacheBucket(owned, Regex("entry[0-9]"))
        val logs = CacheBucket(logDir, Regex("most\\.log\\.(1|closed-[0-9]+)"), temporary = false)
        val budget = CacheBudget(listOf(bucket, logs), { 32 }, { true })
        val payload = byteArrayOf(1)
        val original = Files.write(root.resolve("original"), "keep".toByteArray())
        val borrowed = Files.write(owned.resolve("unrecognized"), "keep".toByteArray())
        val active = Files.write(logDir.resolve("most.log"), "active log".toByteArray())
        val segment = Files.write(logDir.resolve("most.log.closed-42"), payload)
        Files.createSymbolicLink(owned.resolve("entry2"), original)
        budget.write(bucket, "entry1", payload, budget.read(bucket, "entry1"))
        val partial = Files.write(owned.resolve("entry1.most-tmp-123.tmp"), payload)
        val inflight = budget.read(bucket, "entry1")

        assertTrue(budget.clear())
        budget.write(bucket, "entry1", payload, inflight)
        assertNull(budget.read(bucket, "entry1").data)
        assertFalse(Files.exists(segment))
        assertFalse(Files.exists(partial))
        assertTrue(Files.isSymbolicLink(owned.resolve("entry2")))
        assertEquals("keep", Files.readAllBytes(original).decodeToString())
        assertEquals("keep", Files.readAllBytes(borrowed).decodeToString())
        assertEquals("active log", Files.readAllBytes(active).decodeToString())
        budget.write(bucket, "entry1", payload, budget.read(bucket, "entry1"))
        assertNotNull(budget.read(bucket, "entry1").data)
    }

    @Test
    fun rescanningANewClosedLogUsesTheSameBudget() = fixture { root ->
        val owned = Files.createDirectory(root.resolve("owned"))
        val logDir = Files.createDirectory(root.resolve("logs"))
        val bucket = CacheBucket(owned, Regex("entry"))
        val logs = CacheBucket(logDir, Regex("most\\.log\\.closed-[0-9]+"), temporary = false)
        val budget = CacheBudget(listOf(bucket, logs), { 32 }, { true })
        val cache = Files.write(owned.resolve("entry"), byteArrayOf(1))
        Files.setLastModifiedTime(cache, FileTime.fromMillis(1))
        assertTrue(budget.refresh())
        val active = Files.write(logDir.resolve("most.log"), byteArrayOf(2))
        java.io.RandomAccessFile(logDir.resolve("most.log.closed-42").toFile(), "rw").use { it.setLength(32 * MiB) }
        assertTrue(budget.refresh())
        assertFalse(Files.exists(cache))
        assertTrue(Files.exists(active))
        assertTrue(Files.exists(logDir.resolve("most.log.closed-42")))
    }

    @Test
    fun legacyLimitsMergeWithoutTreatingAnUnsetLimitAsZeroBudget() {
        assertEquals(96, initialCacheLimit(listOf(32, 32, 32)))
        assertEquals(2048, initialCacheLimit(listOf(1024, 1024, 1024)))
        assertEquals(1024, initialCacheLimit(listOf(32, 32, 0)))
    }
}
