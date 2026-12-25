package io.most.app

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class PassRequestsTest {
    @Test fun anAskDuringAPassIsReportedAtItsEnd() {
        val passes = PassRequests()
        assertTrue(passes.ask())
        passes.begin()
        // New photos arrive while the batch still reads the listing it started with.
        assertFalse(passes.ask())
        assertFalse(passes.ask())
        assertTrue(passes.end())
        assertTrue(passes.ask())
        passes.begin()
        assertFalse(passes.end())
    }

    @Test fun anAskWhileThePassIsQueuedNeedsNoSecondPass() {
        val passes = PassRequests()
        assertTrue(passes.ask())
        assertFalse(passes.ask())
        passes.begin()
        assertFalse(passes.end())
    }
}
