package io.most.app

/** Keeps the cached alarm aligned with the completed platform operation and the core's newest wake. */
internal class TimerAlarmSchedule {
    companion object {
        /** The pause before the alarm retries a wake its pass left overdue (battery.md "Alarms on Android"). */
        const val OVERDUE_RETRY_MS = 60_000L
        private const val READS = 3
    }

    /** A pass over the core's due work: the events before it, and when it started. */
    class Pass(val events: Long, val startedAt: Long)

    private var armed: Pair<Long, Boolean>? = null
    /** The core's timers.next events so far: a time read before one of them may be the older one. */
    private var events = 0L
    /** A wake up to this time was due before the last pass and still is after it; it waits until [retryAt]. */
    private var overdue = 0L
    private var retryAt = 0L

    @Synchronized
    fun schedule(dueTs: Long, exact: Boolean, apply: (Long, Boolean) -> Boolean) {
        val next = (if (dueTs in 1..overdue) retryAt else dueTs) to exact
        if (armed == next) return
        armed = null
        if (apply(next.first, exact)) armed = next
    }

    /** A timers.next event from the core. */
    @Synchronized
    fun onEvent(dueTs: Long, exact: Boolean, apply: (Long, Boolean) -> Boolean) {
        events++
        schedule(dueTs, exact, apply)
    }

    @Synchronized
    fun beginPass(now: Long) = Pass(events, now)

    /** Applies a wake read since the count of events was [before], unless an event overtook the read. */
    @Synchronized
    private fun applyRead(before: Long, dueTs: Long, exact: Boolean, apply: (Long, Boolean) -> Boolean): Boolean {
        if (events != before) return false
        schedule(dueTs, exact, apply)
        return true
    }

    /** Reads the core's next wake and applies it, reading again when an event overtakes the read. */
    fun follow(read: () -> Pair<Long, Boolean>, apply: (Long, Boolean) -> Boolean) {
        repeat(READS) {
            val before = synchronized(this) { events }
            val (dueTs, exact) = read()
            if (applyRead(before, dueTs, exact, apply)) return
        }
    }

    @Synchronized
    fun invalidate() {
        armed = null
        overdue = 0
    }

    @Synchronized
    private fun passEnded(pass: Pass, dueTs: Long, now: Long) {
        overdue = if (dueTs in 1..pass.startedAt) pass.startedAt else 0
        retryAt = now + OVERDUE_RETRY_MS
    }

    /** Applies the wake that [pass] answered with, or [reread]s it when an event came meanwhile. */
    fun completeTick(
        pass: Pass, startupPending: Boolean, dueTs: Long, exact: Boolean, now: Long,
        reread: () -> Pair<Long, Boolean>, apply: (Long, Boolean) -> Boolean,
    ): Boolean {
        if (startupPending) return false
        passEnded(pass, dueTs, now)
        if (!applyRead(pass.events, dueTs, exact, apply)) follow(reread, apply)
        return true
    }

    @Synchronized
    fun retryHandoff(now: Long, apply: (Long, Boolean) -> Boolean) {
        val retryAt = now + 60_000
        val due = armed?.first ?: 0
        if (due > now && due <= retryAt) return
        schedule(retryAt, exact = false, apply = apply)
    }
}
