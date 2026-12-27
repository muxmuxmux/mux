package io.most.app

/**
 * One pass at a time. An ask while a pass reads is remembered, and the end of that pass reports it;
 * a pass that is only queued will see the newest state anyway.
 */
internal class PassRequests {
    private var queued = false
    private var reading = false
    private var askedAgain = false

    /** Whether to start a pass now. */
    @Synchronized
    fun ask(): Boolean {
        if (reading) askedAgain = true
        if (queued) return false
        queued = true
        return true
    }

    /** The queued pass starts reading. */
    @Synchronized
    fun begin() { reading = true }

    /** The pass ended; true when another was asked for while it read. */
    @Synchronized
    fun end(): Boolean {
        val again = askedAgain
        queued = false
        reading = false
        askedAgain = false
        return again
    }
}
