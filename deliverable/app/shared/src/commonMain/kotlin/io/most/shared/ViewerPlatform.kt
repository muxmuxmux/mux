package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap

// The platform side of the media viewer and document previews (views.md "Media viewer",
// "Attachments and emoji").

/** The photo viewer has a fixed edge-to-edge canvas, with bars controlled by its own window. */
@Composable
expect fun ViewerDialog(
    edgeToEdge: Boolean,
    hideSystemBars: Boolean,
    onDismiss: () -> Unit,
    content: @Composable () -> Unit,
)

/** Copies a picture or video into the phone's gallery; returns an error message, or null. */
@Composable
expect fun rememberGallerySaver(): suspend (path: String, mime: String, name: String) -> String?

/** Plays an animated picture (GIF, animated WebP sticker) or a looping silent video, fitted. */
@Composable
expect fun AnimatedMedia(path: String, isVideo: Boolean, modifier: Modifier)

/** Plays a video with the platform's controls, fitted. */
@Composable
internal expect fun VideoPlayer(
    path: String, modifier: Modifier, onPlayback: ((Boolean) -> Unit)? = null,
    photoPlayback: PhotoVideoPlayback? = null,
    waitForFirstFrame: Boolean = false,
    onPresented: (() -> Unit)? = null,
    playing: Boolean = true,
    onPlayerError: ((Int, Int) -> Unit)? = null,
)

/** The number of pages of a PDF, or 0 when it cannot be read. */
expect fun pdfPageCount(path: String): Int

/** One PDF page rendered [width] pixels wide on white, or null. */
expect fun renderPdfPage(path: String, index: Int, width: Int): ImageBitmap?

/** The size of a file in bytes, or 0. */
expect fun fileSizeOf(path: String): Long


internal enum class StoryVideoFailure {
    NoBlob, CacheLookup, CacheLookupTimeout, NativePlayer, FirstFrameTimeout,
}

internal expect suspend fun logStoryVideoFailure(
    stage: StoryVideoFailure, path: String?, mime: String, what: Int?, extra: Int?,
)
