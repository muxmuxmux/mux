package io.most.shared

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.Intent
import android.graphics.Bitmap
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

/** The one shared picture's file, overwritten on each share (most_files.xml "share"). */
internal const val SharePictureName = "most-share.png"

@Composable
actual fun rememberImageSharer(onError: (String) -> Unit): (image: ImageBitmap, title: String) -> Unit {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val reportError by rememberUpdatedState(onError)
    return remember(context) {
        { image: ImageBitmap, title: String ->
            scope.launch {
                val file = try {
                    withContext(Dispatchers.IO) {
                        val dir = File(context.cacheDir, "share").apply { mkdirs() }
                        File(dir, SharePictureName).also { f ->
                            f.outputStream().use { image.asAndroidBitmap().compress(Bitmap.CompressFormat.PNG, 100, it) }
                        }
                    }
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    reportError("The picture could not be made")
                    return@launch
                }
                try {
                    val uri = FileProvider.getUriForFile(context, "${context.packageName}.files", file)
                    val send = Intent(Intent.ACTION_SEND).setType("image/png").putExtra(Intent.EXTRA_STREAM, uri)
                        .putExtra(Intent.EXTRA_TITLE, title).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                    send.clipData = ClipData.newUri(context.contentResolver, title, uri)
                    context.startActivity(Intent.createChooser(send, title).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                } catch (e: ActivityNotFoundException) {
                    reportError("No app on this phone can share this")
                } catch (e: IllegalArgumentException) {
                    reportError("This picture cannot be shared")
                }
            }
            Unit
        }
    }
}
