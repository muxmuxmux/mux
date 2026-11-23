package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.ImageBitmap
import kotlin.concurrent.Volatile

/** Decodes an encoded image (PNG/JPEG/WebP). */
expect fun decodeImage(bytes: ByteArray): ImageBitmap?

/** Loads a local image file, scaled down to at most [maxSize] pixels on the long side. */
expect fun loadImageFile(path: String, maxSize: Int): ImageBitmap?

/** Formats a timestamp for list rows: time today, otherwise the date. */
expect fun formatTime(ts: Long, withTime: Boolean = false): String

@Composable
expect fun PlatformBackHandler(enabled: Boolean, onBack: () -> Unit)

/** Runs a bridgev2 "cookies" login step in an embedded web view (login-and-health.md). */
@Composable
expect fun CookieLoginView(params: CookiesParams, onCookies: (Map<String, String>) -> Unit, onCancel: () -> Unit)

/**
 * The platform's background-execution checks, if any. With [onOpenDoctor], a summary that opens the
 * connection doctor; without it, only the most important fix.
 */
@Composable
expect fun BackgroundHealthCard(onOpenDoctor: (() -> Unit)? = null)

/** The connection doctor screen (login-and-health.md); Android only. */
@Composable
expect fun ConnectionDoctorScreen(onBack: () -> Unit)

/** Shared UI state that platform code (notifications) reads. */
object UiState {
    /** The conversation open on screen, so its messages don't raise notifications. */
    @Volatile
    var visibleConversationId: Long? = null
}
