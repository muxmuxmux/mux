package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class GooglePhotosTest {
    @Test
    fun exportLines() {
        val e = GPhotosExport(id = "abc", parts = 6, done = 0, expires = 0, expired = false)
        assertTrue(exportLine(e, 0).startsWith("Google Photos export ready · 6 parts · links expire "))
        assertTrue(exportLine(e.copy(done = 2), 0).contains("· 2 read ·"))
        assertEquals("Google Photos export read · 6 parts", exportLine(e.copy(done = 6), 0))
        assertTrue(exportLine(e.copy(expired = true), 0).startsWith("Links expired on "))
    }

    @Test
    fun partLines() {
        assertEquals("takeout-001.zip · reading 50% · 120 photos",
            partLine(GPhotosPart(name = "takeout-001.zip", state = "reading", size = 200, bytes = 100, sidecars = 120)))
        assertEquals("takeout-002.tgz · Waiting for Wi-Fi", partLine(GPhotosPart(name = "takeout-002.tgz", state = "waiting", error = "Waiting for Wi-Fi")))
        assertEquals("takeout-003.tgz · sign in again", partLine(GPhotosPart(name = "takeout-003.tgz", state = "sign_in")))
    }

    @Test
    fun faceFramingCentresTheFace() {
        // A 2000×1000 image, a face a tenth of the height wide at the right third.
        val (zoom, ox, oy) = faceFraming(2000, 1000, 500f, FaceBox(cx = 0.75f, cy = 0.5f, size = 0.1f))
        assertTrue(zoom > 4f && zoom <= 6f, "zoom $zoom")
        val r = cropRect(2000, 1000, 500f, zoom, ox, oy)
        assertEquals(0.75f, r.left + r.width / 2, 0.01f)
        assertEquals(0.5f, r.top + r.height / 2, 0.01f)
        // A face at the edge stays inside the image.
        val (z2, x2, y2) = faceFraming(1000, 1000, 500f, FaceBox(cx = 0.02f, cy = 0.5f, size = 0.5f))
        val r2 = cropRect(1000, 1000, 500f, z2, x2, y2)
        assertTrue(r2.left >= 0f)
    }
}
