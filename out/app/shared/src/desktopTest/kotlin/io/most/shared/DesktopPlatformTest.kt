package io.most.shared

import com.google.zxing.qrcode.decoder.Decoder
import java.awt.image.BufferedImage
import java.io.ByteArrayOutputStream
import java.nio.file.Files
import javax.imageio.ImageIO
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

class DesktopPlatformTest {
    /** The text a scanner reads from [text]'s code, without the light border drawn around it. */
    private fun scanned(text: String): String {
        val matrix = assertNotNull(encodeQr(text))
        val dark = (0 until matrix.size).filter { x -> (0 until matrix.size).any { y -> matrix[x, y] } }
        val from = dark.first()
        val size = dark.last() - from + 1
        return Decoder().decode(Array(size) { y -> BooleanArray(size) { x -> matrix[from + x, from + y] } }).text
    }

    @Test
    fun codesKeepNamesInAnyScript() {
        for (text in listOf("https://signal.me/#p/+16135550100", "Zoë https://t.me/alice", "Алиса https://t.me/alice", "愛麗絲")) {
            assertEquals(text, scanned(text))
        }
    }

    @Test
    fun picturesInMemoryAreDecoded() {
        val png = ByteArrayOutputStream().also { ImageIO.write(BufferedImage(3, 2, BufferedImage.TYPE_INT_RGB), "png", it) }.toByteArray()
        val image = assertNotNull(decodeImage(png))
        assertEquals(3 to 2, image.width to image.height)
        assertNull(decodeImage(byteArrayOf(1, 2, 3)))
    }

    @Test
    fun aSecondFileOfTheSameNameIsSavedBesideTheFirst() {
        val folder = Files.createTempDirectory("mux-save-").toFile()
        try {
            val downloads = folder.resolve("Downloads").apply { mkdir() }
            val source = folder.resolve("source")
            val saved = listOf("one", "two", "three").map { text ->
                source.writeText(text)
                copyWithFreeName(source, downloads, "invoice.pdf")
            }
            assertEquals(listOf("invoice.pdf", "invoice (1).pdf", "invoice (2).pdf"), saved.map { it.name })
            assertEquals(listOf("one", "two", "three"), saved.map { it.readText() })
            source.writeText("four")
            copyWithFreeName(source, downloads, "notes")
            assertEquals("notes (1)", copyWithFreeName(source, downloads, "notes").name)
        } finally {
            folder.deleteRecursively()
        }
    }
}
