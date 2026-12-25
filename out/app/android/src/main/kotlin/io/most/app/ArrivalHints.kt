package io.most.app

/**
 * Quick Share notifications waiting for the next scan. The core keeps them once a scan hands them
 * over; a scan that fails first gives them back, so the files it names keep their sender.
 */
internal class ArrivalHints<T> {
    private companion object {
        const val MAX = 200
    }

    private val waiting = ArrayDeque<T>()

    @Synchronized
    fun add(hint: T) {
        waiting.addLast(hint)
        trim()
    }

    /** Hands every waiting hint to [send]; they wait again when it throws. */
    fun <R> handOver(send: (List<T>) -> R): R {
        val taken = synchronized(this) { waiting.toList().also { waiting.clear() } }
        try {
            return send(taken)
        } catch (e: Throwable) {
            synchronized(this) {
                waiting.addAll(0, taken)
                trim()
            }
            throw e
        }
    }

    /** The newest stay: only a core that never answers lets this many gather. */
    private fun trim() {
        while (waiting.size > MAX) waiting.removeFirst()
    }
}
