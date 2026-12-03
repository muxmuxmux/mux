package io.most.shared

import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFocusRequest
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioTrack
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import com.k2fsa.sherpa.onnx.OfflineTts
import com.k2fsa.sherpa.onnx.OfflineTtsConfig
import com.k2fsa.sherpa.onnx.OfflineTtsModelConfig
import com.k2fsa.sherpa.onnx.OfflineTtsVitsModelConfig
import java.io.File
import java.util.concurrent.LinkedBlockingQueue

/** mux voices on Android (talk-mode.md "mux voices"): files under filesDir/voices. */
class AndroidMuxVoices(context: Context) : MuxVoicesPlatform {
    private val app = context.applicationContext
    private val root = File(app.filesDir, "voices")
    private val connectivity = app.getSystemService(ConnectivityManager::class.java)
    private fun installer(stop: () -> Boolean = { false }) =
        MuxVoicesInstaller(root, MuxVoicesCatalog.android, HttpRangeSource("mux"), stop)

    override val downloadBytes: Long get() = installer().totalDownloadBytes
    override fun isInstalled() = installer().isInstalled()
    override fun installedBytes() = installer().installedBytes()
    override fun downloadedBytes() = installer().downloadedBytes()
    override fun install(shouldStop: () -> Boolean, progress: (Long, Long) -> Unit) = installer(shouldStop).install(progress)
    override fun delete() = installer().delete()

    override fun metered(): Boolean = connectivity?.isActiveNetworkMetered ?: false

    override fun watchUnmetered(onUnmetered: () -> Unit): () -> Unit {
        val cm = connectivity ?: return {}
        var fired = false
        val cb = object : ConnectivityManager.NetworkCallback() {
            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
                if (!fired && caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) &&
                    caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                    fired = true
                    onUnmetered()
                }
            }
        }
        cm.registerDefaultNetworkCallback(cb)
        return { runCatching { cm.unregisterNetworkCallback(cb) } }
    }

    override val output: SpeechOutput by lazy { SherpaSpeechOutput(File(root, "installed"), app) }
}

/**
 * The mux voices engine: sherpa-onnx loaded from the downloaded library, one sentence at a time into
 * an AudioTrack (apps.md "Text to speech: sherpa-onnx"). Utterances queue on one worker thread.
 */
private class SherpaSpeechOutput(private val dir: File, context: Context) : SpeechOutput {
    private val audio = context.getSystemService(AudioManager::class.java)
    private val queue = LinkedBlockingQueue<Job>()
    @Volatile private var generation = 0
    private var engines = HashMap<String, OfflineTts>()
    private var track: AudioTrack? = null
    private val attributes = AudioAttributes.Builder()
        .setUsage(AudioAttributes.USAGE_ASSISTANT)
        .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
        .build()
    private val focus = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN_TRANSIENT_MAY_DUCK)
        .setAudioAttributes(attributes)
        .setOnAudioFocusChangeListener { change ->
            if (change == AudioManager.AUDIOFOCUS_LOSS || change == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT) stop()
        }
        .build()

    private class Job(val text: String, val voice: String, val rate: Float, val generation: Int, val onDone: () -> Unit)

    private val worker = Thread({
        while (true) {
            val job = try { queue.take() } catch (_: InterruptedException) { break }
            try {
                if (job.generation == generation) speakNow(job)
            } catch (e: Throwable) {
                voiceLog("mux voice error=${e::class.simpleName}")
            } finally {
                job.onDone()
                if (queue.isEmpty()) audio.abandonAudioFocusRequest(focus)
            }
        }
    }, "mux-voice-tts").apply { isDaemon = true }

    override val available: Boolean get() = File(dir, "version").isFile
    override fun voices() = emptyList<TalkVoice>()

    override fun speak(text: String, voice: String, rate: Float, pitch: Float, onDone: () -> Unit) {
        if (!available || inCall(audio)) { onDone(); return }
        if (!worker.isAlive) synchronized(this) { if (!worker.isAlive) worker.start() }
        queue.put(Job(text, voice, rate, generation, onDone))
    }

    override fun stop() {
        generation++
        val dropped = ArrayList<Job>()
        queue.drainTo(dropped)
        track?.let { runCatching { it.pause(); it.flush() } }
        dropped.forEach { it.onDone() }
        audio.abandonAudioFocusRequest(focus)
    }

    private fun engine(voice: String): OfflineTts {
        engines[voice]?.let { return it }
        loadLibrary(dir)
        val name = voice.removePrefix("mux:")
        val started = System.nanoTime()
        val tts = OfflineTts(config = OfflineTtsConfig(model = OfflineTtsModelConfig(
            vits = OfflineTtsVitsModelConfig(
                model = File(dir, "$name/model.onnx").path,
                tokens = File(dir, "$name/tokens.txt").path,
                dataDir = File(dir, "espeak-ng-data").path,
            ),
            numThreads = 2,
        )))
        voiceLog("mux voice load voice=$name ms=${(System.nanoTime() - started) / 1_000_000}")
        // One voice stays loaded; switching frees the other.
        engines.values.forEach { it.release() }
        engines.clear()
        engines[voice] = tts
        return tts
    }

    private fun speakNow(job: Job) {
        val tts = engine(job.voice)
        val rate = tts.sampleRate()
        val t = track?.takeIf { it.sampleRate == rate } ?: AudioTrack.Builder()
            .setAudioAttributes(attributes)
            .setAudioFormat(AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_FLOAT)
                .setSampleRate(rate).setChannelMask(AudioFormat.CHANNEL_OUT_MONO).build())
            .setTransferMode(AudioTrack.MODE_STREAM)
            .setBufferSizeInBytes(AudioTrack.getMinBufferSize(rate, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_FLOAT) * 4)
            .build().also { track?.release(); track = it }
        audio.requestAudioFocus(focus)
        t.play()
        val started = System.nanoTime()
        var samples = 0L
        var writing = 0L
        var firstChunkMs = -1L
        tts.generateWithCallback(job.text, sid = 0, speed = job.rate) { chunk ->
            if (job.generation != generation) return@generateWithCallback 0
            if (firstChunkMs < 0) firstChunkMs = (System.nanoTime() - started) / 1_000_000
            samples += chunk.size
            val w = System.nanoTime()
            t.write(chunk, 0, chunk.size, AudioTrack.WRITE_BLOCKING)
            writing += System.nanoTime() - w
            if (job.generation != generation) 0 else 1
        }
        // The real-time factor for the docs (talk-mode.md "Speed"): generation time without the
        // blocking writes, over the audio's length; no text is logged.
        val genMs = (System.nanoTime() - started - writing) / 1_000_000
        val audioMs = samples * 1000 / rate
        voiceLog("mux voice spoke audio_ms=$audioMs gen_ms=$genMs first_ms=$firstChunkMs rtf=${if (audioMs > 0) "%.3f".format(genMs.toDouble() / audioMs) else "-"}")
    }

    companion object {
        @Volatile private var loaded = false

        /** Loads the downloaded library once per process. */
        fun loadLibrary(dir: File) {
            if (loaded) return
            synchronized(this) {
                if (!loaded) {
                    System.load(File(dir, "engine/libsherpa-onnx-jni.so").absolutePath)
                    loaded = true
                }
            }
        }
    }
}
