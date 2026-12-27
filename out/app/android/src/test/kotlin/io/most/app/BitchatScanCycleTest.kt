package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Test

class BitchatScanCycleTest {
    @Test
    fun healthyBackgroundWindowsAndContinuousForegroundKeepTheirCadence() {
        val radio = Radio()
        radio.cycle.update(running = true, visible = false)
        radio.advance(4_999)
        assertEquals(0, radio.stops)
        radio.advance(1)
        assertEquals(1, radio.stops)
        radio.advance(9_999)
        assertEquals(listOf(false), radio.attempts)
        radio.advance(1)
        assertEquals(listOf(false, false), radio.attempts)

        radio.cycle.update(running = true, visible = true)
        radio.advance(60_000)
        assertEquals(listOf(false, false, true), radio.attempts)
        assertEquals(2, radio.stops)
    }

    @Test
    fun asyncFailureReplacesTheDutyTimerAndRetuningKeepsTheRetry() {
        val radio = Radio()
        radio.cycle.update(running = true, visible = false)
        radio.advance(200)
        radio.cycle.failed()
        radio.cycle.failed()
        radio.advance(5_000)
        radio.cycle.update(running = true, visible = true)
        radio.advance(54_999)
        assertEquals(listOf(false), radio.attempts)
        assertEquals(1, radio.stops)
        radio.advance(1)
        assertEquals(listOf(false, true), radio.attempts)
    }

    @Test
    fun failedStartsRetryInForegroundAndStoppingCancelsPendingWork() {
        val radio = Radio()
        radio.startSucceeds = false
        radio.cycle.update(running = true, visible = true)
        radio.advance(59_999)
        assertEquals(listOf(true), radio.attempts)
        radio.advance(1)
        assertEquals(listOf(true, true), radio.attempts)

        radio.cycle.update(running = false, visible = false)
        radio.advance(120_000)
        assertEquals(listOf(true, true), radio.attempts)
        assertEquals(0, radio.stops)

        radio.startSucceeds = true
        radio.cycle.update(running = true, visible = true)
        radio.cycle.update(running = false, visible = false)
        assertEquals(listOf(true, true, true), radio.attempts)
        assertEquals(1, radio.stops)
    }

    private class Radio {
        val attempts = mutableListOf<Boolean>()
        var stops = 0
        var startSucceeds = true
        private var now = 0L
        private var timer: Pair<Runnable, Long>? = null
        val cycle = BitchatScanCycle(
            schedule = { task, delay ->
                check(timer == null)
                timer = task to now + delay
            },
            cancel = { task -> if (timer?.first === task) timer = null },
            startScan = { visible ->
                attempts += visible
                startSucceeds
            },
            stopScan = { stops++ },
        )

        fun advance(delta: Long) {
            val target = now + delta
            while (true) {
                val (task, due) = timer ?: break
                if (due > target) break
                now = due
                timer = null
                task.run()
            }
            now = target
        }
    }
}
