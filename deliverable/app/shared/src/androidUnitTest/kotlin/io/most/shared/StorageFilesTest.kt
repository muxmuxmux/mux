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
    fun limitTrimsOldestAndWritesStayBoundedAfterReopen() = fixture { root ->
        var settings = CachePolicy()
        val allowed: (Path) -> Boolean = { Regex("entry[0-9]").matches(it.toString()) }
        fun open() = ManagedFileCache(root, allowed, { settings }, { settings = it; true })
        val cache = open()
        val payload = ByteArray(600 * 1024)
        cache.write("entry1", payload, cache.read("entry1"))
        Files.setLastModifiedTime(root.resolve("entry1"), FileTime.fromMillis(1))
        cache.write("entry2", payload, cache.read("entry2"))
        assertTrue(cache.update(CachePolicy(limitMiB = 1)))
        assertNull(cache.read("entry1").data)
        assertNotNull(cache.read("entry2").data)
        val reopened = open()
        assertEquals(CachePolicy(limitMiB = 1), reopened.policy())
        reopened.write("entry3", payload, reopened.read("entry3"))
        assertNull(reopened.read("entry2").data)
        assertEquals(payload.size, reopened.read("entry3").data?.bytes?.size)
        reopened.write("entry4", ByteArray(2 * MiB.toInt()), reopened.read("entry4"))
        assertNotNull(reopened.read("entry3").data)
        assertNull(reopened.read("entry4").data)
    }

    @Test
    fun clearAndDiskOffBlockInflightWritesAndPreserveOtherFiles() = fixture { root ->
        val owned = Files.createDirectory(root.resolve("owned"))
        val original = Files.write(root.resolve("original"), "keep".toByteArray())
        Files.write(owned.resolve("unrecognized"), "keep".toByteArray())
        Files.createSymbolicLink(owned.resolve("entry2"), original)
        var settings = CachePolicy()
        fun open() = ManagedFileCache(owned, { Regex("entry[0-9]").matches(it.toString()) }, { settings }, { settings = it; true })
        val cache = open()
        val payload = byteArrayOf(1)
        cache.write("entry1", payload, cache.read("entry1"))
        val partial = Files.write(owned.resolve("entry1.most-tmp-123.tmp"), payload)
        val inflight = cache.read("entry1")
        assertTrue(cache.clear())
        cache.write("entry1", payload, inflight)
        assertFalse(Files.exists(owned.resolve("entry1")))
        assertFalse(Files.exists(partial))
        assertTrue(Files.isSymbolicLink(owned.resolve("entry2")))
        cache.write("entry2", payload, cache.read("entry2"))
        assertEquals("keep", Files.readAllBytes(original).decodeToString())
        assertEquals("keep", Files.readAllBytes(owned.resolve("unrecognized")).decodeToString())

        val beforeOff = cache.read("entry3")
        assertTrue(cache.update(CachePolicy(store = false)))
        val reopened = open()
        assertFalse(reopened.policy().store)
        reopened.write("entry3", payload, reopened.read("entry3"))
        assertFalse(Files.exists(owned.resolve("entry3")))
        assertTrue(cache.update(CachePolicy()))
        cache.write("entry3", payload, beforeOff)
        assertFalse(Files.exists(owned.resolve("entry3")))
    }
}
