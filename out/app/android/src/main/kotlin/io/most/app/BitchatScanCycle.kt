package io.most.app

/** Owns the one scan timer on the Bitchat radio thread. */
internal class BitchatScanCycle(
    private val schedule: (Runnable, Long) -> Unit,
    private val cancel: (Runnable) -> Unit,
    private val startScan: (visible: Boolean) -> Boolean,
    private val stopScan: () -> Unit,
) {
    private companion object {
        const val SCAN_ON_MS = 5_000L
        const val SCAN_OFF_MS = 10_000L
        const val RETRY_MS = 60_000L
    }

    private var running = false
    private var visible = false
    private var scanning = false
    private var retrying = false

    private val tick = object : Runnable {
        override fun run() {
            if (!running) return
            retrying = false
            if (scanning) {
                endScan()
                schedule(this, SCAN_OFF_MS)
            } else {
                beginScan()
            }
        }
    }

    fun update(running: Boolean, visible: Boolean) {
        if (this.running == running && (!running || this.visible == visible)) return
        this.running = running
        this.visible = visible
        if (running && retrying) return
        cancel(tick)
        retrying = false
        endScan()
        if (running) beginScan()
    }

    fun failed() {
        if (!scanning) return
        cancel(tick)
        endScan()
        retry()
    }

    private fun beginScan() {
        scanning = startScan(visible)
        if (!scanning) {
            retry()
        } else if (!visible) {
            schedule(tick, SCAN_ON_MS)
        }
    }

    private fun endScan() {
        if (!scanning) return
        scanning = false
        stopScan()
    }

    private fun retry() {
        retrying = true
        schedule(tick, RETRY_MS)
    }
}
