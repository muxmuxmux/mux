package io.most.shared

import com.k2fsa.sherpa.onnx.OfflineTts
import com.k2fsa.sherpa.onnx.OfflineTtsConfig
import com.k2fsa.sherpa.onnx.OfflineTtsModelConfig
import com.k2fsa.sherpa.onnx.OfflineTtsVitsModelConfig
import java.io.File
import java.util.concurrent.LinkedBlockingQueue
import javax.sound.sampled.AudioFormat
import javax.sound.sampled.AudioSystem
import javax.sound.sampled.SourceDataLine

/**
 * mux voices on the Mac (talk-mode.md "mux voices", "Platforms"): Apple silicon only, the same
 * download as Android with the macOS libraries, under ~/Library/Application Support/mux/voices.
 */
class DesktopMuxVoices(private val root: File) : MuxVoicesPlatform {
    private fun installer(stop: () -> Boolean = { false }) =
        MuxVoicesInstaller(root, MuxVoicesCatalog.mac, HttpRangeSource("mux"), stop)

    override val downloadBytes: Long get() = installer().totalDownloadBytes
    override fun isInstalled() = installer().isInstalled()
    override fun installedBytes() = installer().installedBytes()
    override fun downloadedBytes() = installer().downloadedBytes()
    override fun install(shouldStop: () -> Boolean, progress: (Long, Long) -> Unit) = installer(shouldStop).install(progress)
    override fun delete() = installer().delete()
    // The Mac has no metered networks to avoid.
    override fun metered() = false
    override fun watchUnmetered(onUnmetered: () -> Unit): () -> Unit { onUnmetered(); return {} }
    override val output: SpeechOutput by lazy { DesktopSherpaOutput(File(root, "installed")) }

    companion object {
        /** The Mac on Apple silicon, else null: there is no other build of the engine pinned. */
        fun forThisMac(): DesktopMuxVoices? {
            val os = System.getProperty("os.name").orEmpty()
            val arch = System.getProperty("os.arch").orEmpty()
            if (!os.startsWith("Mac") || arch != "aarch64") return null
            return DesktopMuxVoices(File(System.getProperty("user.home"), "Library/Application Support/mux/voices"))
        }
    }
}

private class DesktopSherpaOutput(private val dir: File) : SpeechOutput {
    private class Job(val text: String, val voice: String, val rate: Float, val generation: Int, val onDone: () -> Unit)
    private val queue = LinkedBlockingQueue<Job>()
    @Volatile private var generation = 0
    private val engines = HashMap<String, OfflineTts>()
    @Volatile private var line: SourceDataLine? = null

    private val worker = Thread({
        while (true) {
            val job = try { queue.take() } catch (_: InterruptedException) { break }
            try {
                if (job.generation == generation) speakNow(job)
            } catch (e: Throwable) {
                voiceLog("mux voice error=${e::class.simpleName}")
            } finally {
                job.onDone()
            }
        }
    }, "mux-voice-tts").apply { isDaemon = true }

    override val available: Boolean get() = File(dir, "version").isFile
    override fun voices() = emptyList<TalkVoice>()

    override fun speak(text: String, voice: String, rate: Float, pitch: Float, onDone: () -> Unit) {
        if (!available) { onDone(); return }
        if (!worker.isAlive) synchronized(this) { if (!worker.isAlive) worker.start() }
        queue.put(Job(text, voice, rate, generation, onDone))
    }

    override fun stop() {
        generation++
        val dropped = ArrayList<Job>()
        queue.drainTo(dropped)
        line?.let { runCatching { it.stop(); it.flush(); it.start() } }
        dropped.forEach { it.onDone() }
    }

    private fun engine(voice: String): OfflineTts {
        engines[voice]?.let { return it }
        loadLibraries(dir)
        val name = voice.removePrefix("mux:")
        val tts = OfflineTts(config = OfflineTtsConfig(model = OfflineTtsModelConfig(
            vits = OfflineTtsVitsModelConfig(
                model = File(dir, "$name/model.onnx").path,
                tokens = File(dir, "$name/tokens.txt").path,
                dataDir = File(dir, "espeak-ng-data").path,
            ),
            numThreads = 2,
        )))
        engines.values.forEach { it.release() }
        engines.clear()
        engines[voice] = tts
        return tts
    }

    private fun speakNow(job: Job) {
        val tts = engine(job.voice)
        val rate = tts.sampleRate()
        val l = line?.takeIf { it.format.sampleRate.toInt() == rate } ?: run {
            line?.close()
            val format = AudioFormat(rate.toFloat(), 16, 1, true, false)
            AudioSystem.getSourceDataLine(format).also { it.open(format); it.start(); line = it }
        }
        tts.generateWithCallback(job.text, sid = 0, speed = job.rate) { chunk ->
            if (job.generation != generation) return@generateWithCallback 0
            val pcm = ByteArray(chunk.size * 2)
            for (i in chunk.indices) {
                val v = (chunk[i].coerceIn(-1f, 1f) * 32767).toInt()
                pcm[2 * i] = v.toByte()
                pcm[2 * i + 1] = (v shr 8).toByte()
            }
            l.write(pcm, 0, pcm.size)
            if (job.generation != generation) 0 else 1
        }
        l.drain()
    }

    companion object {
        @Volatile private var loaded = false

        fun loadLibraries(dir: File) {
            if (loaded) return
            synchronized(this) {
                if (!loaded) {
                    // ONNX Runtime first, so the JNI library finds it already loaded.
                    System.load(File(dir, "engine/libonnxruntime.dylib").absolutePath)
                    System.load(File(dir, "engine/libsherpa-onnx-jni.dylib").absolutePath)
                    loaded = true
                }
            }
        }
    }
}
