package io.most.app

import org.junit.Assert.*
import org.junit.Test

class MetaFileDestinationNavigationTest {
    @Test fun appDrivenSelectionDoesNotRequireAProviderTapButIsOneUseAndSameDocument() {
        val guard = MetaFileDestinationNavigation()
        val file = Any()
        guard.arm(file, 4, 100, appDriven = true)
        assertSame(file, guard.consume(4, 101, false, false))
        assertNull(guard.consume(4, 102, false, false))
        guard.arm(file, 4, 100, appDriven = true)
        assertNull(guard.consume(5, 101, false, false))
        guard.arm(file, 4, 100, appDriven = true)
        assertNull(guard.consume(4, 101, false, true))
        guard.arm(file, 4, 100, appDriven = true)
        assertNull(guard.consume(4, 2_101, false, false))
    }

    @Test fun onlyTheCurrentFreshGestureOnTheSamePageCanReject() {
        val guard = MetaFileDestinationNavigation()
        val file = Any()
        guard.arm(file, 4, 100)
        assertSame(file, guard.consume(4, 101, true, false))
        assertNull(guard.consume(4, 102, true, false))
        for (case in listOf(Triple(5, 101L, true), Triple(4, 2_101L, true), Triple(4, 99L, true), Triple(4, 101L, false))) {
            guard.arm(file, 4, 100)
            assertNull(guard.consume(case.first, case.second, case.third, false))
        }
        guard.arm(file, 4, 100)
        assertNull(guard.consume(4, 101, true, true))
    }

    @Test fun unrelatedInputLifecycleAndAdmittedNavigationDisarm() {
        val guard = MetaFileDestinationNavigation()
        guard.arm(Any(), 4, 100)
        guard.clear()
        assertNull(guard.consume(4, 101, true, false))
        val old = Any()
        val next = Any()
        guard.arm(old, 4, 100)
        guard.arm(next, 4, 101)
        assertSame(next, guard.consume(4, 102, true, false))
        assertNull(guard.consume(4, 103, true, false))
    }
}
