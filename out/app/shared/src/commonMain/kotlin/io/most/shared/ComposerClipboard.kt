package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch

internal fun takeClipboardImage(explicit: Boolean, hasImage: Boolean, hasText: Boolean): Boolean =
    hasImage && (explicit || !hasText)

internal class ClipboardImage(val file: PickedFile, val bytes: Long, private val delete: () -> Unit) {
    private var using = false
    private var discarded = false

    suspend fun <T> send(block: suspend () -> T): T {
        using = true
        try { return block() } finally {
            using = false
            if (discarded) delete()
        }
    }

    fun discard() {
        discarded = true
        if (!using) delete()
    }
}
internal typealias ImportComposerImage = suspend (maxBytes: Long) -> ClipboardImage
internal typealias ReadClipboardImage = (explicit: Boolean) -> ImportComposerImage?

@Composable
internal expect fun rememberClipboardImageReader(): ReadClipboardImage

@Composable
internal expect fun ComposerClipboardMenu(host: ComposerClipboardHost, content: @Composable (Modifier) -> Unit)

internal expect val showAttachmentPasteImage: Boolean

internal class ComposerClipboardHost {
    var paste: ((Boolean) -> Boolean)? = null
    var importImage: ((ImportComposerImage, () -> Unit) -> Boolean)? = null
}

internal val LocalComposerClipboard = compositionLocalOf<ComposerClipboardHost?> { null }

internal fun Modifier.composerClipboardKeys(host: ComposerClipboardHost): Modifier = onPreviewKeyEvent {
    it.type == KeyEventType.KeyDown && it.key == Key.V && (it.isCtrlPressed || it.isMetaPressed) &&
        !it.isShiftPressed && !it.isAltPressed && host.paste?.invoke(false) == true
}

@Composable
internal fun rememberComposerImagePaste(
    enabled: Boolean, maxBytes: Long, onError: (String) -> Unit, accept: (ClipboardImage) -> Boolean,
): (() -> Unit)? {
    val host = LocalComposerClipboard.current
    if (!enabled || host == null) return null
    val read by rememberUpdatedState(rememberClipboardImageReader())
    val receive by rememberUpdatedState(accept)
    val limit by rememberUpdatedState(maxBytes)
    val error by rememberUpdatedState(onError)
    val scope = rememberCoroutineScope()
    DisposableEffect(host) {
        var job: Job? = null
        val importImage: (ImportComposerImage, () -> Unit) -> Boolean = importImage@{ load, release ->
            if (job?.isActive == true) return@importImage false
            job = scope.launch(start = CoroutineStart.UNDISPATCHED) {
                var image: ClipboardImage? = null
                try {
                    val loaded = load(limit)
                    image = loaded
                    if (receive(loaded)) image = null
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error(e.message ?: "The clipboard image couldn’t be read")
                } finally {
                    image?.discard()
                    release()
                }
            }
            true
        }
        val paste: (Boolean) -> Boolean = paste@{ explicit ->
            val load = try { read(explicit) } catch (_: Exception) {
                error("The clipboard image couldn’t be read")
                return@paste explicit
            }
            if (load == null) {
                if (explicit) error("No image on the clipboard")
                return@paste explicit
            }
            importImage(load) {}
            true
        }
        host.importImage = importImage
        host.paste = paste
        onDispose {
            host.paste = null
            host.importImage = null
            job?.cancel()
        }
    }
    return { host.paste?.invoke(true) }
}
