package io.most.shared

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.MediaMuxer
import android.media.MediaRecorder
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.platform.LocalContext
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import java.io.File
import java.nio.ByteOrder
import java.util.UUID
import java.util.concurrent.atomic.AtomicInteger

/**
 * The voice panel's recorder (views.md "Voice"): AudioRecord captures 48 kHz mono PCM once; a
 * MediaCodec encoder writes it as Ogg Opus or AAC in MP4 through MediaMuxer, and a 16 kHz copy
 * feeds the live transcript. Pausing stops AudioRecord, so the microphone (and the system's
 * microphone indicator) is off; timestamps count captured samples, so the note has no gap.
 */
internal class AndroidVoiceRecorder(private val context: Context) : VoiceRecorder {
    override val available = true
    var requestPermission: (() -> Unit)? = null
    private var pending: Triple<VoiceFormat?, () -> Unit, (String) -> Unit>? = null

    private val lock = Any()
    private var worker: java.lang.Thread? = null
    private var record: AudioRecord? = null
    private var encoder: VoiceEncoder? = null
    private var format: VoiceFormat? = null
    @Volatile private var running = false
    @Volatile private var paused = false
    @Volatile private var captured = 0L
    @Volatile private var failure: String? = null
    private val peak = AtomicInteger(0)
    private val levels = ArrayList<Int>()
    private val speech = SpeechBuffer()

    override fun start(format: VoiceFormat?, onStarted: () -> Unit, onError: (String) -> Unit) {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
            pending = Triple(format, onStarted, onError)
            requestPermission?.invoke()
            return
        }
        begin(format, onStarted, onError)
    }

    fun permissionResult(granted: Boolean) {
        val (format, onStarted, onError) = pending ?: return
        pending = null
        if (granted) begin(format, onStarted, onError) else onError("mux needs the microphone to record")
    }

    private val audio = context.getSystemService(android.media.AudioManager::class.java)
    // Media pauses while the user speaks (talk-mode.md "Audio, screen and battery").
    private val focus = android.media.AudioFocusRequest.Builder(android.media.AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_EXCLUSIVE)
        .setAudioAttributes(android.media.AudioAttributes.Builder()
            .setUsage(android.media.AudioAttributes.USAGE_ASSISTANT)
            .setContentType(android.media.AudioAttributes.CONTENT_TYPE_SPEECH).build())
        .setOnAudioFocusChangeListener { }
        .build()

    @SuppressLint("MissingPermission")
    private fun begin(format: VoiceFormat?, onStarted: () -> Unit, onError: (String) -> Unit) {
        cancel()
        if (inCall(audio)) {
            onError("Recording isn't available during a call")
            return
        }
        val rate = VoicePcm.CAPTURE_RATE
        val min = AudioRecord.getMinBufferSize(rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
        val r = try {
            AudioRecord(MediaRecorder.AudioSource.MIC, rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, maxOf(min, FRAME * 2 * 8))
        } catch (e: Exception) {
            onError("Recording failed: ${e.message ?: "the microphone is busy"}")
            return
        }
        if (r.state != AudioRecord.STATE_INITIALIZED) {
            r.release()
            onError("Recording failed: the microphone is busy")
            return
        }
        val enc = try {
            format?.let { VoiceEncoder(it, File(context.pickDir(), "voice-${UUID.randomUUID()}.${if (it == VoiceFormat.Mp4Aac) "m4a" else "ogg"}")) }
        } catch (e: Exception) {
            r.release()
            onError("Recording failed: ${e.message ?: "no encoder"}")
            return
        }
        try {
            r.startRecording()
        } catch (e: Exception) {
            r.release()
            enc?.abort()
            onError("Recording failed: ${e.message ?: "the microphone is busy"}")
            return
        }
        if (r.recordingState != AudioRecord.RECORDSTATE_RECORDING) {
            r.release()
            enc?.abort()
            onError("Recording failed: the microphone is busy")
            return
        }
        record = r
        encoder = enc
        this.format = format
        captured = 0
        failure = null
        paused = false
        running = true
        peak.set(0)
        synchronized(lock) {
            levels.clear()
            speech.clear()
        }
        worker = java.lang.Thread({ capture(r, enc) }, "mux-voice").apply { start() }
        audio.requestAudioFocus(focus)
        onStarted()
    }

    private fun capture(r: AudioRecord, enc: VoiceEncoder?) {
        val buf = ShortArray(FRAME)
        var carry = ShortArray(0)
        var slicePeak = 0
        var sliceSamples = 0
        try {
            while (running) {
                if (paused) {
                    if (r.recordingState == AudioRecord.RECORDSTATE_RECORDING) r.stop()
                    java.lang.Thread.sleep(20)
                    continue
                }
                if (r.recordingState != AudioRecord.RECORDSTATE_RECORDING) r.startRecording()
                val n = r.read(buf, 0, buf.size)
                if (n < 0) throw IllegalStateException("the microphone stopped ($n)")
                if (n == 0) continue
                enc?.feed(buf, n, captured)
                val (samples, rest) = VoicePcm.downsample(buf, n, carry)
                carry = rest
                val level = VoicePcm.level(buf, n)
                peak.accumulateAndGet(level) { a, b -> maxOf(a, b) }
                slicePeak = maxOf(slicePeak, level)
                sliceSamples += n
                synchronized(lock) {
                    speech.append(samples)
                    // One waveform value per 100 ms.
                    if (sliceSamples >= VoicePcm.CAPTURE_RATE / 10) {
                        levels.add(slicePeak)
                        slicePeak = 0
                        sliceSamples = 0
                    }
                }
                captured += n
            }
        } catch (e: Exception) {
            failure = "Recording failed: ${e.message ?: "the microphone stopped"}"
            running = false
        } finally {
            runCatching { if (r.recordingState == AudioRecord.RECORDSTATE_RECORDING) r.stop() }
            r.release()
        }
    }

    override fun pause() {
        paused = true
        audio.abandonAudioFocusRequest(focus)
    }
    override fun resume() {
        audio.requestAudioFocus(focus)
        paused = false
    }

    override val elapsedMs: Long get() = captured * 1000 / VoicePcm.CAPTURE_RATE

    override fun level(): Int = if (paused) 0 else peak.getAndSet(0)

    override val speechSampleCount: Long get() = synchronized(lock) { speech.size }
    override fun speechSamples(from: Long): FloatArray = synchronized(lock) { speech.from(from) }
    override fun dropSpeechBefore(index: Long) = synchronized(lock) { speech.dropBefore(index) }

    private fun halt() {
        audio.abandonAudioFocusRequest(focus)
        running = false
        worker?.join(2_000)
        worker = null
        record = null
    }

    override fun stop(): PickedFile? {
        if (worker == null) return null
        halt()
        val enc = encoder ?: return null
        encoder = null
        val duration = elapsedMs.toInt()
        val f = format ?: VoiceFormat.OggOpus
        val ok = failure == null && runCatching { enc.finish(captured) }.isSuccess
        if (!ok || enc.file.length() == 0L || duration < VoiceSession.MIN_VOICE_MS) {
            enc.abort()
            enc.file.delete()
            return null
        }
        val wave = synchronized(lock) { VoicePcm.waveform(levels) }
        return PickedFile(enc.file.path, f.mime, f.fileName, durationMs = duration, waveform = wave)
    }

    override fun cancel() {
        pending = null
        halt()
        encoder?.let { it.abort(); it.file.delete() }
        encoder = null
        synchronized(lock) { speech.clear() }
    }

    override fun discard(file: PickedFile) {
        File(file.path).delete()
    }

    private companion object {
        /** 20 ms at 48 kHz. */
        const val FRAME = 960
    }
}

/** One voice note being encoded: PCM16 in, Ogg Opus or AAC in MP4 out. */
private class VoiceEncoder(format: VoiceFormat, val file: File) {
    private val codec: MediaCodec
    private val muxer: MediaMuxer
    private val info = MediaCodec.BufferInfo()
    private var track = -1
    private var muxing = false

    init {
        val mime = if (format == VoiceFormat.OggOpus) MediaFormat.MIMETYPE_AUDIO_OPUS else MediaFormat.MIMETYPE_AUDIO_AAC
        val f = MediaFormat.createAudioFormat(mime, VoicePcm.CAPTURE_RATE, 1)
        f.setInteger(MediaFormat.KEY_BIT_RATE, if (format == VoiceFormat.OggOpus) 32_000 else 64_000)
        if (format == VoiceFormat.Mp4Aac) f.setInteger(MediaFormat.KEY_AAC_PROFILE, MediaCodecInfo.CodecProfileLevel.AACObjectLC)
        f.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 16 * 1024)
        codec = MediaCodec.createEncoderByType(mime)
        muxer = try {
            codec.configure(f, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            codec.start()
            MediaMuxer(file.path, if (format == VoiceFormat.OggOpus) MediaMuxer.OutputFormat.MUXER_OUTPUT_OGG else MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4)
        } catch (e: Exception) {
            codec.release()
            file.delete()
            throw e
        }
    }

    fun feed(pcm: ShortArray, count: Int, firstSample: Long) {
        var off = 0
        while (off < count) {
            val idx = codec.dequeueInputBuffer(10_000)
            if (idx < 0) {
                drain(false)
                continue
            }
            val buf = codec.getInputBuffer(idx)!!
            buf.clear()
            val n = minOf(count - off, buf.remaining() / 2)
            buf.order(ByteOrder.LITTLE_ENDIAN).asShortBuffer().put(pcm, off, n)
            codec.queueInputBuffer(idx, 0, n * 2, VoicePcm.presentationUs(firstSample + off), 0)
            off += n
            drain(false)
        }
    }

    private fun drain(end: Boolean) {
        var idle = 0
        while (true) {
            val idx = codec.dequeueOutputBuffer(info, if (end) 10_000 else 0)
            when {
                idx == MediaCodec.INFO_TRY_AGAIN_LATER -> if (!end || ++idle > 100) return
                idx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                    track = muxer.addTrack(codec.outputFormat)
                    muxer.start()
                    muxing = true
                }
                idx >= 0 -> {
                    val out = codec.getOutputBuffer(idx)!!
                    // The codec setup is in the track format already.
                    if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG != 0) info.size = 0
                    if (info.size > 0 && muxing) {
                        out.position(info.offset)
                        out.limit(info.offset + info.size)
                        muxer.writeSampleData(track, out, info)
                    }
                    codec.releaseOutputBuffer(idx, false)
                    if (info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0) return
                }
            }
        }
    }

    fun finish(samples: Long) {
        val idx = codec.dequeueInputBuffer(100_000)
        if (idx >= 0) codec.queueInputBuffer(idx, 0, 0, VoicePcm.presentationUs(samples), MediaCodec.BUFFER_FLAG_END_OF_STREAM)
        drain(true)
        codec.stop()
        codec.release()
        if (!muxing) throw IllegalStateException("Nothing was encoded")
        muxer.stop()
        muxer.release()
        muxing = false
    }

    fun abort() {
        runCatching { codec.stop() }
        runCatching { codec.release() }
        if (muxing) runCatching { muxer.stop() }
        runCatching { muxer.release() }
        muxing = false
    }
}

@Composable
actual fun rememberVoiceRecorder(): VoiceRecorder {
    val context = LocalContext.current
    val recorder = remember { AndroidVoiceRecorder(context.applicationContext) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { recorder.permissionResult(it) }
    recorder.requestPermission = { permission.launch(Manifest.permission.RECORD_AUDIO) }
    DisposableEffect(recorder) { onDispose { recorder.cancel() } }
    return recorder
}

@Composable
actual fun OnAppBackground(onBackground: () -> Unit) {
    val current by rememberUpdatedState(onBackground)
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle) {
        val obs = LifecycleEventObserver { _, e -> if (e == Lifecycle.Event.ON_STOP) current() }
        lifecycle.addObserver(obs)
        onDispose { lifecycle.removeObserver(obs) }
    }
}

actual fun voiceLog(message: String) {
    android.util.Log.i("most", message)
}
