package io.most.shared

import kotlin.math.abs
import kotlin.math.sqrt

/** How firm and how many back-and-forth movements make a shake (login-and-health.md "Feedback"). */
enum class ShakeSensitivity(val key: String, val label: String, val thresholdG: Float, val reversals: Int) {
    Low("low", "Low", 3.2f, 4),
    Normal("normal", "Normal", 2.5f, 3),
    High("high", "High", 1.8f, 2);

    companion object {
        fun of(key: String?): ShakeSensitivity = entries.firstOrNull { it.key == key } ?: Normal
    }
}

/**
 * Recognises a deliberate back-and-forth shake (login-and-health.md "Feedback") from raw
 * accelerometer samples in m/s² (gravity included). A low-pass filter tracks gravity; the rest is
 * the phone's own movement. A shake is [ShakeSensitivity.reversals] changes along the physical
 * direction of the first jolt within [windowMs], each jolt at least [ShakeSensitivity.thresholdG]
 * of linear acceleration along that direction. A single jolt, a slide or a lift (one push and one
 * stop), walking (soft bumps), and movement while the phone stays lying flat do not count. After
 * a shake nothing counts for [cooldownMs].
 */
class ShakeDetector(
    var sensitivity: ShakeSensitivity = ShakeSensitivity.Normal,
    private val windowMs: Long = 1_000,
    private val minGapMs: Long = 60,
    private val maxGapMs: Long = 450,
    private val cooldownMs: Long = 3_000,
) {
    private data class Peak(val timeMs: Long, val sign: Int, val flat: Boolean)

    private val gravity = FloatArray(3)
    private val direction = FloatArray(3)
    private var lastTime = -1L
    private var started = false
    private val peaks = ArrayDeque<Peak>()
    private var lastShake = Long.MIN_VALUE / 2

    /** Feeds one raw sample (m/s², gravity included) at [timeMs]; true when it completes a shake. */
    fun sample(x: Float, y: Float, z: Float, timeMs: Long): Boolean {
        val raw = floatArrayOf(x, y, z)
        if (!started) {
            raw.copyInto(gravity)
            started = true
            lastTime = timeMs
            return false
        }
        // Gravity follows slow changes (about a 0.4 s time constant), not the jolts of a shake.
        val dt = (timeMs - lastTime).coerceIn(1, 200).toFloat()
        lastTime = timeMs
        val alpha = dt / (400f + dt)
        for (i in 0..2) gravity[i] += alpha * (raw[i] - gravity[i])
        if (timeMs - lastShake < cooldownMs) return false
        val linear = FloatArray(3) { raw[it] - gravity[it] }
        val magnitude = sqrt(linear[0] * linear[0] + linear[1] * linear[1] + linear[2] * linear[2])
        val threshold = sensitivity.thresholdG * GRAVITY
        while (peaks.isNotEmpty() && timeMs - peaks.first().timeMs > windowMs) peaks.removeFirst()
        if (magnitude < threshold || !magnitude.isFinite()) return false
        val gn = sqrt(gravity[0] * gravity[0] + gravity[1] * gravity[1] + gravity[2] * gravity[2])
        val flat = gn > 0 && abs(gravity[2]) / gn > 0.9f
        val last = peaks.lastOrNull()
        if (last == null || timeMs - last.timeMs > maxGapMs) {
            beginShake(linear, magnitude, timeMs, flat)
            return false
        }
        // Project onto the first jolt's direction, whichever way it lies across the phone.
        val along = linear[0] * direction[0] + linear[1] * direction[1] + linear[2] * direction[2]
        if (abs(along) < maxOf(threshold, MIN_DIRECTION_ALIGNMENT * magnitude)) return false
        val sign = if (along > 0) 1 else -1
        val gap = timeMs - last.timeMs
        when {
            // The same jolt, still above the threshold.
            last.sign == sign && gap < maxGapMs -> return false
            last.sign != sign && gap >= minGapMs -> peaks.addLast(Peak(timeMs, sign, flat))
            else -> beginShake(linear, magnitude, timeMs, flat)
        }
        if (peaks.size - 1 < sensitivity.reversals) return false
        // A phone that stayed lying flat throughout is being slid or bumped on a table, not shaken.
        val stayedFlat = peaks.all { it.flat }
        peaks.clear()
        if (stayedFlat) return false
        lastShake = timeMs
        return true
    }

    private fun beginShake(linear: FloatArray, magnitude: Float, timeMs: Long, flat: Boolean) {
        for (i in direction.indices) direction[i] = linear[i] / magnitude
        peaks.clear()
        peaks.addLast(Peak(timeMs, 1, flat))
    }

    private companion object {
        const val GRAVITY = 9.80665f
        const val MIN_DIRECTION_ALIGNMENT = 0.8f
    }
}

/**
 * Whether the shake listener should be registered at all (login-and-health.md "Feedback"): only
 * while the setting is on, mux's screen is resumed in front, and the phone's screen is on and
 * unlocked. Anything else keeps the accelerometer off.
 */
fun shakeShouldListen(enabled: Boolean, resumed: Boolean, interactive: Boolean, locked: Boolean): Boolean =
    enabled && resumed && interactive && !locked

/** Whether a detected shake may open the feedback sheet now. */
fun shakeMayOpen(listening: Boolean, imeVisible: Boolean, videoPlaying: Boolean, sheetOpen: Boolean): Boolean =
    listening && !imeVisible && !videoPlaying && !sheetOpen
