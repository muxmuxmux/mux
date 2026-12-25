package io.most.desktop

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MacLifecycleTest {
    @Test
    fun quittingStopsTheHostUnlessItLaunchesAtLogin() {
        assertTrue(MacLifecycle.stopsHostOnQuit(launchAtLogin = false, synthetic = false))
        assertFalse(MacLifecycle.stopsHostOnQuit(launchAtLogin = true, synthetic = false))
        // Synthetic test hosts are owned by their harness.
        assertFalse(MacLifecycle.stopsHostOnQuit(launchAtLogin = false, synthetic = true))
    }

    @Test
    fun theWindowKeepsStartingAnUnreachableHostUntilPaused() {
        assertTrue(MacLifecycle.relaunchDue(lastLaunchMs = 0, nowMs = 1_000, paused = false))
        assertFalse(MacLifecycle.relaunchDue(lastLaunchMs = 1_000, nowMs = 5_000, paused = false))
        assertTrue(MacLifecycle.relaunchDue(lastLaunchMs = 1_000, nowMs = 1_000 + MacLifecycle.RELAUNCH_INTERVAL_MS, paused = false))
        assertFalse(MacLifecycle.relaunchDue(lastLaunchMs = 0, nowMs = 1_000, paused = true))
        // The clock was set back an hour: the wait does not grow by that hour.
        assertTrue(MacLifecycle.relaunchDue(lastLaunchMs = 3_600_000, nowMs = 1_000, paused = false))
    }

    @Test
    fun theWindowLooksForTheHostEverySecondForAMinuteAndThenLessOften() {
        assertEquals(1_000L, MacLifecycle.reconnectDelayMs(1))
        assertEquals(60_000L, (1..60).sumOf { MacLifecycle.reconnectDelayMs(it) })
        assertEquals(5_000L, MacLifecycle.reconnectDelayMs(61))
        assertEquals(5_000L, MacLifecycle.reconnectDelayMs(10_000))
        // The window may start the host again every 10 seconds; looking for it never holds that up.
        assertTrue(MacLifecycle.reconnectDelayMs(10_000) < MacLifecycle.RELAUNCH_INTERVAL_MS)
    }

    @Test
    fun muxIsOnScreenOnlyWhileItsWindowCanBeSeen() {
        assertTrue(MacLifecycle.onScreen(shown = true, minimized = false, appHidden = false))
        assertFalse(MacLifecycle.onScreen(shown = false, minimized = false, appHidden = false))
        assertFalse(MacLifecycle.onScreen(shown = true, minimized = true, appHidden = false))
        assertFalse(MacLifecycle.onScreen(shown = true, minimized = false, appHidden = true))
    }

    @Test
    fun aQuittingWindowNeverStartsAnotherHost() {
        // The quit stops the host, which drops the window's connection: that must not respawn it.
        assertFalse(MacLifecycle.relaunchDue(lastLaunchMs = 0, nowMs = 60_000, paused = false, quitting = true))
    }

    @Test
    fun aQuitNeverWaitsLongEnoughToHoldUpLogout() {
        // macOS gives apps several seconds at logout; the stop wait stays well inside that.
        assertTrue(MacLifecycle.STOP_WAIT_MS <= 2_000)
    }
}
