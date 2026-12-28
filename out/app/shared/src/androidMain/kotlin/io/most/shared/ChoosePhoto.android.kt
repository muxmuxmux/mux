package io.most.shared

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.media.ExifInterface
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import java.io.File

internal actual val profileCameraAvailable = true

/** Decodes [path] at most [maxSize] px on its long side, rotated as its EXIF orientation says. */
internal fun uprightBitmap(path: String, maxSize: Int): Bitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(path, bounds)
    if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
    var sample = 1
    val longest = maxOf(bounds.outWidth, bounds.outHeight).toLong()
    while ((longest + sample - 1) / sample > maxSize.coerceAtLeast(1)) sample *= 2
    val bmp = BitmapFactory.decodeFile(path, BitmapFactory.Options().apply { inSampleSize = sample }) ?: return null
    val transform = runCatching {
        val orientation = ExifInterface(path).getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)
        outgoingJpegTransform(orientation)
    }.getOrNull() ?: return bmp
    val rotated = Bitmap.createBitmap(bmp, 0, 0, bmp.width, bmp.height, Matrix().apply { setValues(transform) }, true)
    if (rotated != bmp) bmp.recycle()
    return rotated
}

actual fun loadImageUpright(path: String, maxSize: Int): ImageBitmap? = uprightBitmap(path, maxSize)?.asImageBitmap()

actual fun writeSquareCrop(path: String, left: Float, top: Float, width: Float, height: Float, outPx: Int): String? {
    val src = uprightBitmap(path, 2048) ?: return null
    var out: File? = null
    var written = false
    return try {
        val x = (left * src.width).toInt().coerceIn(0, src.width - 1)
        val y = (top * src.height).toInt().coerceIn(0, src.height - 1)
        val side = minOf((width * src.width).toInt(), (height * src.height).toInt(), src.width - x, src.height - y).coerceAtLeast(1)
        val square = Bitmap.createBitmap(src, x, y, side, side)
        try {
            val scaled = if (side > outPx) Bitmap.createScaledBitmap(square, outPx, outPx, true) else square
            try {
                val file = File.createTempFile("avatar-", ".jpg", File(path).absoluteFile.parentFile).also { out = it }
                written = file.outputStream().use { scaled.compress(Bitmap.CompressFormat.JPEG, 90, it) }
                file.absolutePath.takeIf { written }
            } finally {
                if (scaled !== square) scaled.recycle()
            }
        } finally {
            if (square !== src) square.recycle()
        }
    } catch (e: Exception) {
        null
    } finally {
        if (!written) out?.delete()
        src.recycle()
    }
}

/** Copies a content URI's picture into the cache (the gallery picker's copies live there too). */
actual fun copyContentPhoto(uri: String): String? {
    val ctx = AndroidContent.context ?: return null
    return runCatching {
        val out = File(ctx.cacheDir, "gphoto-${System.currentTimeMillis()}.jpg")
        ctx.contentResolver.openInputStream(android.net.Uri.parse(uri))?.use { input -> out.outputStream().use { input.copyTo(it) } } ?: return null
        out.absolutePath
    }.getOrNull()
}
