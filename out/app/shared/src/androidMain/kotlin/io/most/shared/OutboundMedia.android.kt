package io.most.shared

import android.graphics.Bitmap
import android.graphics.ColorSpace
import android.graphics.ImageDecoder
import android.media.MediaMetadataRetriever
import android.net.Uri
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.effect.Presentation
import androidx.media3.transformer.AudioEncoderSettings
import androidx.media3.transformer.Composition
import androidx.media3.transformer.DefaultEncoderFactory
import androidx.media3.transformer.EditedMediaItem
import androidx.media3.transformer.EditedMediaItemSequence
import androidx.media3.transformer.Effects
import androidx.media3.transformer.ExportException
import androidx.media3.transformer.ExportResult
import androidx.media3.transformer.Transformer
import androidx.media3.transformer.VideoEncoderSettings
import java.io.File
import java.io.IOException
import kotlin.coroutines.resume
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext

internal actual fun outboundVideoInfo(path: String): OutboundVideo? = runCatching {
    MediaMetadataRetriever().use { retriever ->
        retriever.setDataSource(path)
        val width = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_WIDTH)?.toIntOrNull() ?: 0
        val height = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_HEIGHT)?.toIntOrNull() ?: 0
        val duration = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)?.toIntOrNull() ?: 0
        val rotation = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_VIDEO_ROTATION)?.toIntOrNull() ?: 0
        if (width <= 0 || height <= 0 || duration <= 0) return@use null
        val audio = retriever.extractMetadata(MediaMetadataRetriever.METADATA_KEY_HAS_AUDIO) == "yes"
        if (rotation % 180 == 0) OutboundVideo(width, height, duration, audio)
        else OutboundVideo(height, width, duration, audio)
    }
}.getOrNull()

internal actual fun encodeOutboundPhoto(
    input: String, output: String, maxSide: Int, quality: Int, jpegAllowed: Boolean, pngAllowed: Boolean,
): PickedFile? {
    return try {
        val bitmap = ImageDecoder.decodeBitmap(ImageDecoder.createSource(File(input))) { decoder, info, _ ->
            val width = info.size.width
            val height = info.size.height
            require(!info.isAnimated && width > 0 && height > 0 && width.toLong() * height <= 128_000_000)
            val target = fittedSize(width, height, maxSide)
            decoder.setTargetSize(target.first, target.second)
            decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
            decoder.setTargetColorSpace(ColorSpace.get(ColorSpace.Named.SRGB))
        }
        try {
            val jpeg = !bitmap.hasAlpha() && jpegAllowed
            if (!jpeg && !pngAllowed) return null
            val mime = if (jpeg) "image/jpeg" else "image/png"
            val format = if (jpeg) Bitmap.CompressFormat.JPEG else Bitmap.CompressFormat.PNG
            val written = File(output).outputStream().buffered().use { bitmap.compress(format, quality, it) }
            if (written) PickedFile(output, mime, "", bitmap.width, bitmap.height) else null
        } finally {
            bitmap.recycle()
        }
    } catch (_: IOException) {
        null
    } catch (_: IllegalArgumentException) {
        null
    } catch (_: OutOfMemoryError) {
        null
    }
}

@OptIn(UnstableApi::class)
internal actual suspend fun encodeOutboundVideo(
    input: String, output: String, source: OutboundVideo, fit: OutboundVideoFit,
): Boolean = withContext(Dispatchers.Main.immediate) {
    val context = AndroidContent.context ?: return@withContext false
    val (width, height) = fittedSize(source.width, source.height, fit.maxSide)
    val resolution = Presentation.createForWidthAndHeight(
        (width and -2).coerceAtLeast(2), (height and -2).coerceAtLeast(2), Presentation.LAYOUT_SCALE_TO_FIT,
    )
    val item = EditedMediaItem.Builder(MediaItem.fromUri(Uri.fromFile(File(input))))
        .setEffects(Effects(emptyList(), listOf(resolution)))
        .build()
    val sequence = if (source.hasAudio) EditedMediaItemSequence.withAudioAndVideoFrom(listOf(item))
        else EditedMediaItemSequence.withVideoFrom(listOf(item))
    val composition = Composition.Builder(sequence)
        .setHdrMode(Composition.HDR_MODE_TONE_MAP_HDR_TO_SDR_USING_OPEN_GL)
        .build()
    val encoders = DefaultEncoderFactory.Builder(context)
        .setRequestedVideoEncoderSettings(VideoEncoderSettings.Builder().setBitrate(fit.videoBitrate).build())
    if (source.hasAudio) {
        encoders.setRequestedAudioEncoderSettings(AudioEncoderSettings.Builder().setBitrate(fit.audioBitrate).build())
    }
    val transformer = Transformer.Builder(context)
        .setVideoMimeType(MimeTypes.VIDEO_H264)
        .setAudioMimeType(MimeTypes.AUDIO_AAC)
        .setEncoderFactory(encoders.build())
        .build()
    try {
        suspendCancellableCoroutine { result ->
            transformer.addListener(object : Transformer.Listener {
                override fun onCompleted(composition: Composition, exportResult: ExportResult) {
                    if (result.isActive) result.resume(exportResult.videoFrameCount > 0)
                }

                override fun onError(composition: Composition, exportResult: ExportResult, exportException: ExportException) {
                    if (result.isActive) result.resume(false)
                }
            })
            try {
                transformer.start(composition, output)
            } catch (_: IllegalStateException) {
                if (result.isActive) result.resume(false)
            } catch (_: IllegalArgumentException) {
                if (result.isActive) result.resume(false)
            }
        }
    } finally {
        withContext(NonCancellable) { transformer.cancel() }
    }
}

internal actual fun writeOutboundVideoThumbnail(input: String, output: String, video: OutboundVideo): Boolean = runCatching {
    MediaMetadataRetriever().use { retriever ->
        retriever.setDataSource(input)
        val (width, height) = fittedSize(video.width, video.height, MaxVideoThumbnailSide)
        val bitmap = retriever.getScaledFrameAtTime(0, MediaMetadataRetriever.OPTION_CLOSEST_SYNC, width, height)
            ?: return@use false
        try {
            File(output).outputStream().buffered().use { bitmap.compress(Bitmap.CompressFormat.JPEG, 82, it) }
        } finally {
            bitmap.recycle()
        }
    }
}.getOrDefault(false)

internal actual fun outboundMediaScratchRoot(): String = AndroidContent.context?.cacheDir?.let {
    File(it, "outbound-media").path
} ?: throw IOException("The media cache is unavailable")
