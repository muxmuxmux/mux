package io.most.shared

import androidx.compose.ui.graphics.ImageBitmap
import java.awt.image.BufferedImage
import java.io.ByteArrayOutputStream
import javax.imageio.ImageIO

internal actual fun encodeMuxAIMapImage(bitmap: ImageBitmap): ByteArray? {
    val pixels = IntArray(bitmap.width * bitmap.height)
    bitmap.readPixels(pixels)
    val image = BufferedImage(bitmap.width, bitmap.height, BufferedImage.TYPE_INT_ARGB)
    image.setRGB(0, 0, bitmap.width, bitmap.height, pixels, 0, bitmap.width)
    return ByteArrayOutputStream().use { output ->
        if (ImageIO.write(image, "png", output)) output.toByteArray() else null
    }
}
