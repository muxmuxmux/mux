package io.most.app

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import android.provider.CallLog
import android.util.Log
import androidx.core.content.ContextCompat
import io.most.shared.AndroidSpeechEngine
import io.most.shared.LiveTranscriptUi
import io.most.shared.LiveTranscriptWindowSeconds
import io.most.shared.SpeechModels
import io.most.shared.captionLine
import io.most.shared.rms
import io.most.shared.savedCallTranscript
import io.most.shared.silenceRms
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * Live captions of a cellular call (phone.md "Live transcription"): only after the user taps
 * Transcribe, from the microphone only, transcribed on the phone with whisper.cpp in short windows.
 * Nothing is recorded to storage; when the call ends the captions are saved with its call item.
 */
object LiveCallTranscriber {
    private const val TAG = "most"
    private const val RATE = 16_000

    private val _ui = MutableStateFlow(LiveTranscriptUi())
    val ui: StateFlow<LiveTranscriptUi> = _ui
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var job: Job? = null
    private var engine: AndroidSpeechEngine? = null
    private var callNumber = ""
    private var callStartedAt = 0L
    private var language = ""

    private fun model(context: Context): String? {
        val installed = engine(context).installedModels()
        // The smaller model keeps up with live audio; Small only when it is the one installed.
        return SpeechModels.Base.id.takeIf { it in installed } ?: installed.firstOrNull()
    }

    private fun engine(context: Context) = engine ?: AndroidSpeechEngine(context.applicationContext).also { engine = it }

    /** Refreshes whether Transcribe can start, at the start of each call. Transcription is off. */
    fun prepare(context: Context) {
        if (job?.isActive == true) return
        _ui.value = LiveTranscriptUi(available = model(context) != null)
    }

    fun hasMicrophone(context: Context) =
        ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED

    /** The user's Transcribe tap for the call with [number], which began at [startedAt]. */
    @SuppressLint("MissingPermission")
    fun start(context: Context, number: String, startedAt: Long) {
        if (job?.isActive == true) return
        val modelId = model(context) ?: run { _ui.value = LiveTranscriptUi(available = false); return }
        if (!hasMicrophone(context)) {
            _ui.value = _ui.value.copy(error = "mux needs the microphone permission to transcribe.")
            return
        }
        if (callNumber != number || callStartedAt != startedAt) {
            callNumber = number
            callStartedAt = startedAt
            language = ""
            _ui.value = LiveTranscriptUi(available = true, on = true)
        } else {
            _ui.value = _ui.value.copy(on = true, error = null)
        }
        val app = context.applicationContext
        job = scope.launch {
            val record = openRecorder() ?: run {
                _ui.value = _ui.value.copy(on = false, error = "The microphone is not available during this call.")
                return@launch
            }
            val window = FloatArray(RATE * LiveTranscriptWindowSeconds)
            val buf = ShortArray(RATE / 10)
            try {
                record.startRecording()
                while (isActive) {
                    var filled = 0
                    while (isActive && filled < window.size) {
                        val n = record.read(buf, 0, minOf(buf.size, window.size - filled))
                        if (n <= 0) break
                        for (i in 0 until n) window[filled + i] = buf[i] / 32768f
                        filled += n
                    }
                    if (!isActive || filled == 0) break
                    val samples = window.copyOf(filled)
                    if (rms(samples) < silenceRms) continue
                    val t = runCatching { engine(app).transcribeSamples(samples, modelId, language.ifBlank { "auto" }) }
                        .onFailure { Log.w(TAG, "Live transcription failed: ${it.javaClass.simpleName}") }
                        .getOrNull() ?: continue
                    if (language.isBlank() && t.lang.isNotBlank()) language = t.lang
                    captionLine(t.text)?.let { line -> _ui.value = _ui.value.copy(lines = _ui.value.lines + line) }
                }
            } finally {
                runCatching { record.stop() }
                record.release()
            }
        }
    }

    /** Opens the microphone: the voice-recognition source first, then the plain microphone. */
    @SuppressLint("MissingPermission")
    private fun openRecorder(): AudioRecord? {
        val min = AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
        for (source in listOf(MediaRecorder.AudioSource.VOICE_RECOGNITION, MediaRecorder.AudioSource.MIC,
            MediaRecorder.AudioSource.VOICE_COMMUNICATION)) {
            val r = runCatching {
                AudioRecord(source, RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT, maxOf(min, RATE * 2))
            }.getOrNull() ?: continue
            if (r.state == AudioRecord.STATE_INITIALIZED) return r
            r.release()
        }
        return null
    }

    /** The user's Stop tap. The captions so far stay for this call. */
    fun stop() {
        job?.cancel()
        job = null
        _ui.value = _ui.value.copy(on = false)
    }

    /** The call ended: stop and save the captions with the call's item, then forget them. */
    fun callEnded(context: Context) {
        stop()
        val text = savedCallTranscript(_ui.value.lines)
        val number = callNumber
        val startedAt = callStartedAt
        val lang = language
        _ui.value = LiveTranscriptUi()
        callNumber = ""
        callStartedAt = 0
        engine = null
        if (text == null || number.isBlank()) return
        val app = context.applicationContext
        scope.launch {
            // Android writes the call-log row shortly after the call ends.
            repeat(10) {
                delay(2_000)
                val row = callLogRow(app, number, startedAt) ?: return@repeat
                runCatching {
                    AndroidCore.callBlocking("calllog.put_transcript", buildJsonObject {
                        put("call_id", row)
                        put("lang", lang)
                        put("text", text)
                    })
                }.onFailure { Log.w(TAG, "Saving the call transcript failed: ${it.javaClass.simpleName}") }
                return@launch
            }
            Log.w(TAG, "No call-log row for the transcribed call")
        }
    }

    /** The call-log row of the call: the same number, starting within a minute of it. */
    private fun callLogRow(context: Context, number: String, startedAt: Long): Long? {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.READ_CALL_LOG) != PackageManager.PERMISSION_GRANTED) return null
        val digits = number.filter(Char::isDigit).takeLast(9)
        return runCatching {
            context.contentResolver.query(
                CallLog.Calls.CONTENT_URI, arrayOf(CallLog.Calls._ID, CallLog.Calls.NUMBER),
                "${CallLog.Calls.DATE} >= ? AND ${CallLog.Calls.DATE} <= ?",
                arrayOf((startedAt - 60_000).toString(), (startedAt + 60_000).toString()),
                "${CallLog.Calls.DATE} DESC",
            )?.use { c ->
                while (c.moveToNext()) {
                    if (c.getString(1).orEmpty().filter(Char::isDigit).endsWith(digits)) return@use c.getLong(0)
                }
                null
            }
        }.getOrNull()
    }
}
