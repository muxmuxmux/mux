package io.most.shared

import java.awt.Color
import java.awt.image.BufferedImage
import java.io.File
import java.nio.file.Files
import javax.imageio.ImageIO
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class DesktopPhotoCropTest {
    @Test
    fun cropsFromThePreviewAndWritesAReadableSquareWithoutChangingTheOriginal() {
        val directory = Files.createTempDirectory("avatar-fixture").toFile()
        try {
            val input = File(directory, "unknown-extension")
            val image = BufferedImage(120, 80, BufferedImage.TYPE_INT_RGB)
            val graphics = image.createGraphics()
            try {
                graphics.color = Color.RED
                graphics.fillRect(0, 0, 40, 80)
                graphics.color = Color.GREEN
                graphics.fillRect(40, 0, 40, 80)
                graphics.color = Color.BLUE
                graphics.fillRect(80, 0, 40, 80)
            } finally {
                graphics.dispose()
            }
            ImageIO.write(image, "png", input)
            val previous = input.readBytes()
            val preview = assertNotNull(readDesktopPhoto(input.path, 2048, upright = true))
            val rect = cropRect(preview.width, preview.height, 80f, 2f, 0f, 0f)
            val result = File(assertNotNull(writeDesktopPhotoCrop(input.path, rect, 24)))
            try {
                val chosen = ImageIO.read(result)
                assertEquals(24, chosen.width)
                assertEquals(24, chosen.height)
                assertTrue(Color(chosen.getRGB(12, 12)).green > 240)
                assertTrue(previous.contentEquals(input.readBytes()))
            } finally {
                removeAvatarCrop(result.path)
            }
            assertTrue(!result.exists())
        } finally {
            directory.deleteRecursively()
        }
    }

    @Test
    fun honoursJpegOrientationAndBoundsThePreview() {
        val input = Files.createTempFile("avatar-rotation-fixture", ".jpg").toFile()
        try {
            val image = BufferedImage(121, 60, BufferedImage.TYPE_INT_RGB)
            val graphics = image.createGraphics()
            graphics.color = Color.RED
            graphics.fillRect(0, 0, 121, 30)
            graphics.color = Color.BLUE
            graphics.fillRect(0, 30, 121, 30)
            graphics.dispose()
            ImageIO.write(image, "jpeg", input)
            val jpeg = input.readBytes()
            // Little-endian EXIF with IFD0 orientation 6 (90° clockwise).
            val exif = byteArrayOf(
                -1, -31, 0, 34, 69, 120, 105, 102, 0, 0, 73, 73, 42, 0, 8, 0, 0, 0,
                1, 0, 18, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0,
            )
            input.writeBytes(jpeg.copyOfRange(0, 2) + exif + jpeg.copyOfRange(2, jpeg.size))
            val preview = assertNotNull(readDesktopPhoto(input.path, 80, upright = true))
            assertEquals(30, preview.width)
            assertEquals(61, preview.height)
            assertTrue(Color(preview.getRGB(4, 20)).blue > 220)
            assertTrue(Color(preview.getRGB(25, 20)).red > 220)
        } finally {
            input.delete()
        }
    }

    @Test
    fun corruptAndMissingFilesCannotProduceACrop() {
        val input = Files.createTempFile("not-a-photo", ".png").toFile()
        val rect = CropRect(0f, 0f, 1f, 1f)
        try {
            input.writeText("synthetic invalid photo")
            assertNull(readDesktopPhoto(input.path, 2048, upright = true))
            assertNull(writeDesktopPhotoCrop(input.path, rect, 512))
        } finally {
            input.delete()
        }
        assertNull(writeDesktopPhotoCrop(input.path, rect, 512))
    }
}
