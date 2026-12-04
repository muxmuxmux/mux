package io.most.shared

import kotlin.math.abs
import kotlin.math.sqrt

/** A measured speech interval from one clip. Positions refer to the decoded audio. */
internal data class VoiceReferencePiece(val clip: Int, val start: Int, val samples: FloatArray)
internal data class PackedVoiceReference(val samples: FloatArray, val speechSamples: Int, val clips: Int)

/** Reject digital silence, DC offset and fragments too quiet to boost into a useful reference. */
internal fun audibleVoice(samples: FloatArray): Boolean {
    if (samples.isEmpty() || samples.any { !it.isFinite() }) return false
    val mean = samples.average()
    val variance = samples.sumOf { val ac = it - mean; ac * ac } / samples.size
    return variance >= 0.003 * 0.003
}

/** Fits ranked speech within the sample budget, then restores source order for conditioning. */
internal fun packVoiceReference(
    ranked: List<VoiceReferencePiece>,
    maxSpeechSamples: Int,
    gapSamples: Int,
): PackedVoiceReference {
    var remaining = maxSpeechSamples
    val selected = ArrayList<VoiceReferencePiece>()
    for (piece in ranked) {
        if (remaining == 0) break
        val count = minOf(remaining, piece.samples.size)
        if (count == 0) continue
        selected += if (count == piece.samples.size) piece else piece.copy(samples = piece.samples.copyOf(count))
        remaining -= count
    }
    selected.sortWith(compareBy({ it.clip }, { it.start }))
    val speech = maxSpeechSamples - remaining
    if (speech == 0) return PackedVoiceReference(FloatArray(0), 0, 0)

    fun adjacent(left: VoiceReferencePiece, right: VoiceReferencePiece) =
        left.clip == right.clip && left.start + left.samples.size == right.start

    val gaps = selected.zipWithNext().count { (left, right) -> !adjacent(left, right) }
    val out = FloatArray(speech + gaps * gapSamples)
    var sum = 0.0
    var squares = 0.0
    var low = Float.POSITIVE_INFINITY
    var high = Float.NEGATIVE_INFINITY
    for (piece in selected) {
        for (sample in piece.samples) {
            sum += sample
            squares += sample.toDouble() * sample
            low = minOf(low, sample)
            high = maxOf(high, sample)
        }
    }
    val mean = sum / speech
    val rms = sqrt((squares / speech - mean * mean).coerceAtLeast(0.0))
    val peak = maxOf(abs(low - mean), abs(high - mean))
    val gain = minOf(0.1 / rms, 0.95 / peak, 8.0)
    var offset = 0
    for ((index, piece) in selected.withIndex()) {
        if (index > 0 && !adjacent(selected[index - 1], piece)) offset += gapSamples
        for (value in piece.samples) out[offset++] = ((value - mean) * gain).toFloat()
    }
    return PackedVoiceReference(out, speech, selected.map { it.clip }.distinct().size)
}
