package io.most.app

import java.util.ArrayDeque

/**
 * One Bitchat link's outgoing frames, on the radio thread. Android allows one GATT operation at a
 * time per link: a frame goes out once the one before it finished, or after [WRITE_TIMEOUT_MS]
 * without an answer. A frame Android refuses stays first and is tried again from one timer,
 * however many frames are queued meanwhile.
 */
internal class BitchatWriteQueue(
    private val schedule: (Runnable, Long) -> Unit,
    private val ready: () -> Boolean,
    private val write: (ByteArray) -> Boolean,
) {
    companion object {
        const val WRITE_TIMEOUT_MS = 2_000L
        const val RETRY_MS = 50L
        const val MAX_QUEUE = 256
    }

    private val frames = ArrayDeque<ByteArray>()
    private var busy = false
    private var retrying = false
    /** The write under way: a timer set for an earlier one leaves it alone. */
    private var writes = 0L

    fun send(frame: ByteArray) {
        if (frames.size >= MAX_QUEUE) frames.poll() // the mesh re-sends what matters
        frames.add(frame)
        pump()
    }

    /** Android reported the write under way as done. */
    fun finished() {
        busy = false
        pump()
    }

    /** Writes the next queued frame when the link is ready and idle. */
    fun pump() {
        if (busy || !ready()) return
        val frame = frames.poll() ?: return
        if (write(frame)) {
            busy = true
            val mine = ++writes
            schedule(Runnable { if (busy && writes == mine) finished() }, WRITE_TIMEOUT_MS)
        } else {
            frames.addFirst(frame)
            if (retrying) return
            retrying = true
            schedule(Runnable {
                retrying = false
                pump()
            }, RETRY_MS)
        }
    }
}
