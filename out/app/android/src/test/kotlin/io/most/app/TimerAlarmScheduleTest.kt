package io.most.app

import java.util.Collections
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.locks.LockSupport
import kotlin.concurrent.thread
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class TimerAlarmScheduleTest {
    @Test
    fun concurrentPlatformWritesAndTheirCachedStateStayInOrder() {
        val state = TimerAlarmSchedule()
        val writes = Collections.synchronizedList(mutableListOf<Pair<Long, Boolean>>())
        val firstEntered = CountDownLatch(1)
        val secondStarted = CountDownLatch(1)
        val finishFirst = CountDownLatch(1)
        val first = thread {
            state.schedule(100, true) { due, exact ->
                firstEntered.countDown()
                if (!finishFirst.await(5, TimeUnit.SECONDS)) return@schedule false
                writes.add(due to exact)
                true
            }
        }
        val second = thread(start = false) {
            secondStarted.countDown()
            state.schedule(200, true) { due, exact -> writes.add(due to exact) }
        }
        try {
            assertTrue(firstEntered.await(5, TimeUnit.SECONDS))
            second.start()
            assertTrue(secondStarted.await(5, TimeUnit.SECONDS))
            val deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(5)
            while (second.isAlive && second.state != Thread.State.BLOCKED && System.nanoTime() < deadline) {
                LockSupport.parkNanos(1_000_000)
            }
            assertEquals(Thread.State.BLOCKED, second.state)
        } finally {
            finishFirst.countDown()
            first.join(5_000)
            second.join(5_000)
        }
        assertFalse(first.isAlive)
        assertFalse(second.isAlive)
        state.schedule(200, true) { _, _ -> error("already applied") }
        assertEquals(listOf(100L to true, 200L to true), writes)
    }

    @Test
    fun duplicateCancelsAreSkippedAndFailedOperationsCanRetry() {
        val state = TimerAlarmSchedule()
        val writes = mutableListOf<Pair<Long, Boolean>>()
        val apply = { due: Long, exact: Boolean -> writes.add(due to exact) }
        state.schedule(100, true) { _, _ -> false }
        state.schedule(100, true, apply)
        state.schedule(100, true, apply)
        state.schedule(100, false, apply)
        state.invalidate()
        state.schedule(100, false, apply)
        assertThrows(IllegalStateException::class.java) {
            state.schedule(0, true) { _, _ -> error("cancel failed") }
        }
        state.schedule(0, true, apply)
        state.schedule(0, true, apply)
        assertEquals(listOf(100L to true, 100L to false, 100L to false, 0L to true), writes)
    }

    @Test
    fun handoffRetryKeepsAnEarlierFutureAlarm() {
        val state = TimerAlarmSchedule()
        val writes = mutableListOf<Pair<Long, Boolean>>()
        val apply = { due: Long, exact: Boolean -> writes.add(due to exact) }
        state.schedule(2_000, true, apply)
        state.retryHandoff(1_000, apply)
        state.retryHandoff(2_000, apply)
        assertEquals(listOf(2_000L to true, 62_000L to false), writes)
    }

    @Test
    fun coldTickLeavesTheExpiredWakeForTheJobAndKeepsAFreshAlarm() {
        val state = TimerAlarmSchedule()
        val writes = mutableListOf<Pair<Long, Boolean>>()
        val apply = { due: Long, exact: Boolean -> writes.add(due to exact) }
        val reread = { error("no event came during the pass") }
        state.schedule(100, true, apply)
        state.invalidate()
        assertFalse(state.completeTick(state.beginPass(100), true, 100, true, 100, reread, apply))
        // Core can publish its next alarm before Android sees the earlier cold tick result.
        state.onEvent(200, true, apply)
        assertFalse(state.completeTick(state.beginPass(110), true, 100, true, 110, reread, apply))
        assertTrue(state.completeTick(state.beginPass(120), false, 200, true, 120, reread, apply))
        assertEquals(listOf(100L to true, 200L to true), writes)
    }

    @Test
    fun anEventDuringAPassIsNotReplacedByThePassesOlderAnswer() {
        val state = TimerAlarmSchedule()
        val writes = mutableListOf<Pair<Long, Boolean>>()
        val apply = { due: Long, exact: Boolean -> writes.add(due to exact) }
        val pass = state.beginPass(100)
        // The pass answers with 900; a reminder for 300 is saved before the answer is applied.
        state.onEvent(300, true, apply)
        assertTrue(state.completeTick(pass, false, 900, true, 100, { 300L to true }, apply))
        assertEquals(listOf(300L to true), writes)
    }

    @Test
    fun aReadIsRepeatedWhenAnEventOvertakesIt() {
        val state = TimerAlarmSchedule()
        val writes = mutableListOf<Pair<Long, Boolean>>()
        val apply = { due: Long, exact: Boolean -> writes.add(due to exact) }
        var reads = 0
        state.follow({
            if (++reads == 1) {
                state.onEvent(300, true, apply)
                900L to true
            } else {
                300L to true
            }
        }, apply)
        assertEquals(2, reads)
        assertEquals(listOf(300L to true), writes)
    }

    @Test
    fun aWakeItsPassLeftOverdueIsTriedAMinuteLaterRatherThanAtOnce() {
        val state = TimerAlarmSchedule()
        val writes = mutableListOf<Pair<Long, Boolean>>()
        val apply = { due: Long, exact: Boolean -> writes.add(due to exact) }
        val reread = { error("no event came during the pass") }
        assertTrue(state.completeTick(state.beginPass(950), false, 900, true, 1_000, reread, apply))
        // The core announces the same stuck wake again: the alarm stays where it is.
        state.onEvent(900, true, apply)
        assertEquals(listOf(61_000L to true), writes)
        // Other work keeps its own time, and the next pass clears what it finished.
        state.onEvent(5_000, true, apply)
        state.invalidate()
        assertTrue(state.completeTick(state.beginPass(61_000), false, 70_000, true, 61_000, reread, apply))
        assertEquals(listOf(61_000L to true, 5_000L to true, 70_000L to true), writes)
    }

    @Test
    fun aWakeThatCameDueDuringThePassKeepsItsTime() {
        val state = TimerAlarmSchedule()
        val writes = mutableListOf<Pair<Long, Boolean>>()
        val apply = { due: Long, exact: Boolean -> writes.add(due to exact) }
        assertTrue(state.completeTick(state.beginPass(950), false, 980, true, 1_000, { error("no event") }, apply))
        assertEquals(listOf(980L to true), writes)
    }
}
