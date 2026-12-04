package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

// The composer's inline voice panel (views.md "Composer", "Voice"): one recording that is a voice
// note and a live transcript at once, with Send voice and Send text.

/** A container the recorder can write a voice note in (chat-networks.md "Sending media"). */
enum class VoiceFormat(val mime: String, val fileName: String) {
    OggOpus("audio/ogg; codecs=opus", "Voice message.ogg"),
    Mp4Aac("audio/mp4", "Voice message.m4a"),
}

/** Whether a recording can go out as a voice note in this chat, and in which format, or why not. */
sealed class VoiceSendability {
    data class Yes(val format: VoiceFormat) : VoiceSendability()
    data class No(val reason: String) : VoiceSendability()
}

/** Ogg Opus where the chat's voice kind takes it, else AAC in MP4, else the reason it can't be sent. */
fun voiceSendability(media: MediaFeatures?): VoiceSendability {
    val kind = media?.kinds?.get("voice") ?: return VoiceSendability.No("This chat doesn't take voice messages")
    if (kind.takes("audio/ogg")) return VoiceSendability.Yes(VoiceFormat.OggOpus)
    if (kind.takes("audio/mp4")) return VoiceSendability.Yes(VoiceFormat.Mp4Aac)
    val only = kind.mimeTypes.keys.sorted().joinToString(", ")
    return VoiceSendability.No(if (only.isBlank()) "This chat doesn't take voice messages" else "This chat takes voice messages only as $only")
}

/** The longest recording: the voice kind's limit, else 30 minutes. */
fun voiceMaxDurationMs(media: MediaFeatures?): Long =
    media?.kinds?.get("voice")?.maxDurationS?.takeIf { it > 0 }?.let { it * 1000 } ?: (30 * 60_000L)

/** PCM helpers shared by the platform recorders; pure so they are tested in common code. */
object VoicePcm {
    const val CAPTURE_RATE = 48_000
    const val SPEECH_RATE = 16_000

    /**
     * 48 kHz PCM16 to 16 kHz floats in [-1, 1] for Whisper: each output sample is the mean of three
     * input samples, a box filter that keeps speech and drops what 16 kHz can't hold. [carry] holds
     * the 0–2 samples left over from the previous call so frames of any size join up exactly.
     */
    fun downsample(pcm: ShortArray, count: Int, carry: ShortArray = ShortArray(0)): Pair<FloatArray, ShortArray> {
        val total = carry.size + count
        val outN = total / 3
        val out = FloatArray(outN)
        fun at(i: Int): Int = if (i < carry.size) carry[i].toInt() else pcm[i - carry.size].toInt()
        for (o in 0 until outN) {
            val i = o * 3
            out[o] = (at(i) + at(i + 1) + at(i + 2)) / (3f * 32768f)
        }
        val rest = ShortArray(total - outN * 3) { at(outN * 3 + it).toShort() }
        return out to rest
    }

    /** The peak of a frame, 0–100, for the level display. */
    fun level(pcm: ShortArray, count: Int): Int {
        var peak = 0
        for (i in 0 until count) {
            val v = pcm[i].toInt()
            val a = if (v < 0) -v else v
            if (a > peak) peak = a
        }
        return (peak * 100 / 32767).coerceIn(0, 100)
    }

    /** About [bars] bars, 0–1024, as MSC1767 expects: the peaks of equal slices, scaled to the loudest. */
    fun waveform(levels: List<Int>, bars: Int = 60): List<Int> {
        if (levels.isEmpty()) return emptyList()
        val step = maxOf(1, (levels.size + bars - 1) / bars)
        val peaks = levels.chunked(step).map { it.max() }
        val top = maxOf(1, peaks.max())
        return peaks.take(bars).map { it * 1024 / top }
    }

    /** The presentation time of the sample after [samples] captured samples; pauses add nothing. */
    fun presentationUs(samples: Long, rate: Int = CAPTURE_RATE): Long = samples * 1_000_000L / rate
}

/**
 * The 16 kHz speech audio of one recording, for live transcription. Samples before the settled
 * point are dropped, so a long recording keeps only its tail in memory.
 */
class SpeechBuffer {
    private var data = FloatArray(SpeechWindow.TAIL_SAMPLES)
    private var start = 0L
    private var length = 0

    /** Samples appended so far, counting the dropped ones. */
    val size: Long get() = start + length

    fun append(samples: FloatArray) {
        if (samples.isEmpty()) return
        if (length + samples.size > data.size) data = data.copyOf(maxOf(data.size * 2, length + samples.size))
        samples.copyInto(data, length)
        length += samples.size
    }

    /** Samples from [from] (absolute) to the end. */
    fun from(from: Long): FloatArray {
        val off = (from - start).coerceIn(0L, length.toLong()).toInt()
        return data.copyOfRange(off, length)
    }

    /** Forgets every sample before [index] (absolute). */
    fun dropBefore(index: Long) {
        val n = (index - start).coerceIn(0L, length.toLong()).toInt()
        if (n == 0) return
        data.copyInto(data, 0, n, length)
        length -= n
        start += n
    }

    fun clear() {
        start = 0
        length = 0
    }
}

/**
 * Which audio a live pass transcribes (apps.md "Transcription"): the tail since the settled point,
 * at most [TAIL_SAMPLES]. A tail that reaches it is settled: its text joins [settled] and a new
 * tail starts where it ended.
 */
class SpeechWindow {
    companion object {
        /** 25 seconds at 16 kHz: under Whisper's 30-second window. */
        const val TAIL_SAMPLES = 25 * VoicePcm.SPEECH_RATE
    }

    var settled = ""
        private set
    var tail = ""
        private set
    /** The first sample of the tail. */
    var tailStart = 0L
        private set

    val text: String get() = joinText(settled, tail)

    /** The samples the next pass covers, given everything recorded so far. */
    fun range(recorded: Long): LongRange = tailStart until minOf(recorded, tailStart + TAIL_SAMPLES)

    /** Records a pass over [range]; a full tail settles. */
    fun heard(range: LongRange, text: String) {
        tail = text.trim()
        if (range.last + 1 - range.first >= TAIL_SAMPLES) {
            settled = joinText(settled, tail)
            tail = ""
            tailStart = range.last + 1
        }
    }

    /** The user's edit becomes the settled text; new speech continues after [recorded]. */
    fun replace(text: String, recorded: Long) {
        settled = text.trim()
        tail = ""
        tailStart = recorded
    }
}

private fun joinText(a: String, b: String): String = when {
    a.isBlank() -> b
    b.isBlank() -> a
    else -> "$a $b"
}

/**
 * Where a voice session's transcript sits in the composer's draft (views.md "Voice"): at the
 * cursor the session started at, joined to the user's own text by a space, which is never replaced.
 * [compose] puts a transcript in, [extract] reads it back after the user edited the draft, and
 * [clear] takes out only the session's text.
 */
class DraftSplice(base: String, cursor: Int) {
    val before: String = base.substring(0, cursor.coerceIn(0, base.length))
    val after: String = base.substring(cursor.coerceIn(0, base.length))

    private fun lead(t: String) = if (t.isBlank() || before.isEmpty() || before.last().isWhitespace()) "" else " "
    private fun trail(t: String) = if (t.isBlank() || after.isEmpty() || after.first().isWhitespace()) "" else " "

    fun compose(transcript: String): String {
        val t = transcript.trim()
        return before + lead(t) + t + trail(t) + after
    }

    /** The session's text inside [draft], or null when the user's own text around it changed. */
    fun extract(draft: String): String? {
        if (draft.length < before.length + after.length || !draft.startsWith(before) || !draft.endsWith(after)) return null
        return draft.substring(before.length, draft.length - after.length).trim()
    }

    /** [draft] without the session's text: the user's own text as it was, when it is still intact. */
    fun clear(draft: String): String = if (extract(draft) != null) before + after else draft
}

/** The engine is still running an earlier pass; the next pass tries again. */
class TranscriberBusy : IllegalStateException("The speech engine is busy")

/** The live transcript's engine (apps.md "Transcription"). */
interface LiveTranscriber {
    /** Whether a speech model is installed. */
    val ready: Boolean
    /** Whether the model is being loaded into memory (talk-mode.md "Loading speech"). */
    val loading: Boolean get() = false
    /** Starts loading the model in the background, if it isn't loaded; returns at once. */
    fun warmUp() {}
    /** Waits until the model is loaded and no earlier pass holds the engine; false after [timeoutMs]. */
    suspend fun awaitLoaded(timeoutMs: Long): Boolean = true
    /** Transcribes 16 kHz mono samples. */
    suspend fun transcribe(samples: FloatArray): String
}

/** Where the voice panel is. */
enum class VoicePhase { Starting, Recording, Paused, Stopped, Sending, Closed }

/**
 * One voice panel session: the recorder, the live transcript and the controls' rules. The panel
 * composable calls [tick] about ten times a second and [transcribeIfDue] about every two seconds;
 * the platform recorder does the capture.
 *
 * [transcriber] turns 16 kHz samples into text; it is not ready without a speech model.
 */
class VoiceSession(
    private val recorder: VoiceRecorder,
    val sendability: VoiceSendability,
    private val maxDurationMs: Long,
    private val transcriber: LiveTranscriber,
    private val scope: CoroutineScope,
) {
    var phase by mutableStateOf(VoicePhase.Starting)
        private set
    var elapsedMs by mutableLongStateOf(0L)
        private set
    /** The recent levels, oldest first, for the scrolling bars. */
    var levels by mutableStateOf(List(LEVEL_BARS) { 0 })
        private set
    /** The transcript shown: the user's edit, or the live text. */
    var transcript by mutableStateOf("")
        private set
    var edited by mutableStateOf(false)
        private set
    var transcribing by mutableStateOf(false)
        private set
    /** Set once the recording reached its limit. */
    var limitReached by mutableStateOf(false)
        private set
    var error by mutableStateOf<String?>(null)
    /** Set while a transcript waits for the speech model to load (talk-mode.md "Loading speech"). */
    var waitingForModel by mutableStateOf(false)
        private set
    val hasSpeechModel: Boolean get() = transcriber.ready

    private val window = SpeechWindow()
    private var pass: Job? = null
    private var transcribedUpTo = -1L
    private var file: PickedFile? = null
    private var passFailed = false
    private var passBusy = false
    /** Bumped by an edit, so a pass that started before it is dropped. */
    private var generation = 0

    val canSendVoice: Boolean
        get() = sendability is VoiceSendability.Yes && phase in setOf(VoicePhase.Recording, VoicePhase.Paused, VoicePhase.Stopped) && elapsedMs >= MIN_VOICE_MS
    val canSendText: Boolean
        get() = phase in setOf(VoicePhase.Recording, VoicePhase.Paused, VoicePhase.Stopped) && (transcript.isNotBlank() || (phase == VoicePhase.Recording && hasSpeechModel))

    fun start() {
        // The model loads while the user speaks, if it didn't already (talk-mode.md "Loading speech").
        transcriber.warmUp()
        recorder.start((sendability as? VoiceSendability.Yes)?.format,
            onStarted = { if (phase == VoicePhase.Starting) phase = VoicePhase.Recording },
            onError = { error = it; close() })
    }

    fun tick() {
        if (phase != VoicePhase.Recording) return
        elapsedMs = recorder.elapsedMs
        levels = levels.drop(1) + recorder.level()
        // Without a speech model nothing reads the speech audio, so none is kept.
        if (!transcriber.ready) recorder.dropSpeechBefore(recorder.speechSampleCount)
        if (elapsedMs >= maxDurationMs) {
            limitReached = true
            stop()
        }
    }

    /** Starts a live pass when new speech arrived and none is running. */
    fun transcribeIfDue() {
        if (!transcriber.ready) return
        if (phase != VoicePhase.Recording || pass?.isActive == true) return
        val recorded = recorder.speechSampleCount
        if (recorded == transcribedUpTo || recorded - window.tailStart < VoicePcm.SPEECH_RATE) return
        pass = runPass(recorded)
    }

    private fun runPass(recorded: Long): Job = scope.launch {
        val range = window.range(recorded)
        if (range.isEmpty()) return@launch
        transcribing = true
        passFailed = false
        passBusy = false
        val gen = generation
        try {
            // Whisper drops input under a second, so a short last tail is padded with silence.
            val n = (range.last + 1 - range.first).toInt()
            val samples = recorder.speechSamples(range.first).copyOf(maxOf(n, VoicePcm.SPEECH_RATE))
            // Loading the model has its own, longer bound and doesn't count toward the pass's.
            if (!waitForModel()) throw IllegalStateException("The speech model didn't load")
            val started = nowMillis()
            // A pass that never returns must not hold the panel: it fails after PASS_TIMEOUT_MS.
            val text = withTimeoutOrNull(PASS_TIMEOUT_MS) { transcriber.transcribe(samples) }
            voiceLog("voice pass samples_s=${n / VoicePcm.SPEECH_RATE} ms=${nowMillis() - started} ok=${text != null}")
            if (text == null) throw IllegalStateException("Transcription is taking too long")
            if (phase == VoicePhase.Closed || gen != generation) return@launch
            window.heard(range, text)
            recorder.dropSpeechBefore(window.tailStart)
            transcribedUpTo = range.last + 1
            transcript = window.text
            error = null
        } catch (e: Exception) {
            e.rethrowCancellation()
            passFailed = true
            passBusy = e is TranscriberBusy
            // A busy engine is not an error the user can act on; the next pass tries again.
            if (e !is TranscriberBusy) {
                voiceLog("voice pass error=${e::class.simpleName}")
                error = e.message ?: "Transcription failed"
            }
        } finally {
            transcribing = false
        }
    }

    /** Runs passes until every recorded sample is covered; used after the recording stopped. */
    private suspend fun finishTranscript() {
        pass?.join()
        if (!transcriber.ready) return
        var busyWaits = 0
        while (phase != VoicePhase.Closed) {
            val recorded = recorder.speechSampleCount
            if (recorded <= transcribedUpTo || recorded <= window.tailStart) break
            val before = transcribedUpTo
            val job = runPass(recorded)
            pass = job
            job.join()
            // An earlier pass still holds the engine: wait for it, then go on with this audio. A few
            // times at most, so an engine that never frees up can't keep this going.
            if (passBusy) {
                if (++busyWaits > 3 || !waitForModel()) break
                continue
            }
            // Stop on a failure, and on a pass that covered nothing new, so this never loops.
            if (passFailed || transcribedUpTo == before) break
        }
    }

    fun pause() {
        if (phase != VoicePhase.Recording) return
        recorder.pause()
        phase = VoicePhase.Paused
        elapsedMs = recorder.elapsedMs
        scope.launch { finishTranscript() }
    }

    fun resume() {
        if (phase != VoicePhase.Paused || limitReached) return
        recorder.resume()
        phase = VoicePhase.Recording
    }

    /** Ends the recording; the panel stays open with the voice note and transcript. */
    fun stop() {
        if (phase != VoicePhase.Recording && phase != VoicePhase.Paused) return
        elapsedMs = recorder.elapsedMs
        file = recorder.stop()
        phase = VoicePhase.Stopped
        scope.launch { finishTranscript() }
    }

    /**
     * The user changed the session's text (in the panel or the composer): it becomes the settled
     * transcript and new speech continues after it.
     */
    fun edit(text: String) {
        if (phase == VoicePhase.Closed || phase == VoicePhase.Sending || text == transcript) return
        transcript = text
        edited = true
        generation++
        window.replace(text, recorder.speechSampleCount)
        recorder.dropSpeechBefore(window.tailStart)
        transcribedUpTo = recorder.speechSampleCount
    }

    /** Clear asks first when there is more than 10 seconds of audio or an edited transcript. */
    val clearNeedsConfirmation: Boolean get() = elapsedMs > 10_000 || edited

    /** Discards the audio and the transcript and closes the panel. */
    fun clear() {
        error = null
        close()
    }

    /** Stops if needed and hands over the voice note; null when it was too short or failed. */
    suspend fun takeVoice(): PickedFile? {
        if (!canSendVoice) return null
        if (phase == VoicePhase.Recording || phase == VoicePhase.Paused) stop()
        val f = file ?: return null
        phase = VoicePhase.Sending
        return f
    }

    /** Stops if needed and finishes the transcript; the panel is then sending or inserting it. */
    suspend fun finish(keepTranscribing: Boolean = false): String {
        if (phase == VoicePhase.Recording || phase == VoicePhase.Paused) {
            elapsedMs = recorder.elapsedMs
            file = recorder.stop()
            phase = VoicePhase.Stopped
        }
        if (phase != VoicePhase.Stopped) return transcript.trim()
        phase = VoicePhase.Sending
        awaitTranscript(FINISH_WAIT_MS, keepTranscribing)
        return transcript.trim()
    }

    /** Waits for the speech model, showing it; false when it didn't load within [LOAD_TIMEOUT_MS]. */
    private suspend fun waitForModel(): Boolean {
        if (!transcriber.ready) return true
        val shown = transcriber.loading
        if (shown) waitingForModel = true
        try {
            return transcriber.awaitLoaded(LOAD_TIMEOUT_MS)
        } finally {
            if (shown) waitingForModel = false
        }
    }

    /** Set when the last [finish] gave up waiting and returned the transcript so far. */
    var transcriptIncomplete by mutableStateOf(false)
        private set

    /**
     * Waits up to [timeoutMs] for the rest of the transcript after the model loads.
     * [keepTranscribing] lets Talk reuse the in-flight pass if the user retries.
     */
    suspend fun awaitTranscript(timeoutMs: Long, keepTranscribing: Boolean = false): Boolean {
        // The current pass already waits for its model. Avoid joining that same native pass
        // outside the final-transcript timeout once the model is ready.
        if ((pass?.isActive != true || transcriber.loading) && !waitForModel()) {
            transcriptIncomplete = transcriber.ready && recorder.speechSampleCount > maxOf(0L, transcribedUpTo)
            voiceLog("voice finish model_loaded=false")
            return false
        }
        val started = nowMillis()
        val done = withTimeoutOrNull(timeoutMs) { finishTranscript(); true } == true
        if (!done && !keepTranscribing) pass?.cancel()
        transcriptIncomplete = transcriber.ready && recorder.speechSampleCount > maxOf(0L, transcribedUpTo)
        voiceLog("voice finish ms=${nowMillis() - started} complete=${!transcriptIncomplete}")
        return !transcriptIncomplete
    }

    /** [finish], for a composer without a draft of its own: the text to send, or null when empty. */
    suspend fun takeText(): String? {
        if (!canSendText) return null
        return finish().takeIf { it.isNotEmpty() }
    }

    /** The voice note once the recording stopped, for Talk mode's send after [finish]. */
    val recordedFile: PickedFile? get() = file

    /** A send was refused: the panel stays open, stopped, with the same audio and text. */
    fun sendFailed(message: String?) {
        if (phase == VoicePhase.Sending) phase = VoicePhase.Stopped
        error = message
    }

    /** Pauses on leaving the app (views.md "Voice"). */
    fun onBackground() = pause()

    /** Closes the panel and deletes the audio. */
    fun close() {
        if (phase == VoicePhase.Closed) return
        phase = VoicePhase.Closed
        pass?.cancel()
        recorder.cancel()
        file?.let { recorder.discard(it) }
        file = null
    }

    companion object {
        const val LEVEL_BARS = 48
        const val MIN_VOICE_MS = 500L
        /** How long a release waits for the final transcript before sending what it has. */
        const val FINISH_WAIT_MS = 4_000L
        /** The longest one transcription pass may take, after the model is loaded. */
        const val PASS_TIMEOUT_MS = 30_000L
        /** The longest the speech model may take to load. */
        const val LOAD_TIMEOUT_MS = 60_000L
    }
}
