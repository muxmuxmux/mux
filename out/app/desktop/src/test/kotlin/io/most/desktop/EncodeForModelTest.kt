package io.most.desktop

import java.awt.Color
import java.awt.image.BufferedImage
import java.nio.file.Files
import javax.imageio.ImageIO
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class EncodeForModelTest {
    @Test
    fun aPhotoTakenOnItsSideReachesTheModelUpright() {
        val file = Files.createTempFile("mux-pick-", ".jpg").toFile()
        try {
            // Red above blue, stored on its side: EXIF orientation 6 turns it a quarter clockwise.
            val image = BufferedImage(120, 60, BufferedImage.TYPE_INT_RGB)
            val graphics = image.createGraphics()
            graphics.color = Color.RED
            graphics.fillRect(0, 0, 120, 30)
            graphics.color = Color.BLUE
            graphics.fillRect(0, 30, 120, 30)
            graphics.dispose()
            ImageIO.write(image, "jpeg", file)
            val jpeg = file.readBytes()
            val exif = byteArrayOf(
                -1, -31, 0, 34, 69, 120, 105, 102, 0, 0, 73, 73, 42, 0, 8, 0, 0, 0,
                1, 0, 18, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0,
            )
            file.writeBytes(jpeg.copyOfRange(0, 2) + exif + jpeg.copyOfRange(2, jpeg.size))

            val encoded = assertNotNull(encodeForModel(file))
            assertEquals(60 to 120, encoded.width to encoded.height)
            val sent = ImageIO.read(encoded.bytes.inputStream())
            assertEquals(60 to 120, sent.width to sent.height)
            assertTrue(Color(sent.getRGB(8, 60)).blue > 200)
            assertTrue(Color(sent.getRGB(52, 60)).red > 200)
        } finally {
            file.delete()
        }
    }

    @Test
    fun aFileThatIsNoPhotoIsLeftOut() {
        val file = Files.createTempFile("mux-pick-", ".jpg").toFile()
        try {
            file.writeText("Hello Alice")
            assertNull(encodeForModel(file))
        } finally {
            file.delete()
        }
    }
}
