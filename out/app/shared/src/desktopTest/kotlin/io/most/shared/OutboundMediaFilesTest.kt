package io.most.shared

import java.awt.image.BufferedImage
import java.io.File
import javax.imageio.ImageIO
import kotlin.io.path.createTempDirectory
import kotlin.test.Test
import kotlin.test.assertContentEquals
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlinx.coroutines.runBlocking

class OutboundMediaFilesTest {
    @Test
    fun verifiesRealPhotoTypeAndPreservesBytesAtExactLimit() = runBlocking<Unit> {
        val scratch = createTempDirectory("mux-media-fixture-").toFile()
        try {
            val input = File(scratch, "misnamed.jpeg")
            ImageIO.write(BufferedImage(12, 24, BufferedImage.TYPE_INT_RGB), "png", input)
            val original = input.readBytes()
            val file = PickedFile(input.path, "image/jpeg", input.name)
            val limits = MediaKind(mapOf("image/png" to 2), maxSize = original.size.toLong())
            withPreparedAttachment(file, "image", limits, videoThumbnail = false) {
                assertEquals(input.path, it.file.path)
                assertEquals("image/png", it.file.mime)
                assertContentEquals(original, File(it.file.path).readBytes())
            }
            assertContentEquals(original, input.readBytes())

            // A route with no compatible resize format refuses a too-large photo before submitting.
            assertFailsWith<CoreError> {
                withPreparedAttachment(file, "image", MediaKind(mapOf("image/webp" to 2), maxSize = 1), false) {
                    error("rejected image reached the queue")
                }
            }
        } finally {
            scratch.deleteRecursively()
        }
    }

    @Test
    fun malformedContentNeverFollowsAMediaExtensionIntoTheQueue() = runBlocking<Unit> {
        val scratch = createTempDirectory("mux-media-fixture-").toFile()
        try {
            val file = File(scratch, "wrong.jpg").apply { writeText("This is a text file.") }
            assertFailsWith<CoreError> {
                withPreparedAttachment(PickedFile(file.path, "image/jpeg", file.name), "image",
                    MediaKind(mapOf("image/jpeg" to 2)), false) {
                    error("non-photo reached the queue")
                }
            }
        } finally {
            scratch.deleteRecursively()
        }
    }
}
