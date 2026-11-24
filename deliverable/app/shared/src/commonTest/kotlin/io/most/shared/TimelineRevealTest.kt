package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

// The timeline's swipe-left reveal and network dividers (views.md "Message bubbles", "Bubbles").
class TimelineRevealTest {
    private val berlin = "Europe/Berlin"

    // Tuesday 24 Nov 2026 in Berlin is day 20 781 after 1970-01-01.
    private fun at(dayOffset: Int, h: Int, m: Int) = zoneMillis(20_781L + dayOffset, h, m, berlin)
    private val now = at(0, 15, 0)

    @Test
    fun theRevealFollowsTheFingerLeftOnlyAndStopsAtTheGutter() {
        val max = 200f
        assertEquals(-50f, revealOffset(0f, -50f, max))
        assertEquals(-200f, revealOffset(-150f, -120f, max), "never past the gutter's width")
        assertEquals(0f, revealOffset(-30f, 80f, max), "a drag right only closes it; no swipe right")
        assertEquals(0f, revealOffset(0f, 40f, max))
    }

    @Test
    fun theGutterFadesInWithTheDrag() {
        assertEquals(0f, revealProgress(0f, 200f))
        assertEquals(0.5f, revealProgress(-100f, 200f))
        assertEquals(1f, revealProgress(-260f, 200f))
        assertEquals(0f, revealProgress(-50f, 0f))
    }

    @Test
    fun todayShowsTheClockTimeOtherDaysAddTheDate() {
        assertEquals(RevealTime(null, "9:05"), revealTime(at(0, 9, 5), now, berlin))
        assertEquals(RevealTime("Mon 23 Nov", "23:59"), revealTime(at(-1, 23, 59), now, berlin))
        assertEquals(RevealTime("Wed 31 Dec 2025", "8:00"), revealTime(zoneMillis(20_453L, 8, 0, berlin), now, berlin))
    }

    private fun run(id: Long, network: String, account: String = "$network:1", chat: Boolean = true) = NetworkRun(id, network, account, chat)

    @Test
    fun aDividerMarksEachNetworkChangeOnce() {
        val rows = listOf(
            run(1, "whatsapp"), run(2, "whatsapp"),
            run(3, "telegram"), run(4, "telegram"), run(5, "telegram"),
            run(6, "whatsapp"),
        )
        assertEquals(setOf(3L, 6L), networkChangeIds(rows), "never above the oldest message, once per change")
    }

    @Test
    fun aSingleNetworkHasNoDividers() {
        assertTrue(networkChangeIds(listOf(run(1, "whatsapp"), run(2, "whatsapp"), run(3, "whatsapp"))).isEmpty())
        assertTrue(networkChangeIds(emptyList()).isEmpty())
    }

    @Test
    fun emailsEventsAndCallsNeitherGetADividerNorBreakARun() {
        val rows = listOf(
            run(1, "whatsapp"),
            run(2, "gmail", chat = false), // an email between two WhatsApp messages
            run(3, "whatsapp"),
            run(4, "telegram"),
        )
        assertEquals(setOf(4L), networkChangeIds(rows))
        // Only emails besides one chat network: no chat change, so nothing.
        assertTrue(networkChangeIds(listOf(run(1, "whatsapp"), run(2, "gmail", chat = false))).isEmpty())
    }

    @Test
    fun anotherAccountOnTheSameNetworkIsAChange() {
        val rows = listOf(run(1, "whatsapp", "whatsapp:1"), run(2, "whatsapp", "whatsapp:2"))
        assertEquals(setOf(2L), networkChangeIds(rows))
    }

    @Test
    fun theDividerNamesTheNetworkAndTheAccountWhenThereAreSeveral() {
        val one = listOf(Account(id = "whatsapp:1", kind = "chat", network = "whatsapp"))
        assertEquals("on WhatsApp", networkDividerLabel(one, "whatsapp", "whatsapp:1"))
        val two = one + Account(id = "whatsapp:2", kind = "chat", network = "whatsapp", remoteName = "Work")
        assertEquals("on WhatsApp · Work", networkDividerLabel(two, "whatsapp", "whatsapp:2"))
    }
}
