package io.most.shared

import android.content.ClipboardManager
import android.content.Context
import android.graphics.BitmapFactory
import android.net.Uri
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputConnectionWrapper
import android.view.inputmethod.InputContentInfo
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.text.contextmenu.builder.TextContextMenuBuilderScope
import androidx.compose.foundation.text.contextmenu.builder.item
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuItem
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuKeys
import androidx.compose.foundation.text.contextmenu.data.TextContextMenuSession
import androidx.compose.foundation.text.contextmenu.modifier.appendTextContextMenuComponents
import androidx.compose.foundation.text.contextmenu.modifier.filterTextContextMenuComponents
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.InterceptPlatformTextInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.PlatformTextInputMethodRequest
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

internal actual val showAttachmentPasteImage = false

private object ComposerImagePasteKey

@OptIn(ExperimentalFoundationApi::class)
internal fun keepComposerPasteMenuItem(key: Any, usesImagePaste: Boolean): Boolean =
    !usesImagePaste || key != TextContextMenuKeys.PasteKey

@OptIn(ExperimentalFoundationApi::class)
internal fun TextContextMenuBuilderScope.addComposerImagePaste(
    label: String, onClick: TextContextMenuSession.() -> Unit,
) = item(ComposerImagePasteKey, label, onClick = onClick)

@OptIn(ExperimentalFoundationApi::class, ExperimentalComposeUiApi::class)
@Composable
internal actual fun ComposerClipboardMenu(host: ComposerClipboardHost, content: @Composable (Modifier) -> Unit) {
    val context = LocalContext.current
    // Compose applies component filters after all builders. Use the same metadata decision
    // for this menu's added item and its filter, even if the clipboard changes mid-build.
    var usesImagePaste = false
    var standardPaste: TextContextMenuItem? = null
    val menu = Modifier.appendTextContextMenuComponents {
        val clipboard = context.getSystemService(ClipboardManager::class.java)
        usesImagePaste = host.paste != null && clipboard?.primaryClipDescription?.hasMimeType("image/*") == true
        standardPaste = null
        if (usesImagePaste) {
            addComposerImagePaste(context.getString(android.R.string.paste)) {
                if (host.paste?.invoke(false) == true) close()
                else if (standardPaste != null) standardPaste?.onClick?.invoke(this)
                else close()
            }
        }
    }.filterTextContextMenuComponents { component ->
        val keep = keepComposerPasteMenuItem(component.key, usesImagePaste)
        if (!keep) standardPaste = component as? TextContextMenuItem
        keep
    }
    val interceptor = remember(context, host) {
        androidx.compose.ui.platform.PlatformTextInputInterceptor { request, next ->
            next.startInputMethod(PlatformTextInputMethodRequest { info ->
                val connection = request.createInputConnection(info)
                if (host.importImage == null || connection == null) connection else {
                    info.contentMimeTypes = (info.contentMimeTypes.orEmpty().toList() + "image/*").distinct().toTypedArray()
                    object : InputConnectionWrapper(connection, false) {
                        override fun commitContent(content: InputContentInfo, flags: Int, opts: android.os.Bundle?): Boolean {
                            val importImage = host.importImage
                            val uri = content.contentUri
                            if (importImage == null || uri.scheme != "content" || !content.description.hasMimeType("image/*")) {
                                return super.commitContent(content, flags, opts)
                            }
                            val grant = flags and InputConnection.INPUT_CONTENT_GRANT_READ_URI_PERMISSION != 0
                            if (grant && runCatching { content.requestPermission() }.isFailure) return false
                            val release = { if (grant) { runCatching { content.releasePermission() }; Unit } }
                            return importImage(context.imageLoad(listOf(uri)), release).also { if (!it) release() }
                        }
                    }
                }
            })
        }
    }
    InterceptPlatformTextInput(interceptor) { content(menu) }
}

@Composable
internal actual fun rememberClipboardImageReader(): ReadClipboardImage {
    val context = LocalContext.current
    return remember(context) {
        read@{
            val clipboard = context.getSystemService(ClipboardManager::class.java) ?: return@read null
            if (clipboard.primaryClipDescription?.hasMimeType("image/*") != true) return@read null
            val clip = clipboard.primaryClip ?: return@read null
            val items = List(clip.itemCount) { clip.getItemAt(it) }
            val uris = items.mapNotNull { it.uri?.takeIf { uri -> uri.scheme == "content" } }
            if (uris.isNotEmpty()) context.imageLoad(uris) else null
        }
    }
}

private fun Context.imageLoad(uris: List<Uri>): ImportComposerImage = { maxBytes ->
    var scratch: File? = null
    try {
        withContext(Dispatchers.IO) {
            val uri = uris.firstOrNull { contentResolver.getType(it)?.startsWith("image/") == true } ?: uris.first()
            val directory = pickDir()
            // Routes that advertise no limit still leave space for the app and the rest of the phone.
            val limit = minOf(maxBytes, directory.usableSpace / 2)
            val out = File.createTempFile("clipboard-", ".image", directory)
            scratch = out
            val input = contentResolver.openInputStream(uri) ?: error("The clipboard image couldn’t be read")
            input.use { stream ->
                out.outputStream().use { output ->
                    val buffer = ByteArray(DEFAULT_BUFFER_SIZE)
                    var size = 0L
                    while (true) {
                        ensureActive()
                        val count = stream.read(buffer)
                        if (count < 0) break
                        size += count
                        check(size <= limit) { "The image is too large for this chat or the available storage" }
                        output.write(buffer, 0, count)
                    }
                }
            }
            val info = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            BitmapFactory.decodeFile(out.path, info)
            val mime = info.outMimeType?.takeIf { it.startsWith("image/") }
            check(mime != null && info.outWidth > 0 && info.outHeight > 0) { "The clipboard image couldn’t be read" }
            val ext = android.webkit.MimeTypeMap.getSingleton().getExtensionFromMimeType(mime) ?: "image"
            ClipboardImage(PickedFile(out.path, mime, "Pasted image.$ext", info.outWidth, info.outHeight),
                out.length(), { out.delete() })
        }.also { scratch = null }
    } finally {
        scratch?.delete()
    }
}
