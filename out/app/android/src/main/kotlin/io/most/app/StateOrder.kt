package io.most.app

/**
 * Orders a state read from the core against the core's state events. An event that arrives while a
 * read is under way is at least as new as the answer, so the answer is dropped rather than applied
 * over it.
 */
internal class StateOrder {
    private var events = 0L

    /** Applies an event's state. */
    @Synchronized
    fun event(apply: () -> Unit) {
        events++
        apply()
    }

    /** Reads a state, without holding up events, and applies it unless an event overtook the read. */
    fun <T> read(read: () -> T, apply: (T) -> Unit): T {
        val before = synchronized(this) { events }
        val state = read()
        synchronized(this) { if (events == before) apply(state) }
        return state
    }
}
