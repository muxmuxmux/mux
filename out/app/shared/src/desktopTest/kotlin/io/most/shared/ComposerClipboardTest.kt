package io.most.shared

import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.unit.Density
import java.awt.Canvas
import java.awt.event.InputEvent
import java.awt.event.KeyEvent as AwtKeyEvent
import java.awt.datatransfer.DataFlavor
import java.awt.datatransfer.Transferable
import java.awt.image.BufferedImage
import java.io.File
import javax.imageio.ImageIO
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ComposerClipboardTest {
    @Test
    fun shortcutConsumesOnlyAnAcceptedImageWithoutReadingSystemClipboard() = runTest {
        val host = ComposerClipboardHost()
        var accepts = true
        var attempts = 0
        host.paste = { explicit ->
            assertFalse(explicit)
            attempts++
            accepts
        }
        val scene = ImageComposeScene(200, 80, Density(1f), coroutineContext = coroutineContext) {
            val focus = remember { FocusRequester() }
            Box(Modifier.fillMaxSize().focusRequester(focus).composerClipboardKeys(host).focusable())
            LaunchedEffect(focus) { focus.requestFocus() }
        }
        try {
            scene.render().close()
            runCurrent()
            scene.render().close()
            fun paste(meta: Boolean, shift: Boolean = false): Boolean {
                val mask = (if (meta) InputEvent.META_DOWN_MASK else InputEvent.CTRL_DOWN_MASK) or
                    (if (shift) InputEvent.SHIFT_DOWN_MASK else 0)
                val native = AwtKeyEvent(Canvas(), AwtKeyEvent.KEY_PRESSED, 10, mask, AwtKeyEvent.VK_V, 'v')
                return scene.sendKeyEvent(KeyEvent(Key.V, KeyEventType.KeyDown,
                    isMetaPressed = meta, isCtrlPressed = !meta, isShiftPressed = shift, nativeEvent = native))
            }
            assertTrue(paste(meta = true))
            accepts = false
            assertFalse(paste(meta = false))
            assertFalse(paste(meta = true, shift = true))
            assertEquals(2, attempts)
        } finally {
            scene.close()
        }
    }

    @Test
    fun imageIsStagedWithoutSendingAndIsRemovedOnDiscard() = runTest {
        val source = BufferedImage(24, 16, BufferedImage.TYPE_INT_ARGB).apply {
            setRGB(12, 8, 0x77ff00ff)
        }
        val transfer = FixtureTransfer(image = source)
        val load = assertNotNull(clipboardImageLoad(transfer, explicit = false))
        assertEquals(0, transfer.reads)
        val image = load(4096)
        val file = File(image.file.path)
        try {
            assertEquals(1, transfer.reads)
            assertEquals("image/png", image.file.mime)
            assertEquals(24, image.file.width)
            assertEquals(16, image.file.height)
            assertEquals(source.getRGB(12, 8), ImageIO.read(file).getRGB(12, 8))
        } finally {
            image.discard()
        }
        assertFalse(file.exists())
    }

    @Test
    fun textAndMixedClipboardUseNormalPasteUnlessImageIsExplicit() {
        val text = FixtureTransfer(text = "Synthetic text")
        assertNull(clipboardImageLoad(text, explicit = false))
        assertNull(clipboardImageLoad(text, explicit = true))
        val mixed = FixtureTransfer(BufferedImage(2, 2, BufferedImage.TYPE_INT_ARGB), "Synthetic caption")
        assertNull(clipboardImageLoad(mixed, explicit = false))
        assertNotNull(clipboardImageLoad(mixed, explicit = true))
        assertEquals(0, mixed.reads)
    }

    @Test
    fun invalidImageAndRouteBytesFailBeforeAnAttachmentIsAccepted() = runTest {
        val invalid = assertNotNull(clipboardImageLoad(FixtureTransfer(image = "fake"), explicit = false))
        assertFailsWith<IllegalStateException> { invalid(4096) }
        val size = assertNotNull(clipboardImageLoad(FixtureTransfer(
            image = BufferedImage(2, 2, BufferedImage.TYPE_INT_ARGB),
        ), explicit = false))
        assertFailsWith<IllegalStateException> { size(1) }
    }

    @Test
    fun disposalWaitsForAnInProgressSendAndCancellationReleasesTheFile() = runTest {
        var removed = false
        val image = ClipboardImage(PickedFile("synthetic", "image/png", "synthetic.png"), 42) { removed = true }
        val entered = CompletableDeferred<Unit>()
        val block = CompletableDeferred<Unit>()
        val job = launch {
            image.send {
                entered.complete(Unit)
                block.await()
            }
        }
        entered.await()
        image.discard()
        assertFalse(removed)
        job.cancelAndJoin()
        assertTrue(removed)
    }

    private class FixtureTransfer(private val image: Any? = null, private val text: String? = null) : Transferable {
        var reads = 0
        override fun getTransferDataFlavors(): Array<DataFlavor> =
            listOfNotNull(DataFlavor.imageFlavor.takeIf { image != null }, DataFlavor.stringFlavor.takeIf { text != null }).toTypedArray()
        override fun isDataFlavorSupported(flavor: DataFlavor): Boolean = flavor in transferDataFlavors
        override fun getTransferData(flavor: DataFlavor): Any? {
            reads++
            return when (flavor) {
                DataFlavor.imageFlavor -> image
                DataFlavor.stringFlavor -> text
                else -> null
            }
        }
    }
}
