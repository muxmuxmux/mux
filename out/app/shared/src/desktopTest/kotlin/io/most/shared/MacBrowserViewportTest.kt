package io.most.shared

import androidx.compose.ui.geometry.Rect
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MacBrowserViewportTest {
    @Test
    fun browserStaysBesideTheFloatingConversation() {
        val bounds = Rect(150f, 80f, 1100f, 700f)
        val panel = Rect(710f, 180f, 1080f, 685f)
        val bubble = Rect(70f, 625f, 125f, 680f)
        assertEquals(Rect(150f, 80f, 710f, 700f), macBrowserViewport(bounds, listOf(bubble, panel)))
        assertEquals(bounds, macBrowserViewport(bounds, listOf(bubble)))
        assertNull(macBrowserViewport(bounds, listOf(bounds)))
    }
}
