package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class TimerAlarmHandoffTest {
    @Test
    fun everyAlarmHandsOffDueWorkButOnlyStartsAnUnreadyService() {
        val handoff = TimerAlarmHandoff()
        var starts = 0
        var timers = 0
        fun alarm() = handoff.deliver({ starts++ }, { timers++ })

        alarm()
        handoff.serviceReady = true
        repeat(5) { alarm() }
        assertEquals(1, starts)
        assertEquals(6, timers)

        handoff.serviceReady = false
        alarm()
        assertEquals(2, starts)
        assertEquals(7, timers)
    }

    @Test
    fun aRefusedServiceStartStillHandsOffDueWork() {
        val handoff = TimerAlarmHandoff()
        var timers = 0
        assertThrows(IllegalStateException::class.java) {
            handoff.deliver({ error("Fixture service start refused") }, { timers++ })
        }
        assertEquals(1, timers)
    }
}
