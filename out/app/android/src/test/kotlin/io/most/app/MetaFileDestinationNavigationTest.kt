package io.most.app

import org.junit.Assert.*
import org.junit.Test

class MetaFileDestinationNavigationTest {
    private val source = "https://accounts.example.org/exports"
    private val firstHop = "https://accounts.example.org/redirect"

    @Test fun appDrivenSelectionDoesNotRequireAProviderTapButIsOneUseAndSameDocument() {
        val guard = MetaFileDestinationNavigation()
        val file = Any()
        guard.arm(file, 4, source, 100, appDriven = true)
        assertSame(file, guard.consume(4, 101, false, false)?.selection)
        assertNull(guard.consume(4, 102, false, false))
        guard.arm(file, 4, source, 100, appDriven = true)
        assertNull(guard.consume(5, 101, false, false))
        guard.arm(file, 4, source, 100, appDriven = true)
        assertNull(guard.consume(4, 101, false, true))
        guard.arm(file, 4, source, 100, appDriven = true)
        assertNull(guard.consume(4, 2_101, false, false))
    }

    @Test fun onlyTheCurrentFreshGestureOnTheSamePageCanReject() {
        val guard = MetaFileDestinationNavigation()
        val file = Any()
        guard.arm(file, 4, source, 100)
        assertSame(file, guard.consume(4, 101, true, false)?.selection)
        assertNull(guard.consume(4, 102, true, false))
        for (case in listOf(Triple(5, 101L, true), Triple(4, 2_101L, true), Triple(4, 99L, true), Triple(4, 101L, false))) {
            guard.arm(file, 4, source, 100)
            assertNull(guard.consume(case.first, case.second, case.third, false))
        }
        guard.arm(file, 4, source, 100)
        assertNull(guard.consume(4, 101, true, true))
    }

    @Test fun unrelatedInputLifecycleAndAdmittedNavigationDisarm() {
        val guard = MetaFileDestinationNavigation()
        guard.arm(Any(), 4, source, 100)
        guard.clear()
        assertNull(guard.consume(4, 101, true, false))
        val old = Any()
        val next = Any()
        guard.arm(old, 4, source, 100)
        guard.arm(next, 4, source, 101)
        assertSame(next, guard.consume(4, 102, true, false)?.selection)
        assertNull(guard.consume(4, 103, true, false))
    }

    @Test fun aProvisionalStartKeepsTheExactFileForTheServerRedirect() {
        val guard = MetaFileDestinationNavigation()
        val file = Any()
        guard.arm(file, 4, source, 100)
        val first = requireNotNull(guard.consume(4, 101, true, false))
        guard.carry(first, firstHop)
        assertTrue(guard.pageStarted(firstHop, 110))
        val redirected = requireNotNull(guard.consume(5, 120, false, true))
        assertSame(file, redirected.selection)
        assertEquals(source, redirected.source)
        assertTrue(redirected.redirect)
        assertNull(guard.consume(5, 121, false, true))
    }

    @Test fun unrelatedStartsCommitsNewInputAndExpiredRedirectsCannotClaimTheFile() {
        val guard = MetaFileDestinationNavigation()
        fun admit() {
            guard.arm(Any(), 4, source, 100)
            guard.carry(requireNotNull(guard.consume(4, 101, true, false)), firstHop)
        }
        admit()
        assertFalse(guard.pageStarted(source, 110))
        assertNull(guard.consume(5, 120, false, true))
        admit()
        assertTrue(guard.pageStarted(firstHop, 110))
        assertTrue(guard.pageCommitted(firstHop))
        assertNull(guard.consume(5, 120, false, true))
        admit()
        assertNull(guard.consume(4, 101, true, false))
        admit()
        assertNull(guard.consume(4, 100 + MetaFileDestinationNavigation.REDIRECT_WINDOW_MS + 1, false, true))
        admit()
        guard.clear()
        assertNull(guard.consume(4, 101, false, true))
    }

    @Test fun extraAllowedRedirectsCannotExtendTheOriginalWindow() {
        val guard = MetaFileDestinationNavigation()
        guard.arm(Any(), 4, source, 100, appDriven = true)
        guard.carry(requireNotNull(guard.consume(4, 101, false, false)), firstHop)
        val second = requireNotNull(guard.consume(4, 9_000, false, true))
        guard.carry(second, "https://accounts.example.org/next")
        assertNull(guard.consume(4, 10_101, false, true))
    }
}
