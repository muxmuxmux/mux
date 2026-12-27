package io.most.shared

import java.awt.RenderingHints
import java.awt.geom.AffineTransform
import java.awt.image.BufferedImage
import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.nio.file.Files
import javax.imageio.ImageIO
import javax.imageio.stream.ImageInputStream
import javax.imageio.stream.MemoryCacheImageInputStream

internal fun readDesktopPhoto(path: String, maxSize: Int, upright: Boolean = false): BufferedImage? = runCatching {
    ImageIO.createImageInputStream(File(path)).use { input ->
        val reader = ImageIO.getImageReaders(input).asSequence().firstOrNull() ?: return null
        try {
            val orientation = if (upright && reader.formatName.equals("JPEG", ignoreCase = true)) {
                val offset = input.streamPosition
                try {
                    runCatching { jpegOrientation(input) }.getOrNull()
                } finally {
                    input.seek(offset)
                }
            } else null
            reader.input = input
            val longest = maxOf(reader.getWidth(0), reader.getHeight(0)).toLong()
            val limit = maxSize.coerceAtLeast(1)
            val sample = ((longest + limit - 1) / limit).toInt().coerceAtLeast(1)
            val options = reader.defaultReadParam.apply { setSourceSubsampling(sample, sample, 0, 0) }
            rotateDesktopPhoto(reader.read(0, options), orientation)
        } finally {
            reader.dispose()
        }
    }
}.getOrNull()

/** A photo file turned upright. A HEIF photo, which only macOS decodes, is at most [heifMaxSize] on its long side. */
fun readUprightPhoto(file: File, heifMaxSize: Int): BufferedImage? =
    readDesktopPhoto(file.path, Int.MAX_VALUE, upright = true) ?: runCatching {
        macHeifPreview(file, heifMaxSize)?.let { ImageIO.read(MemoryCacheImageInputStream(it.inputStream())) }
    }.getOrNull()

/** Reads only JPEG header segments, before the compressed image data. */
private fun jpegOrientation(input: ImageInputStream): Int? {
    if (input.readUnsignedShort() != 0xffd8) return null
    while (input.readUnsignedByte() == 0xff) {
        var marker = input.readUnsignedByte()
        while (marker == 0xff) marker = input.readUnsignedByte()
        if (marker == 0xda || marker == 0xd9 || marker == 0) return null
        if (marker == 1 || marker in 0xd0..0xd7) continue
        val size = input.readUnsignedShort() - 2
        if (size < 0) return null
        if (marker == 0xe1) {
            val segment = ByteArray(size)
            input.readFully(segment)
            jpegOrientation(segment)?.let { return it }
        } else {
            input.seek(input.streamPosition + size)
        }
    }
    return null
}

private fun jpegOrientation(segment: ByteArray): Int? {
    val exif = byteArrayOf(69, 120, 105, 102, 0, 0)
    if (segment.size < 14 || !segment.copyOfRange(0, 6).contentEquals(exif)) return null
    val tiff = ByteBuffer.wrap(segment, 6, segment.size - 6).slice()
    val order = when (tiff.getShort(0).toInt()) {
        0x4949 -> ByteOrder.LITTLE_ENDIAN
        0x4d4d -> ByteOrder.BIG_ENDIAN
        else -> return null
    }
    tiff.order(order)
    if (tiff.getShort(2).toInt() != 42) return null
    val ifd = tiff.getInt(4)
    if (ifd !in 8..tiff.limit() - 2) return null
    val count = tiff.getShort(ifd).toInt() and 0xffff
    for (i in 0 until minOf(count, (tiff.limit() - ifd - 2) / 12)) {
        val field = ifd + 2 + i * 12
        if (tiff.getShort(field).toInt() == 0x112 && tiff.getShort(field + 2).toInt() == 3 &&
            tiff.getInt(field + 4) == 1
        ) return tiff.getShort(field + 8).toInt().takeIf { it in 1..8 }
    }
    return null
}

private fun rotateDesktopPhoto(image: BufferedImage, orientation: Int?): BufferedImage {
    val w = image.width.toDouble()
    val h = image.height.toDouble()
    val transform = when (orientation) {
        2 -> AffineTransform(-1.0, 0.0, 0.0, 1.0, w, 0.0)
        3 -> AffineTransform(-1.0, 0.0, 0.0, -1.0, w, h)
        4 -> AffineTransform(1.0, 0.0, 0.0, -1.0, 0.0, h)
        5 -> AffineTransform(0.0, 1.0, 1.0, 0.0, 0.0, 0.0)
        6 -> AffineTransform(0.0, 1.0, -1.0, 0.0, h, 0.0)
        7 -> AffineTransform(0.0, -1.0, -1.0, 0.0, h, w)
        8 -> AffineTransform(0.0, -1.0, 1.0, 0.0, 0.0, w)
        else -> return image
    }
    val swap = orientation in 5..8
    val upright = BufferedImage(if (swap) image.height else image.width, if (swap) image.width else image.height, BufferedImage.TYPE_INT_ARGB)
    val graphics = upright.createGraphics()
    try {
        graphics.drawImage(image, transform, null)
    } finally {
        graphics.dispose()
    }
    return upright
}

internal fun writeDesktopPhotoCrop(path: String, rect: CropRect, outPx: Int): String? = runCatching {
    val source = readDesktopPhoto(path, 2048, upright = true) ?: return null
    val x = (rect.left * source.width).toInt().coerceIn(0, source.width - 1)
    val y = (rect.top * source.height).toInt().coerceIn(0, source.height - 1)
    val side = minOf((rect.width * source.width).toInt(), (rect.height * source.height).toInt(), source.width - x, source.height - y).coerceAtLeast(1)
    val size = minOf(side, outPx)
    val square = BufferedImage(size, size, BufferedImage.TYPE_INT_RGB)
    val graphics = square.createGraphics()
    try {
        graphics.setRenderingHint(RenderingHints.KEY_INTERPOLATION, RenderingHints.VALUE_INTERPOLATION_BILINEAR)
        graphics.drawImage(source, 0, 0, size, size, x, y, x + side, y + side, null)
    } finally {
        graphics.dispose()
    }
    val file = Files.createTempFile("mux-avatar-", ".jpg").toFile()
    var written = false
    try {
        written = ImageIO.write(square, "jpeg", file)
        file.absolutePath.takeIf { written }
    } finally {
        if (!written) file.delete()
    }
}.getOrNull()
