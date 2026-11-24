package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** The crop and the candidates of Choose photo (views.md "Choose photo"). */
class ChoosePhotoTest {
    private fun near(expected: Float, actual: Float) = assertEquals(expected, actual, 0.001f)

    @Test
    fun centredCropOfALandscapePhoto() {
        // 2000×1000 in a 500 px viewport: the middle 1000×1000 square.
        val r = cropRect(2000, 1000, 500f, 1f, 0f, 0f)
        near(0.25f, r.left); near(0f, r.top); near(0.5f, r.width); near(1f, r.height)
    }

    @Test
    fun zoomAndMoveStayInside() {
        // Zoomed 2×, a 500×500 square; moved far right, it stops at the left edge of the image.
        val r = cropRect(2000, 1000, 500f, 2f, 10_000f, 0f)
        near(0f, r.left); near(0.25f, r.width); near(0.25f, r.top)
    }

    @Test
    fun candidatesOncePerPicture() {
        val ids = listOf(
            IdentityInfo(id = 1, network = "whatsapp", nativeId = "1", avatar = "mxc://a"),
            IdentityInfo(id = 2, network = "telegram", nativeId = "2", avatar = "mxc://a"),
            IdentityInfo(id = 3, network = "signal", nativeId = "3", avatar = ""),
            IdentityInfo(id = 4, network = "messenger", nativeId = "4", avatar = "mxc://b"),
        )
        assertEquals(listOf("whatsapp/1", "messenger/4"), personPhotoCandidates(ids).map { it.key })
        assertEquals("", photoKey(null, group = false))
        assertEquals(null, photoKey(PhotoChoice(blob = "mxc://own"), group = false))
        assertEquals("telegram/2", photoKey(PhotoChoice(identity = "telegram/2"), group = false))
    }
}
