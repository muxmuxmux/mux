package io.most.app

/** Keeps the cached alarm aligned with the completed platform operation. */
internal class TimerAlarmSchedule {
    private var armed: Pair<Long, Boolean>? = null

    @Synchronized
    fun schedule(dueTs: Long, exact: Boolean, apply: (Long, Boolean) -> Boolean) {
        val next = dueTs to exact
        if (armed == next) return
        armed = null
        if (apply(dueTs, exact)) armed = next
    }

    @Synchronized
    fun invalidate() { armed = null }

    fun completeTick(startupPending: Boolean, dueTs: Long, exact: Boolean, apply: (Long, Boolean) -> Boolean): Boolean {
        if (startupPending) return false
        schedule(dueTs, exact, apply)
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
