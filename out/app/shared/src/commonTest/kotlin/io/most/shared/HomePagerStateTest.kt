package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertSame

class HomePagerStateTest {
    private val left = HomePagerPage.LeftRail
    private val right = HomePagerPage.RightRail
    private val inbox = HomePagerPage.Inbox
    private val calendar = HomePagerPage.Calendar
    private val map = "view:map"
    private val settings = "screen:settings"

    @Test
    fun movesBetweenStableMirroredRailKeysWithoutWrapping() {
        val home = HomePagerState.create()
        assertEquals(listOf(left, inbox, calendar, right), home.pages)
        val first = home.move(-1)
        val last = home.open(calendar).move(1)
        assertEquals(left, first.selected)
        assertEquals(right, last.selected)
        assertSame(first, first.move(-1))
        assertSame(last, last.move(1))
        assertNull(home.planSwipe(0))
        assertNull(home.planSwipe(2))
    }

    @Test
    fun anUnpinnedDestinationCannotInsertItselfOrChangeTheHomeAnchor() {
        val home = HomePagerState.create()
        home.pages.forEach { key ->
            val at = home.open(key)
            assertSame(at, at.open(map))
            assertSame(at, at.open(settings))
            assertSame(at, at.open(""))
            assertEquals(key, at.selected)
        }
    }

    @Test
    fun configurableOrderCanOmitInboxAndFallsBackOnlyWhenEmpty() {
        val home = HomePagerState.create(listOf(calendar, map))
        assertEquals(listOf(left, calendar, map, right), home.pages)
        assertSame(home, home.open(inbox))
        assertEquals(calendar, home.open(map).backToHome().selected)
        assertEquals(listOf(left, inbox, right), home.configure(listOf(left, "", right), null).pages)
    }

    @Test
    fun liveConfigurationDeduplicatesAndKeepsAvailableAnchorsByKey() {
        val home = HomePagerState.create().open(calendar)
        val reordered = home.configure(listOf(calendar, map, calendar, inbox, left, right), null)
        assertEquals(listOf(left, calendar, map, inbox, right), reordered.pages)
        assertEquals(calendar, reordered.selected)
        assertSame(reordered, reordered.configure(listOf(calendar, map, inbox, map), null))
        assertEquals(map, reordered.configure(listOf(map, inbox), null).selected)
    }

    @Test
    fun changedConfigurationOrProfileCannotConsumeAnOldSwipe() {
        val home = HomePagerState.create(profileId = "local")
        val plan = assertNotNull(home.planSwipe(1))
        val reordered = home.configure(listOf(calendar, inbox), "local")
        assertSame(reordered, reordered.commitSwipe(plan))
        val profile = reordered.configure(listOf(inbox, calendar), "work")
        assertEquals(inbox, profile.selected)
        assertSame(profile, profile.commitSwipe(plan))
        assertEquals(calendar, home.commitSwipe(plan).selected)
    }

    @Test
    fun profileButtonCanCycleRepeatedlyWithoutLeavingEitherRail() {
        for (rail in listOf(left, right)) {
            val initial = HomePagerState.create(profileId = "local").open(rail)
            val oldSwipe = assertNotNull(initial.planSwipe(if (rail == left) 1 else -1))
            val work = initial.configure(listOf(calendar), "work")
            assertEquals(rail, work.selected)
            assertSame(work, work.commitSwipe(oldSwipe))
            val local = work.configure(listOf(inbox, calendar), "local")
            assertEquals(rail, local.selected)
        }
    }

    @Test
    fun profileSwitchPreservesEligiblePermanentAnchors() {
        val initial = HomePagerState.create(profileId = "local").open(calendar)
        val retained = initial.configure(listOf(inbox, calendar, map), "work")
        assertEquals(calendar, retained.selected)
        assertEquals(map, retained.configure(listOf(map, inbox), "other").selected)
    }
}
