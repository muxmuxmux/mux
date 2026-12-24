package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class OutboundMediaTest {
    @Test
    fun eligibleGalleryMediaStaysMediaAndFileSelectionStaysOriginal() {
        val media = MediaFeatures(
            kinds = mapOf(
                "image" to MediaKind(mapOf("image/jpeg" to 2), maxSize = 8_000_000),
                "video" to MediaKind(mapOf("video/mp4" to 2), maxSize = 25_000_000),
                "file" to MediaKind(mapOf("*/*" to 2)),
            ),
            localPreparation = true,
        )
        val video = PickedFile("/video.mov", "video/quicktime", "video.mov")
        val photo = PickedFile("/photo.heic", "image/heif", "photo.heic")
        val gif = PickedFile("/photo.gif", "image/gif", "photo.gif")
        assertEquals("video", sendKind(PickSource.Gallery, video, media))
        assertEquals("image", sendKind(PickSource.Gallery, photo, media))
        assertEquals("file", sendKind(PickSource.File, video, media))
        assertNull(sendKind(PickSource.Gallery, gif, media))
        assertNull(sendKind(PickSource.Gallery, video, media.copy(kinds = media.kinds - "video")))
    }

    @Test
    fun bitrateAccountsForLengthAndAudioWithinTheRouteBudget() {
        val video = OutboundVideo(1920, 1080, 120_000, hasAudio = true)
        val largeRoute = assertNotNull(outboundVideoFit(video, 100_000_000, attempt = 0))
        val ordinaryRoute = assertNotNull(outboundVideoFit(video, 25_000_000, attempt = 0))
        val retry = assertNotNull(outboundVideoFit(video, 25_000_000, attempt = 1))
        assertTrue(largeRoute.videoBitrate > ordinaryRoute.videoBitrate)
        assertTrue((ordinaryRoute.videoBitrate + ordinaryRoute.audioBitrate).toLong() * 120 / 8 < 25_000_000)
        assertTrue(retry.videoBitrate < ordinaryRoute.videoBitrate)
        assertTrue(retry.maxSide < ordinaryRoute.maxSide)
        assertNull(outboundVideoFit(video, 100_000, attempt = 0))
        assertEquals(0, outboundVideoFit(video.copy(hasAudio = false), 25_000_000, 0)?.audioBitrate)
        assertEquals(640 to 320, fittedSize(800, 400, 640))
        assertEquals(90 to 100, fittedSize(90, 100, 640))
    }
}
