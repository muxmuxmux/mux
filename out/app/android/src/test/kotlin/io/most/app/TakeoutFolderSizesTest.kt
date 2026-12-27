package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TakeoutFolderSizesTest {
    private val part1 = "content://example.com/tree/takeout-001.zip"
    private val part2 = "content://example.com/tree/takeout-002.zip"

    @Test fun aNewPartWaitsOneLookAndIsReadOnceItsSizeHolds() {
        val sizes = TakeoutFolderSizes()
        val first = sizes.look(mapOf(part1 to 100L), force = false)
        assertEquals(emptySet<String>(), first.ready)
        assertTrue(first.again)

        val growing = sizes.look(mapOf(part1 to 250L), force = false)
        assertEquals(emptySet<String>(), growing.ready)
        assertTrue(growing.again)

        val settled = sizes.look(mapOf(part1 to 250L), force = false)
        assertEquals(setOf(part1), settled.ready)
        assertFalse(settled.again)
    }

    @Test fun aRemovedPartDoesNotKeepAskingForAnotherLook() {
        val sizes = TakeoutFolderSizes()
        sizes.look(mapOf(part1 to 100L), force = false)
        assertEquals(setOf(part1), sizes.look(mapOf(part1 to 100L), force = false).ready)

        val emptied = sizes.look(emptyMap(), force = false)
        assertEquals(emptySet<String>(), emptied.ready)
        assertFalse(emptied.again)

        // The same document appearing again is a new file: it waits for its size to hold.
        val back = sizes.look(mapOf(part1 to 100L), force = false)
        assertEquals(emptySet<String>(), back.ready)
        assertTrue(back.again)
    }

    @Test fun anEmptyFileIsNeverReadAndStopsAskingOnceItsSizeHolds() {
        val sizes = TakeoutFolderSizes()
        assertTrue(sizes.look(mapOf(part1 to 0L), force = false).again)
        val held = sizes.look(mapOf(part1 to 0L), force = false)
        assertEquals(emptySet<String>(), held.ready)
        assertFalse(held.again)
    }

    @Test fun aNewPartBesideASettledOneStillAsksForAnotherLook() {
        val sizes = TakeoutFolderSizes()
        sizes.look(mapOf(part1 to 100L), force = false)
        sizes.look(mapOf(part1 to 100L), force = false)

        val arrived = sizes.look(mapOf(part1 to 100L, part2 to 40L), force = false)
        assertEquals(setOf(part1), arrived.ready)
        assertTrue(arrived.again)

        val both = sizes.look(mapOf(part1 to 100L, part2 to 40L), force = false)
        assertEquals(setOf(part1, part2), both.ready)
        assertFalse(both.again)
    }

    @Test fun importNowReadsEveryPartAtTheSizeItHas() {
        val sizes = TakeoutFolderSizes()
        val forced = sizes.look(mapOf(part1 to 100L, part2 to 0L), force = true)
        assertEquals(setOf(part1), forced.ready)
        assertFalse(forced.again)

        // The forced look recorded the sizes, so the next look reads the part without waiting again.
        val next = sizes.look(mapOf(part1 to 100L, part2 to 0L), force = false)
        assertEquals(setOf(part1), next.ready)
        assertFalse(next.again)
    }
}
