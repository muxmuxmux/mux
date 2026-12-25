package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class EmailHtmlDesktopTest {
    @Test
    fun theWebViewIsPolledSlowlyOnlyWhileItsWindowIsOutOfSight() {
        assertEquals(16L, emailPollDelayMs(live = true, settled = true, onScreen = true))
        assertEquals(50L, emailPollDelayMs(live = false, settled = true, onScreen = true))
        assertEquals(20L, emailPollDelayMs(live = false, settled = false, onScreen = true))
        for (live in listOf(true, false)) for (settled in listOf(true, false)) {
            assertEquals(500L, emailPollDelayMs(live, settled, onScreen = false))
        }
    }
}
