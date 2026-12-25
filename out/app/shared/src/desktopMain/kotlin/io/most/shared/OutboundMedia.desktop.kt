package io.most.shared

import java.io.File
import kotlinx.coroutines.delay

internal object MacOutboundMediaNative {
    external fun photo(
        input: String, output: String, maxSide: Int, quality: Int, jpegAllowed: Boolean, pngAllowed: Boolean,
    ): IntArray?
    external fun videoInfo(input: String): IntArray?
    external fun startVideo(input: String, output: String, maxSide: Int, videoBitrate: Int, audioBitrate: Int): Long
    external fun videoState(handle: Long): Int
    external fun closeVideo(handle: Long)
    external fun thumbnail(input: String, output: String, maxSide: Int): Boolean
}

internal actual fun outboundVideoInfo(path: String): OutboundVideo? {
    if (!MacEmailNative.available) return null
    val values = MacOutboundMediaNative.videoInfo(path) ?: return null
    return OutboundVideo(values[0], values[1], values[2], values[3] != 0)
}

internal actual fun encodeOutboundPhoto(
    input: String, output: String, maxSide: Int, quality: Int, jpegAllowed: Boolean, pngAllowed: Boolean,
): PickedFile? {
    if (!MacEmailNative.available) return null
    val values = MacOutboundMediaNative.photo(input, output, maxSide, quality, jpegAllowed, pngAllowed) ?: return null
    return PickedFile(output, if (values[0] == 1) "image/jpeg" else "image/png", "", values[1], values[2])
}

internal actual suspend fun encodeOutboundVideo(
    input: String, output: String, source: OutboundVideo, fit: OutboundVideoFit,
): Boolean {
    if (!MacEmailNative.available) return false
    val handle = MacOutboundMediaNative.startVideo(input, output, fit.maxSide, fit.videoBitrate, fit.audioBitrate)
    if (handle == 0L) return false
    try {
        var state = MacOutboundMediaNative.videoState(handle)
        while (state == 0) {
            delay(150)
            state = MacOutboundMediaNative.videoState(handle)
        }
        return state == 1
    } finally {
        MacOutboundMediaNative.closeVideo(handle)
    }
}

internal actual fun writeOutboundVideoThumbnail(input: String, output: String, video: OutboundVideo): Boolean =
    MacEmailNative.available && MacOutboundMediaNative.thumbnail(input, output, MaxVideoThumbnailSide)

internal actual fun outboundMediaScratchRoot(): String =
    File(System.getProperty("user.home"), "Library/Caches/io.most/outbound-media").path
