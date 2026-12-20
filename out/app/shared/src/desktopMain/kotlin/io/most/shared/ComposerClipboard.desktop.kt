package io.most.shared

import androidx.compose.foundation.ContextMenuDataProvider
import androidx.compose.foundation.ContextMenuItem
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import java.awt.Image
import java.awt.Toolkit
import java.awt.datatransfer.DataFlavor
import java.awt.datatransfer.Transferable
import java.awt.image.BufferedImage
import java.io.File
import javax.imageio.ImageIO
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal actual val showAttachmentPasteImage = true

@OptIn(ExperimentalFoundationApi::class)
@Composable
internal actual fun ComposerClipboardMenu(host: ComposerClipboardHost, content: @Composable (Modifier) -> Unit) {
    ContextMenuDataProvider(items = {
        val available = host.paste != null && runCatching {
            Toolkit.getDefaultToolkit().systemClipboard.isDataFlavorAvailable(DataFlavor.imageFlavor)
        }.getOrDefault(false)
        if (available) listOf(ContextMenuItem("Paste image") { host.paste?.invoke(true) }) else emptyList()
    }) { content(Modifier) }
}

@Composable
internal actual fun rememberClipboardImageReader(): ReadClipboardImage = remember {
    { explicit ->
        val clipboard = Toolkit.getDefaultToolkit().systemClipboard
        val accepted = takeClipboardImage(explicit, clipboard.isDataFlavorAvailable(DataFlavor.imageFlavor),
            clipboard.isDataFlavorAvailable(DataFlavor.stringFlavor))
        if (accepted) desktopImageLoad {
            check(takeClipboardImage(explicit, clipboard.isDataFlavorAvailable(DataFlavor.imageFlavor),
                clipboard.isDataFlavorAvailable(DataFlavor.stringFlavor))) { "The clipboard changed. Paste again." }
            clipboard.getData(DataFlavor.imageFlavor)
        } else null
    }
}

internal fun clipboardImageLoad(transfer: Transferable?, explicit: Boolean): ImportComposerImage? {
    if (transfer == null || !takeClipboardImage(explicit, transfer.isDataFlavorSupported(DataFlavor.imageFlavor),
            transfer.isDataFlavorSupported(DataFlavor.stringFlavor))) return null
    return desktopImageLoad { transfer.getTransferData(DataFlavor.imageFlavor) }
}

private fun desktopImageLoad(read: () -> Any?): ImportComposerImage = { maxBytes ->
    var scratch: File? = null
    try {
        withContext(Dispatchers.IO) {
            val source = read() as? Image
                ?: error("The clipboard image couldn’t be read")
            val width = source.getWidth(null)
            val height = source.getHeight(null)
            check(width > 0 && height > 0 && width.toLong() * height <= 32L * 1024 * 1024) { "The clipboard image is too large or unreadable" }
            val image = source as? BufferedImage ?: BufferedImage(width, height, BufferedImage.TYPE_INT_ARGB).apply {
                createGraphics().let { graphics ->
                    try { check(graphics.drawImage(source, 0, 0, null)) { "The clipboard image couldn’t be read" } }
                    finally { graphics.dispose() }
                }
            }
            val out = File.createTempFile("mux-clipboard-", ".png").apply { deleteOnExit() }
            scratch = out
            check(ImageIO.write(image, "png", out)) { "The clipboard image couldn’t be read" }
            check(out.length() in 1..maxBytes) { "The clipboard image is too large" }
            ClipboardImage(PickedFile(out.path, "image/png", "Pasted image.png", width, height), out.length(), { out.delete() })
        }.also { scratch = null }
    } finally {
        scratch?.delete()
    }
}
