package io.most.shared

/**
 * Recognises a deliberate shake from accelerometer magnitudes (login-and-health.md "Feedback"):
 * two firm jolts within [windowMs], then nothing again for [cooldownMs]. A single bump, walking or
 * a phone set down on a table stays below it.
 */
class ShakeDetector(
    private val thresholdG: Float = 2.7f,
    private val windowMs: Long = 1_000,
    private val minGapMs: Long = 120,
    private val cooldownMs: Long = 3_000,
) {
    private var firstJolt = -1L
    private var lastJolt = -1L
    private var lastShake = Long.MIN_VALUE / 2

    /** Feeds one sample, [g] in multiples of gravity at [timeMs]; true when it completes a shake. */
    fun sample(g: Float, timeMs: Long): Boolean {
        if (g < thresholdG) return false
        if (timeMs - lastShake < cooldownMs) return false
        if (lastJolt >= 0 && timeMs - lastJolt < minGapMs) return false // the same jolt, still above
        if (firstJolt < 0 || timeMs - firstJolt > windowMs) {
            firstJolt = timeMs
            lastJolt = timeMs
            return false
        }
        firstJolt = -1
        lastJolt = -1
        lastShake = timeMs
        return true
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
