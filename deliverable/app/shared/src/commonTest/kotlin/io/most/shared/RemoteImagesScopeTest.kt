package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class RemoteImagesScopeTest {
    @Test
    fun loadOnceCoversTheWholeViewForTheSession() {
        val a = RemoteImagesScope("conv:test-1")
        a.setBlocked(1, true)
        a.setBlocked(2, true)
        assertEquals(setOf(1L, 2L), a.blockedItems)
        assertFalse(a.loadOnce)
        a.loadOnceHere()
        // A later email in the same view, and the same view opened again, load too.
        assertTrue(a.loadOnce)
        assertTrue(RemoteImagesScope("conv:test-1").loadOnce)
        assertFalse(RemoteImagesScope("conv:other").loadOnce)
    }

    @Test
    fun approvingClearsTheBlockedSetAndRefetches() {
        val s = RemoteImagesScope("person:test-2")
        s.setBlocked(5, true)
        s.setBlocked(6, false)
        assertEquals(setOf(5L), s.blockedItems)
        val before = s.version
        s.approved()
        assertTrue(s.blockedItems.isEmpty())
        assertEquals(before + 1, s.version)
    }
}
