package io.most.app

/** The alarm receiver and service lifecycle callbacks share Android's main thread. */
internal class TimerAlarmHandoff {
    var serviceReady = false

    fun deliver(startService: () -> Unit, enqueueTimer: () -> Unit) {
        try {
            if (!serviceReady) startService()
        } finally {
            enqueueTimer()
        }
    }
}
