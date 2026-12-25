package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Test

class BitchatWriteQueueTest {
    @Test fun framesGoOutOneAtATimeInOrder() {
        val link = Link()
        for (i in 1..3) link.queue.send(byteArrayOf(i.toByte()))
        assertEquals(listOf(1), link.written)
        link.queue.finished()
        link.queue.finished()
        assertEquals(listOf(1, 2, 3), link.written)
    }

    @Test fun refusedWritesShareOneRetryTimer() {
        val link = Link()
        link.accepts = false
        for (i in 1..20) link.queue.send(byteArrayOf(i.toByte()))
        assertEquals(1, link.timers.size)
        link.attempts = 0
        link.advance(1_000)
        // One attempt every 50 ms, not one chain per queued frame.
        assertEquals(20, link.attempts)
        link.accepts = true
        link.advance(50)
        assertEquals(listOf(1), link.written)
    }

    @Test fun aTimerOfAFinishedWriteDoesNotEndTheNextOne() {
        val link = Link()
        for (i in 1..3) link.queue.send(byteArrayOf(i.toByte()))
        link.advance(1_900)
        link.queue.finished()
        assertEquals(listOf(1, 2), link.written)
        // The first write's 2 seconds are over; the second write has its own.
        link.advance(200)
        assertEquals(listOf(1, 2), link.written)
        link.advance(1_800)
        assertEquals(listOf(1, 2, 3), link.written)
    }

    @Test fun aLinkThatIsNotReadyKeepsItsFramesAndStopsRetrying() {
        val link = Link()
        link.accepts = false
        link.queue.send(byteArrayOf(1))
        link.up = false
        link.advance(50)
        assertEquals(0, link.timers.size)
        link.up = true
        link.accepts = true
        link.queue.pump()
        assertEquals(listOf(1), link.written)
    }

    private class Link {
        val written = ArrayList<Int>()
        val timers = ArrayList<Pair<Long, Runnable>>()
        var attempts = 0
        var accepts = true
        var up = true
        private var now = 0L
        val queue = BitchatWriteQueue(
            schedule = { task, delay -> timers.add(now + delay to task) },
            ready = { up },
            write = { frame ->
                attempts++
                if (accepts) written.add(frame[0].toInt())
                accepts
            },
        )

        fun advance(ms: Long) {
            val end = now + ms
            while (true) {
                val next = timers.filter { it.first <= end }.minByOrNull { it.first } ?: break
                timers.remove(next)
                now = next.first
                next.second.run()
            }
            now = end
        }
    }
}
