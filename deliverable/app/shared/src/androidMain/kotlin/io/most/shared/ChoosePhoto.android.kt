package io.most.shared

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Matrix
import android.media.ExifInterface
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import com.google.android.gms.tasks.Tasks
import com.google.mlkit.vision.common.InputImage
import com.google.mlkit.vision.face.FaceDetection
import com.google.mlkit.vision.face.FaceDetectorOptions
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File

/** Decodes [path] at most [maxSize] px on its long side, rotated as its EXIF orientation says. */
private fun uprightBitmap(path: String, maxSize: Int): Bitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(path, bounds)
    if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
    var sample = 1
    while (maxOf(bounds.outWidth, bounds.outHeight) / (sample * 2) >= maxSize) sample *= 2
    val bmp = BitmapFactory.decodeFile(path, BitmapFactory.Options().apply { inSampleSize = sample }) ?: return null
    val degrees = runCatching {
        when (ExifInterface(path).getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL)) {
            ExifInterface.ORIENTATION_ROTATE_90 -> 90f
            ExifInterface.ORIENTATION_ROTATE_180 -> 180f
            ExifInterface.ORIENTATION_ROTATE_270 -> 270f
            else -> 0f
        }
    }.getOrDefault(0f)
    if (degrees == 0f) return bmp
    val rotated = Bitmap.createBitmap(bmp, 0, 0, bmp.width, bmp.height, Matrix().apply { postRotate(degrees) }, true)
    if (rotated != bmp) bmp.recycle()
    return rotated
}

actual fun loadImageUpright(path: String, maxSize: Int): ImageBitmap? = uprightBitmap(path, maxSize)?.asImageBitmap()

actual fun writeSquareCrop(path: String, left: Float, top: Float, width: Float, height: Float, outPx: Int): String? {
    val src = uprightBitmap(path, 2048) ?: return null
    return try {
        val x = (left * src.width).toInt().coerceIn(0, src.width - 1)
        val y = (top * src.height).toInt().coerceIn(0, src.height - 1)
        val side = minOf((width * src.width).toInt(), (height * src.height).toInt(), src.width - x, src.height - y).coerceAtLeast(1)
        val square = Bitmap.createBitmap(src, x, y, side, side)
        val scaled = if (side > outPx) Bitmap.createScaledBitmap(square, outPx, outPx, true) else square
        val out = File(File(path).parentFile, "photo-${System.currentTimeMillis()}.jpg")
        out.outputStream().use { scaled.compress(Bitmap.CompressFormat.JPEG, 90, it) }
        out.absolutePath
    } catch (e: Exception) {
        null
    } finally {
        src.recycle()
    }
}

/**
 * The largest face in the upright image, by ML Kit's bundled face detection model on the device
 * (google-photos.md "Avatars"). Detection only: no landmarks, no classification, no embedding, and
 * nothing is kept.
 */
actual suspend fun findFace(path: String): FaceBox? = findFaces(path).firstOrNull()

actual suspend fun findFaces(path: String): List<FaceBox> = withContext(Dispatchers.Default) {
    val bmp = uprightBitmap(path, 1024) ?: return@withContext emptyList()
    val detector = FaceDetection.getClient(FaceDetectorOptions.Builder()
        .setPerformanceMode(FaceDetectorOptions.PERFORMANCE_MODE_ACCURATE)
        .setLandmarkMode(FaceDetectorOptions.LANDMARK_MODE_NONE)
        .setClassificationMode(FaceDetectorOptions.CLASSIFICATION_MODE_NONE)
        .setContourMode(FaceDetectorOptions.CONTOUR_MODE_NONE)
        .build())
    try {
        val faces = Tasks.await(detector.process(InputImage.fromBitmap(bmp, 0)))
        faces.sortedByDescending { it.boundingBox.width() * it.boundingBox.height() }.map { f ->
            val b = f.boundingBox
            FaceBox(b.exactCenterX() / bmp.width, b.exactCenterY() / bmp.height, b.width().toFloat() / minOf(bmp.width, bmp.height))
        }
    } catch (e: Exception) {
        emptyList()
    } finally {
        detector.close()
        bmp.recycle()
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
