package io.most.shared

import android.content.ContentValues
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.graphics.drawable.AnimatedImageDrawable
import android.graphics.pdf.PdfRenderer
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import android.widget.ImageView
import android.widget.VideoView
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.viewinterop.AndroidView
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File

@Composable
actual fun rememberGallerySaver(): suspend (path: String, mime: String, name: String) -> String? {
    val context = LocalContext.current.applicationContext
    return remember(context) {
        { path, mime, name ->
            try {
                withContext(Dispatchers.IO) {
                    val video = mime.startsWith("video/")
                    val collection = if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
                    val values = ContentValues().apply {
                        put(MediaStore.MediaColumns.DISPLAY_NAME, name)
                        put(MediaStore.MediaColumns.MIME_TYPE, mime.substringBefore(';'))
                        put(MediaStore.MediaColumns.RELATIVE_PATH, (if (video) "Movies" else "Pictures") + "/most")
                        put(MediaStore.MediaColumns.IS_PENDING, 1)
                    }
                    val resolver = context.contentResolver
                    val uri = resolver.insert(collection, values) ?: error("the gallery is not available")
                    resolver.openOutputStream(uri)?.use { out -> File(path).inputStream().use { it.copyTo(out) } } ?: error("the gallery is not available")
                    values.clear()
                    values.put(MediaStore.MediaColumns.IS_PENDING, 0)
                    resolver.update(uri, values, null, null)
                }
                null
            } catch (e: Exception) {
                "Could not save: ${e.message}"
            }
        }
    }
}

@Composable
actual fun AnimatedMedia(path: String, isVideo: Boolean, modifier: Modifier) {
    if (isVideo) {
        AndroidView(modifier = modifier, factory = { ctx ->
            VideoView(ctx).apply {
                setVideoURI(Uri.fromFile(File(path)))
                setOnPreparedListener { mp -> mp.isLooping = true; mp.setVolume(0f, 0f); start() }
            }
        })
        return
    }
    AndroidView(modifier = modifier, factory = { ctx ->
        ImageView(ctx).apply {
            scaleType = ImageView.ScaleType.FIT_CENTER
            runCatching {
                val drawable = ImageDecoder.decodeDrawable(ImageDecoder.createSource(File(path)))
                setImageDrawable(drawable)
                (drawable as? AnimatedImageDrawable)?.start()
            }
        }
    })
}

@Composable
actual fun VideoPlayer(path: String, modifier: Modifier, onPlayback: ((Boolean) -> Unit)?) {
    val playback by androidx.compose.runtime.rememberUpdatedState(onPlayback)
    AndroidView(modifier = modifier, factory = { ctx ->
        VideoView(ctx).apply {
            setMediaController(android.widget.MediaController(ctx).also { it.setAnchorView(this) })
            setOnPreparedListener { playback?.invoke(true); start() }
            setOnErrorListener { _, _, _ ->
                val callback = playback
                callback?.invoke(false)
                callback != null
            }
            setVideoURI(if (isContentUri(path)) Uri.parse(path) else Uri.fromFile(File(path)))
        }
    })
}

actual fun pdfPageCount(path: String): Int = runCatching {
    ParcelFileDescriptor.open(File(path), ParcelFileDescriptor.MODE_READ_ONLY).use { fd -> PdfRenderer(fd).use { it.pageCount } }
}.getOrDefault(0)

actual fun renderPdfPage(path: String, index: Int, width: Int): ImageBitmap? = runCatching {
    ParcelFileDescriptor.open(File(path), ParcelFileDescriptor.MODE_READ_ONLY).use { fd ->
        PdfRenderer(fd).use { renderer ->
            if (index !in 0 until renderer.pageCount) return@runCatching null
            renderer.openPage(index).use { page ->
                val w = width.coerceIn(64, 2400)
                val h = maxOf(1, (page.height.toLong() * w / maxOf(1, page.width)).toInt())
                val bmp = Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888)
                bmp.eraseColor(android.graphics.Color.WHITE)
                page.render(bmp, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                bmp.asImageBitmap()
            }
        }
    }
}.getOrNull()

actual fun fileSizeOf(path: String): Long = runCatching { File(path).length() }.getOrDefault(0)
