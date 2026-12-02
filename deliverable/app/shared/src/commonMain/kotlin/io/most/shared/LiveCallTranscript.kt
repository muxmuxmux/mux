package io.most.shared

import kotlin.math.sqrt

// Live call captions (phone.md "Live transcription"): opt-in per call, from the microphone only,
// transcribed on the phone in short windows. Pure state and helpers; the platform records.

/** What the in-call screen shows about transcription. */
data class LiveTranscriptUi(
    /** Whether a speech model is installed, so Transcribe can start. */
    val available: Boolean = false,
    val on: Boolean = false,
    /** The captions so far, oldest first. */
    val lines: List<String> = emptyList(),
    /** A problem to show, such as the microphone being unavailable. */
    val error: String? = null,
)

/** Shown whenever transcription is on: Android gives apps no access to call audio. */
const val LiveTranscriptMicNote =
    "Only your voice is captured, from the microphone. The other person is transcribed only when the call is on speaker."

/** Shown when no speech model is installed. */
const val LiveTranscriptNoModel =
    "Transcribing needs a speech model. Download one in Settings › Messaging › Voice and translation."

/** The seconds of audio in each transcribed window. */
const val LiveTranscriptWindowSeconds = 6

/** Root-mean-square level of a window; below [silenceRms] the window is skipped. */
fun rms(samples: FloatArray): Float {
    if (samples.isEmpty()) return 0f
    var sum = 0.0
    for (s in samples) sum += s * s
    return sqrt(sum / samples.size).toFloat()
}

const val silenceRms = 0.004f

/** Whisper's markers for no speech, which are not captions. */
private val nonSpeech = Regex("^\\s*[\\[(]\\s*(blank_audio|silence|music|inaudible|no speech)[^\\])]*[\\])]\\s*$", RegexOption.IGNORE_CASE)

/** A window's text as a caption line, or null when it holds no speech. */
fun captionLine(text: String): String? = text.trim().takeIf { it.isNotEmpty() && !nonSpeech.matches(it) }

/** The transcript saved with the call: a heading that says what it is, then the lines. */
fun savedCallTranscript(lines: List<String>): String? =
    lines.mapNotNull(::captionLine).takeIf { it.isNotEmpty() }
        ?.joinToString("\n", prefix = "Live transcript, partial, microphone only:\n")
