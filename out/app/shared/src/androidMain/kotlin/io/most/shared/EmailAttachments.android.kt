package io.most.shared

import android.content.ActivityNotFoundException
import android.content.ClipData
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.pdf.PdfRenderer
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.nio.file.Files

// A photo on the phone is passed on by its own content URI, never copied (google-photos.md).
private fun Context.attachmentUri(path: String, name: String? = null): Uri =
    if (path.startsWith("content://")) Uri.parse(path)
    else if (name == null) FileProvider.getUriForFile(this, "$packageName.files", File(path))
    else FileProvider.getUriForFile(this, "$packageName.files", File(path), name)

internal fun attachmentSendIntent(uri: Uri, mime: String, name: String): Intent =
    Intent(Intent.ACTION_SEND).setType(mimeOf(mime))
        .putExtra(Intent.EXTRA_STREAM, uri)
        .putExtra(Intent.EXTRA_TITLE, name)
        .setClipWithReadGrant(uri, name)

private fun Intent.setClipWithReadGrant(uri: Uri, name: String): Intent = apply {
    clipData = ClipData.newRawUri(name, uri)
    addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
}


private fun mimeOf(mime: String) = mime.substringBefore(';').ifBlank { "application/octet-stream" }

@Composable
internal actual fun rememberEmailAttachmentFiles(api: Api): EmailAttachmentFiles {
    val context = LocalContext.current
    return remember(api, context) {
        EmailAttachmentFiles { itemId, info, preview ->
            var opened: EmailAttachmentFile? = null
            try {
                withContext(Dispatchers.IO) {
                    opened = AndroidStorage.get(context).openEmailAttachment(api, itemId, info, preview)
                }
                opened
            } catch (e: Throwable) {
                opened?.close?.invoke()
                throw e
            }
        }
    }
}

private suspend fun AndroidStorage.openEmailAttachment(
    api: Api,
    itemId: Long,
    info: EmailAttachmentInfo,
    preview: Boolean,
): EmailAttachmentFile? = withEmailAttachment(itemId, info.part) {
    val candidate = budget.borrowFile(emailAttachments, info.cacheKey)
    var reused = false
    try {
        if (preview && candidate == null && !info.cached && info.path.isBlank()) return@withEmailAttachment null
        val ticket = budget.fileGeneration()
        val ready = api.emailAttachment(itemId, info.part, preview, stageCache = true,
            cacheHitKey = info.cacheKey.takeIf { candidate != null }.orEmpty())
        if (candidate != null && ready.path.isBlank() && ready.cacheKey == info.cacheKey) {
            reused = true
            return@withEmailAttachment cachedAttachment(ready, candidate)
        }
        if (ready.path.isBlank()) throw CoreError("This attachment is unavailable.")
        if (!ready.staged) return@withEmailAttachment EmailAttachmentFile(ready, ready.path)
        val source = File(ready.path).toPath()
        if (attachmentExtractionKey(emailAttachmentExtraction, source) != ready.cacheKey) {
            throw CoreError("This attachment file is unavailable.")
        }
        var keepSource = false
        try {
            if (Files.size(source) != ready.size) throw CoreError("This attachment file is incomplete.")
            val lease = budget.adoptFile(emailAttachments, ready.cacheKey, source, ticket)
            if (lease != null) return@withEmailAttachment cachedAttachment(ready, lease)
            keepSource = true
            EmailAttachmentFile(ready.copy(path = "", staged = false), source.toString()) {
                releaseAttachment { Files.deleteIfExists(source) }
            }
        } finally {
            if (!keepSource) runCatching { Files.deleteIfExists(source) }
        }
    } finally {
        if (!reused) candidate?.close()
    }
}

private fun AndroidStorage.cachedAttachment(info: EmailAttachmentInfo, lease: CacheFileLease): EmailAttachmentFile =
    EmailAttachmentFile(info.copy(path = "", staged = false, size = lease.size), lease.path.toString()) {
        releaseAttachment(lease::close)
    }

@Composable
actual fun rememberAttachmentActions(onError: (String) -> Unit, onDone: (String) -> Unit): AttachmentActions {
    val context = LocalContext.current
    val reportError = rememberUpdatedState(onError)
    val reportDone = rememberUpdatedState(onDone)
    return remember(context) {
        object : AttachmentActions {
            private fun start(intent: Intent, cannotOpen: String = "This file cannot be opened") {
                try {
                    context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                } catch (e: ActivityNotFoundException) {
                    reportError.value("No app on this phone opens this file")
                } catch (e: IllegalArgumentException) {
                    reportError.value(cannotOpen)
                } catch (_: SecurityException) {
                    reportError.value(cannotOpen)
                }
            }

            private fun view(path: String, mime: String): Intent? = try {
                Intent(Intent.ACTION_VIEW).setDataAndType(context.attachmentUri(path), mimeOf(mime))
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            } catch (e: IllegalArgumentException) {
                reportError.value("This file cannot be opened")
                null
            }

            override fun open(path: String, mime: String) {
                view(path, mime)?.let { start(it) }
            }

            override fun openWith(path: String, mime: String) {
                view(path, mime)?.let { start(Intent.createChooser(it, "Open with")) }
            }

            override suspend fun share(path: String, mime: String, name: String) {
                try {
                    val content = path.takeIf { it.startsWith("content://") }?.let(Uri::parse)
                    val format = withContext(Dispatchers.IO) {
                        if (mime.startsWith("image/") || mime.startsWith("video/")) {
                            localMediaFormat(name, mime) {
                                if (content == null) File(path).inputStream()
                                else context.contentResolver.openInputStream(content) ?: throw java.io.FileNotFoundException()
                            }
                        } else null
                    }
                    val displayName = format?.filename(name) ?: name
                    val prepared = prepareForExternal(path, displayName) ?: return
                    val uri = withContext(Dispatchers.IO) {
                        if (content != null) return@withContext content
                        val direct = runCatching { context.attachmentUri(prepared, displayName) }.getOrNull()
                        if (direct != null && (format == null || galleryExtension(prepared) == format.extension)) {
                            return@withContext direct
                        }
                        val source = File(prepared)
                        try {
                            val store = AndroidStorage.get(context).emailAttachmentShares
                            val key = localFileDigest(source::inputStream)
                            val staged = store.stage(key, displayName, source.toPath())
                            context.attachmentUri(staged.toString(), displayName)
                        } catch (e: java.io.IOException) {
                            // Large cached blobs can still be shared directly with a typed read grant.
                            direct ?: throw e
                        }
                    }
                    val chooser = Intent.createChooser(attachmentSendIntent(uri, format?.mime ?: mime, displayName), "Share $displayName")
                    start(chooser, "This file cannot be shared")
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    reportError.value("This file cannot be shared")
                }
            }

            override suspend fun prepareForExternal(path: String, name: String): String? {
                if (path.startsWith("content://")) return path
                return try {
                    withContext(Dispatchers.IO) {
                        val storage = AndroidStorage.get(context)
                        val file = File(path).toPath()
                        val bucket = storage.emailAttachments
                        val staged = storage.emailAttachmentExtraction
                        when (file.parent) {
                            bucket.root -> {
                                val key = file.fileName.toString()
                                val lease = storage.budget.borrowFile(bucket, key)
                                    ?: throw CoreError("This attachment is no longer available.")
                                lease.use { storage.emailAttachmentShares.stage(key, name, it.path).toString() }
                            }
                            staged -> {
                                val key = attachmentExtractionKey(staged, file)
                                    ?: throw CoreError("This attachment is no longer available.")
                                storage.emailAttachmentShares.stage(key, name, file).toString()
                            }
                            else -> path
                        }
                    }
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    reportError.value(e.message ?: "This attachment cannot be opened.")
                    null
                }
            }

            override suspend fun saveToDownloads(path: String, mime: String, name: String) {
                try {
                    withContext(Dispatchers.IO) {
                        val resolver = context.contentResolver
                        val values = ContentValues().apply {
                            put(MediaStore.Downloads.DISPLAY_NAME, name)
                            put(MediaStore.Downloads.MIME_TYPE, mimeOf(mime))
                            put(MediaStore.Downloads.IS_PENDING, 1)
                        }
                        val uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
                            ?: error("Downloads is not available")
                        try {
                            resolver.openOutputStream(uri)?.use { out -> File(path).inputStream().use { it.copyTo(out) } }
                                ?: error("Downloads is not available")
                            values.clear()
                            values.put(MediaStore.Downloads.IS_PENDING, 0)
                            resolver.update(uri, values, null, null)
                        } catch (e: Exception) {
                            // A copy that failed leaves no unfinished file in Downloads.
                            runCatching { resolver.delete(uri, null, null) }
                            throw e
                        }
                    }
                    reportDone.value("Saved to Downloads")
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    reportError.value("Could not save: ${e.message}")
                }
            }
        }
    }
}

actual fun loadPdfFirstPage(path: String, maxSize: Int): ImageBitmap? = runCatching {
    ParcelFileDescriptor.open(File(path), ParcelFileDescriptor.MODE_READ_ONLY).use { fd ->
        PdfRenderer(fd).use { renderer ->
            if (renderer.pageCount == 0) return@runCatching null
            renderer.openPage(0).use { page ->
                val scale = maxSize.toFloat() / maxOf(page.width, page.height)
                val bmp = Bitmap.createBitmap(maxOf(1, (page.width * scale).toInt()), maxOf(1, (page.height * scale).toInt()), Bitmap.Config.ARGB_8888)
                bmp.eraseColor(android.graphics.Color.WHITE)
                page.render(bmp, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                bmp.asImageBitmap()
            }
        }
    }
}.getOrNull()
