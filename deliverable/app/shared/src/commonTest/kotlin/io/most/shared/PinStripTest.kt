package io.most.shared

import androidx.compose.ui.unit.dp
import kotlin.test.Test
import kotlin.test.assertEquals

/** The pin strip (views.md "Pinning"). */
class PinStripTest {
    @Test
    fun theFirstPinLinesUpWithTheHubRows() {
        // A pin is 72 dp wide with its 52 dp avatar centred, so 2 dp of padding puts the avatar 12 dp
        // in, where the hub rows' avatars sit.
        assertEquals(2.dp, PinStripPadding)
    }

    @Test
    fun theNameUnderAPinIsAFirstNameOrTheTitle() {
        assertEquals("Alice", pinName(Thread("p", kind = "person", title = "Alice Example")))
        assertEquals("Climbing crew", pinName(Thread("g", kind = "group", title = "Climbing crew")))
        assertEquals("Unknown", pinName(Thread("p", kind = "person")))
        assertEquals("Unnamed chat", pinName(Thread("s")))
    }
}
