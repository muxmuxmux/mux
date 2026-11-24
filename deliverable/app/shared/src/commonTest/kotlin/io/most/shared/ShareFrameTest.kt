package io.most.shared

import kotlin.math.sqrt
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** Sharing a picture's frame and branding, and the map's blobs of faces (graph.md). */
class ShareFrameTest {
    private val viewW = 1080f
    private val viewH = 1900f
    private val margin = 48f
    private val top = 132f
    private val bottom = 252f

    /** The frame starts square, as wide as the view allows, centred above the controls. */
    @Test
    fun frameStartsSquare() {
        val f = ShareFrameGeometry.initial(viewW, viewH, margin, top, bottom)
        assertEquals(f.width, f.height)
        assertEquals(viewW - 2 * margin, f.width)
        assertEquals(viewW / 2, f.centerX)
        assertEquals((top + viewH - bottom) / 2, f.top + f.height / 2)
        // Landscape: the height limits the square.
        val wide = ShareFrameGeometry.initial(1900f, 1000f, margin, top, bottom)
        assertEquals(1000f - top - bottom, wide.width)
        assertEquals(wide.width, wide.height)
    }

    /** Dragging the edges changes the height only, within a third of the width and the space available. */
    @Test
    fun frameEdgesMove() {
        val f = ShareFrameGeometry.initial(viewW, viewH, margin, top, bottom)
        val taller = ShareFrameGeometry.dragEdge(f, topEdge = true, dy = -100f, viewH, top, bottom)
        assertEquals(f.bottom, taller.bottom)
        assertEquals(f.height + 100f, taller.height)
        assertEquals(f.width, taller.width)
        val maxed = ShareFrameGeometry.dragEdge(taller, topEdge = true, dy = -5000f, viewH, top, bottom)
        assertEquals(top, maxed.top)
        val low = ShareFrameGeometry.dragEdge(maxed, topEdge = false, dy = 5000f, viewH, top, bottom)
        assertEquals(viewH - bottom, low.bottom)
        val squashed = ShareFrameGeometry.dragEdge(low, topEdge = false, dy = -5000f, viewH, top, bottom)
        assertEquals(low.width / 3, squashed.height, 0.01f)
        val squashedTop = ShareFrameGeometry.dragEdge(low, topEdge = true, dy = 5000f, viewH, top, bottom)
        assertEquals(low.width / 3, squashedTop.height, 0.01f)
        assertEquals(low.bottom, squashedTop.bottom)
    }

    /** The export is exactly the framed pixels, inside the view, drawn up to twice as large. */
    @Test
    fun frameToCrop() {
        val f = FrameRect(48.4f, 300.6f, 983.2f, 655.0f)
        val c = exportCrop(f, viewW, viewH)
        assertEquals(PixelCrop(48, 301, 984, 655), c)
        // A frame past the view's edge is cut to the view.
        assertEquals(PixelCrop(0, 1800, 100, 100), exportCrop(FrameRect(-20f, 1800f, 120f, 300f), viewW, viewH))
        assertEquals(2f, exportScale(PixelCrop(0, 0, 984, 655)))
        assertEquals(1f, exportScale(PixelCrop(0, 0, 3000, 1000)))
        assertEquals(2048f / 1400f, exportScale(PixelCrop(0, 0, 1400, 700)), 1e-4f)
    }

    /** The mark and wordmark sit in the bottom right corner, inside the picture, the wordmark rightmost. */
    @Test
    fun brandingBottomRight() {
        for ((w, h) in listOf(1968f to 1310f, 600f to 300f, 4000f to 4000f)) {
            val textW = 120f; val textH = brandMarkSize(w, h) * 0.7f
            val b = brandLayout(w, h, textW, textH)
            val mark = brandMarkSize(w, h)
            assertTrue(mark in 32f..160f)
            assertEquals(mark, b.mark.width, 0.01f)
            // Bottom right: the wordmark ends half a mark from the right edge, the mark half a mark above the bottom.
            assertEquals(w - mark / 2, b.textLeft + textW, 0.01f)
            assertEquals(h - mark / 2, b.mark.bottom, 0.01f)
            assertTrue(b.mark.right <= b.textLeft, "mark left of the wordmark")
            assertTrue(b.mark.left > w / 2 && b.mark.top > h / 2, "in the bottom right quarter")
            assertTrue(b.textTop >= b.mark.top && b.textTop + textH <= b.mark.bottom + 0.01f, "wordmark centred on the mark")
        }
        assertEquals("most", ShareBrand.Wordmark)
    }

    /** Every member is placed, no two faces overlap, and the radius grows as √n. */
    @Test
    fun blobPacking() {
        for (n in listOf(1, 2, 3, 4, 7, 8, 9, 20, 61, 200, 500)) {
            val face = blobFaceDp(n)
            assertTrue(face in 16f..30f)
            val b = blobLayout(n, face)
            assertEquals(n, b.size)
            for (i in 0 until n) {
                assertTrue(sqrt(b.x[i] * b.x[i] + b.y[i] * b.y[i]) + face / 2 <= b.radius + 0.01f, "n=$n face $i inside")
                for (j in i + 1 until n) {
                    val dx = b.x[i] - b.x[j]; val dy = b.y[i] - b.y[j]
                    assertTrue(sqrt(dx * dx + dy * dy) >= face - 0.01f, "n=$n faces $i and $j overlap")
                }
            }
            if (n >= 9) {
                // In face units, radius / √n stays within a narrow band: a round blob, not a line.
                val k = b.radius / face / sqrt(n.toFloat())
                assertTrue(k in 0.55f..0.95f, "n=$n radius ${b.radius} face $face ratio $k")
            }
        }
        assertEquals(30f, blobFaceDp(8))
        assertEquals(16f, blobFaceDp(5000))
        assertEquals(listOf(6, 12, 18), (1..3).map { blobRingCapacity(it) })
        // A tap finds the face under it.
        val b = blobLayout(20, 30f)
        assertEquals(7, blobFaceAt(b, 30f, b.x[7] + 3f, b.y[7] - 2f))
        assertEquals(-1, blobFaceAt(b, 30f, b.radius + 40f, 0f))
    }

    /** Overlapping neighbours shrink to fit, not below half; blobs far apart keep their size. */
    @Test
    fun blobsMakeRoom() {
        val s = fitBlobScales(floatArrayOf(0f, 100f, 1000f), floatArrayOf(0f, 0f, 0f), floatArrayOf(60f, 60f, 60f), gap = 4f)
        assertEquals((100f - 4f) / 120f, s[0], 1e-4f)
        assertEquals(s[0], s[1])
        assertEquals(1f, s[2])
        val tight = fitBlobScales(floatArrayOf(0f, 10f), floatArrayOf(0f, 0f), floatArrayOf(60f, 60f), gap = 4f)
        assertEquals(0.5f, tight[0])
    }

    /** At person zoom, people of one city become one blob holding them all. */
    @Test
    fun personZoomBlobs() {
        val cs = listOf(
            GraphMapCluster("p:1", "Alice", 45.42, -75.69, 1, listOf(1)),
            GraphMapCluster("p:2", "Bob", 45.42, -75.69, 1, listOf(2)),
            GraphMapCluster("p:3", "Carol", 48.15, 17.11, 1, listOf(3)),
        )
        val blobs = personBlobs(cs)
        assertEquals(2, blobs.size)
        assertEquals(listOf(1L, 2L), blobs.first { it.people.size == 2 }.people)
        assertEquals("p:3", blobs.first { it.people.size == 1 }.key)
    }
}
