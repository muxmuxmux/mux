package io.most.shared

import androidx.compose.ui.unit.dp
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** The pin strip (views.md "Pinning"). */
class PinStripTest {
    @Test
    fun theSlotCountIsTheSameWithTheRailOpenOrClosed() {
        for (screen in listOf(320.dp, 360.dp, 393.dp, 412.dp, 480.dp, 600.dp, 840.dp)) {
            val strip = pinStripWidth(screen)
            // Rail closed: the hub has the whole screen; open: the screen less the rail. The strip is the
            // same in both, and fits in both.
            val hubClosed = screen
            val hubOpen = screen - RailWidth
            assertEquals(strip, pinStripWidth(hubOpen + RailWidth), "$screen")
            assertTrue(strip <= hubClosed && strip <= hubOpen, "$screen")
            assertEquals(pinStripSlots(strip), pinStripSlots(pinStripWidth(screen)), "$screen")
        }
    }

    @Test
    fun aPhoneFitsFourPinsAndAWiderScreenMore() {
        // 360 dp less the 56 dp rail leaves 304 dp: four 72 dp slots after the edge padding.
        assertEquals(4, pinStripSlots(pinStripWidth(360.dp)))
        assertEquals(4, pinStripSlots(pinStripWidth(412.dp)))
        assertEquals(5, pinStripSlots(pinStripWidth(480.dp)))
        assertEquals(10, pinStripSlots(pinStripWidth(840.dp)))
        // Never fewer than one.
        assertEquals(1, pinStripSlots(pinStripWidth(40.dp)))
    }

    @Test
    fun morePinsThanSlotsScrollInsteadOfWrapping() {
        val slots = pinStripSlots(pinStripWidth(360.dp))
        assertFalse(pinStripOverflows(slots, slots))
        assertTrue(pinStripOverflows(slots + 1, slots))
        assertFalse(pinStripOverflows(0, slots))
    }

    @Test
    fun theNameUnderAPinIsAFirstNameOrTheTitle() {
        assertEquals("Alice", pinName(Thread("p", kind = "person", title = "Alice Example")))
        assertEquals("Climbing crew", pinName(Thread("g", kind = "group", title = "Climbing crew")))
        assertEquals("Unknown", pinName(Thread("p", kind = "person")))
        assertEquals("Unnamed chat", pinName(Thread("s")))
    }
}
