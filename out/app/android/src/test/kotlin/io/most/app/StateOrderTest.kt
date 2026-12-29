package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Test

class StateOrderTest {
    @Test fun aReadIsAppliedWhenNoEventCame() {
        val order = StateOrder()
        var running = false
        order.event { running = false }
        assertEquals(true, order.read({ true }, { running = it }))
        assertEquals(true, running)
    }

    @Test fun anEventDuringTheReadWins() {
        val order = StateOrder()
        var running = false
        // The core answered "running", then stopped and said so before the answer was applied.
        val answer = order.read({ true.also { order.event { running = false } } }, { running = it })
        assertEquals(true, answer)
        assertEquals(false, running)
        // The next read, with no event under way, applies again.
        order.read({ true }, { running = it })
        assertEquals(true, running)
    }
}
