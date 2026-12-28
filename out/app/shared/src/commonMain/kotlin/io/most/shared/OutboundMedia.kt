package io.most.shared

import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private const val JpegMime = "image/jpeg"
private const val PngMime = "image/png"
internal const val Mp4Mime = "video/mp4"

internal fun MediaKind.canFit(kind: String): Boolean = when (kind) {
    "image" -> takes(JpegMime) || takes(PngMime)
    "video" -> takes(Mp4Mime)
    else -> false
}

internal data class OutboundVideo(val width: Int, val height: Int, val durationMs: Int, val hasAudio: Boolean)

internal data class OutboundVideoFit(val maxSide: Int, val videoBitrate: Int, val audioBitrate: Int)

internal const val MaxVideoThumbnailSide = 640

internal fun outboundVideoFit(source: OutboundVideo, maxBytes: Long, attempt: Int): OutboundVideoFit? {
    val maxSide = if (attempt == 0) 1280 else 640
    val audioBitrate = if (!source.hasAudio) 0 else if (attempt == 0) 96_000 else 64_000
    val preferredBitrate = if (attempt == 0) 4_000_000 else 1_200_000
    if (source.durationMs <= 0) return null
    val bitrate = if (maxBytes <= 0) preferredBitrate else {
        val overheadBudget = if (attempt == 0) 0.88 else 0.70
        val target = maxBytes.toDouble() * 8_000 * overheadBudget / source.durationMs - audioBitrate
        minOf(target.toInt(), preferredBitrate)
    }
    return if (bitrate >= 140_000) OutboundVideoFit(maxSide, bitrate, audioBitrate) else null
}

internal fun fittedSize(width: Int, height: Int, maxSide: Int): Pair<Int, Int> {
    val scale = minOf(1.0, maxSide.toDouble() / maxOf(width, height))
    return (width * scale).toInt().coerceAtLeast(1) to (height * scale).toInt().coerceAtLeast(1)
}

internal data class PreparedAttachment(val file: PickedFile, val thumbnailPath: String? = null)

internal expect suspend fun <T> withPreparedAttachment(
    file: PickedFile,
    kind: String,
    limits: MediaKind,
    videoThumbnail: Boolean,
    submit: suspend (PreparedAttachment) -> T,
): T

suspend fun Api.sendMedia(
    conversationId: Long,
    kind: String,
    file: PickedFile,
    caption: String = "",
    replyTo: String? = null,
    profileId: String? = null,
): Item = sendMedia(conversationId, kind, file, caption, replyTo, profileId, stillCurrent = { true })

internal suspend fun Api.sendMedia(
    conversationId: Long,
    kind: String,
    file: PickedFile,
    caption: String,
    replyTo: String?,
    profileId: String?,
    stillCurrent: () -> Boolean,
    immediate: ImmediateChatSend? = null,
    onDispatch: () -> Unit = {},
): Item {
    var submitting = false
    suspend fun send(prepared: PreparedAttachment): Item {
        currentCoroutineContext().ensureActive()
        if (!stillCurrent()) throw CoreError("The selected chat changed. Send the attachment from that chat.", NotQueued)
        val attachment = prepared.file
        submitting = true
        onDispatch()
        return client.request("channel.send_media", buildJsonObject {
            put("conversation_id", conversationId)
            immediate?.addTo(this)
            put("kind", kind)
            put("path", attachment.path)
            put("mime", attachment.mime)
            put("name", attachment.name)
            put("caption", caption)
            profileId?.let { put("profile_id", it) }
            if (!replyTo.isNullOrBlank()) put("reply_to", replyTo)
            if (attachment.width > 0) put("width", attachment.width)
            if (attachment.height > 0) put("height", attachment.height)
            if (attachment.durationMs > 0) put("duration_ms", attachment.durationMs)
            if (attachment.waveform.isNotEmpty()) {
                put("waveform", JsonArray(attachment.waveform.map { JsonPrimitive(it) }))
            }
            prepared.thumbnailPath?.let { put("thumbnail_path", it) }
        })
    }

    try {
        if (kind != "image" && kind != "video") return send(PreparedAttachment(file))
        val features = features(conversationId)
        val media = features.media
        val limits = media?.kinds?.get(kind)
        // Use the opened room's capabilities, independently of any cached picker or new-DM estimate.
        if (media == null || !media.localPreparation || limits == null || features.unavailableReason.isNotEmpty()) {
            return send(PreparedAttachment(file))
        }
        if (!stillCurrent()) throw CoreError("The selected chat changed. Send the attachment from that chat.")
        return withPreparedAttachment(file, kind, limits, media.videoThumbnail, ::send)
    } catch (e: Exception) {
        e.rethrowCancellation()
        if (!submitting) throw CoreError(e.message ?: "The attachment couldn’t be prepared.", NotQueued)
        throw e
    }
}

internal expect fun outboundVideoInfo(path: String): OutboundVideo?

internal expect fun encodeOutboundPhoto(
    input: String, output: String, maxSide: Int, quality: Int, jpegAllowed: Boolean, pngAllowed: Boolean,
): PickedFile?

internal expect suspend fun encodeOutboundVideo(
    input: String, output: String, source: OutboundVideo, fit: OutboundVideoFit,
): Boolean

internal expect fun writeOutboundVideoThumbnail(input: String, output: String, video: OutboundVideo): Boolean

internal expect fun outboundMediaScratchRoot(): String
