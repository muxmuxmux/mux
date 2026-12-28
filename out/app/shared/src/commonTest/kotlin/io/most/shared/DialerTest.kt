package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The dial pad, SIM choice and in-call state (phone.md "Default phone app"). Fictional data only. */
class DialerTest {
    @Test
    fun t9MatchesWordStartsWithAccentsFolded() {
        val index = DialSearchIndex(listOf(
            DialNumber("Alice Example", "+16135550101", 1),
            DialNumber("Ľubica Šťastná", "+16135550102", 2),
            DialNumber("Bob", "+16135550103", 3),
        ))
        assertEquals("25423", t9Word("Alice"))
        for (query in listOf("254", "3926")) assertEquals(1L, index.search(query).single().contact.personId)
        for (query in listOf("582", "7827")) assertEquals(2L, index.search(query).single().contact.personId)
        for (query in listOf("99", "", "2*")) assertTrue(index.search(query).isEmpty())
    }

    @Test
    fun numberMatchesDigitsAnywhere() {
        val index = DialSearchIndex(listOf(DialNumber("Alice", "+1 613 555 0101", 1)))
        assertTrue(index.search("5550").single().byNumber)
        assertTrue(index.search("+1613").single().byNumber)
        assertTrue(index.search("999").isEmpty())
        assertTrue(index.search("+").isEmpty())
    }

    @Test
    fun formattedNumbersUseExactInternationalAndNationalMatchesWithoutRewritingTheDialString() {
        val seattle = DialNumber("Alice", "+12065550109", 1, "2065550109")
        val otherArea = DialNumber("Bob", "+14255550109", 2, "4255550109")
        val london = DialNumber("Carol", "+442079460109", 3, "02079460109")
        val index = DialSearchIndex(listOf(otherArea, london, seattle, DialNumber("Alice", "(206) 555-0109", 1)))
        assertEquals(1L, index.search("(206) 555\u20110109").single().contact.personId)
        assertEquals(seattle, index.search("00 1 (206) 555-0109").single().contact)
        assertEquals(seattle, index.search("+1 206 555-0109").single().contact)
        assertEquals(london, index.search("020 7946 0109").single().contact)
        assertEquals(london, index.search("0044 20 7946 0109").single().contact)
        assertEquals(setOf(1L, 2L), index.search("555-0109").map { it.contact.personId }.toSet())
        assertTrue(index.search("+555-0109").isEmpty())
        assertEquals("2065550109", dialInput("(206) 555\u20110109"))
        assertEquals("0012065550109", dialInput("00 1 (206) 555-0109"))
        assertEquals("02079460109", dialInput("020 7946 0109"))
    }

    @Test
    fun dialMatchesPutNumbersBeforeNamesAndKeepOnlyCallableContacts() {
        val dialable = DialNumber("Bob Example", "+1 613 555 0262", 2)
        val byName = DialNumber("Ana Jones", "+1 613 555 0101", 1)
        val index = DialSearchIndex(listOf(
            byName, DialNumber("Bob Example", "+1 613 555 0102", 2), dialable,
            DialNumber("No Number", "", 3), DialNumber("Ana Jones", "+1 613 555 0103", 4),
        ))
        assertEquals(listOf(DialMatch(dialable, true), DialMatch(byName, false),
            DialMatch(DialNumber("Ana Jones", "+1 613 555 0103", 4), false)), index.search("262"))
        assertEquals(listOf(1L, 4L), index.search("An Jo").map { it.contact.personId })
        assertTrue(index.search("No Number").isEmpty())
        assertTrue(index.search("").isEmpty())
    }

    @Test
    fun dialIndexFindsNarrowMatchesInLargeRosterAndCapsBroadMatches() {
        val roster = List(5_000) { n ->
            DialNumber("Fictional ${n.toString().padStart(4, '0')}", "555${n.toString().padStart(4, '0')}", n.toLong() + 1)
        }
        val index = DialSearchIndex(roster)
        assertEquals(30, index.search("555").size)
        assertEquals(30, index.search("fictional", limit = 100).size)
        val match = index.search("fictional 4999").single().contact
        assertEquals(roster.last(), match)
        assertEquals(match, index.search("554999").single().contact)
    }

    @Test
    fun dialableKeepsOnlyDialCharacters() {
        assertEquals("+16135550101", dialable(" +1 (613) 555-0101 "))
        assertEquals("*#06#", dialable("*#06#"))
        assertEquals("123", dialable("1+23"))
        assertEquals("555,1;2", dialable("555,1;2"))
        assertEquals("+1613", dialInput("+1613"))
        assertEquals("*#06#", dialInput("*#06#"))
        assertEquals("", dialInput("alice 123"))
        assertEquals("", dialInput(""))
    }

    private val two = listOf(SimInfo("a", "Personal"), SimInfo("b", "Work", "+1 613 555 0100"))

    @Test
    fun emergencyNeverWaitsForASimSheet() {
        assertEquals(SimChoice.Android, simChoice(emergency = true, sims = two, defaultSim = null, pickSim = true))
        assertEquals(SimChoice.Android, simChoice(emergency = true, sims = two, defaultSim = "b", pickSim = false))
    }

    @Test
    fun simChoiceFollowsDefaultUnlessUserPicks() {
        assertEquals(SimChoice.Android, simChoice(false, emptyList(), null, pickSim = false))
        assertEquals(SimChoice.Use("a"), simChoice(false, two.take(1), null, pickSim = true))
        assertEquals(SimChoice.Use("b"), simChoice(false, two, "b", pickSim = false))
        assertEquals(SimChoice.Ask(two), simChoice(false, two, "b", pickSim = true))
        assertEquals(SimChoice.Ask(two), simChoice(false, two, null, pickSim = false))
        assertEquals(SimChoice.Ask(two), simChoice(false, two, "gone", pickSim = false))
        assertEquals("Work · +1 613 555 0100", simLine(two[1]))
    }

    @Test
    fun callStatusAndElapsed() {
        assertEquals("00:05", callElapsed(5))
        assertEquals("04:12", callElapsed(252))
        assertEquals("1:02:03", callElapsed(3723))
        val active = CallUi("1", "Alice", "+16135550101", CallPhase.Active, connectedAt = 1_000)
        assertEquals("01:00", callStatus(active, 61_000))
        assertEquals("Calling…", callStatus(active.copy(phase = CallPhase.Dialing), 0))
        assertEquals("On hold", callStatus(active.copy(phase = CallPhase.Holding), 0))
        assertEquals("+16135550101", callTitle(active.copy(name = "")))
        assertEquals("Unknown caller", callTitle(active.copy(name = "", number = "")))
    }

    @Test
    fun ringingAloneVersusCallWaiting() {
        val ringing = CallUi("2", "Bob", "+16135550102", CallPhase.Ringing)
        val active = CallUi("1", "Alice", "+16135550101", CallPhase.Active)
        assertEquals(ringing, onlyRinging(InCallUi(primary = ringing)))
        assertNull(callWaiting(InCallUi(primary = ringing)))
        val waiting = InCallUi(primary = active, secondary = ringing)
        assertNull(onlyRinging(waiting))
        assertEquals(ringing, callWaiting(waiting))
        assertNull(callWaiting(InCallUi(primary = active, secondary = active.copy(id = "3", phase = CallPhase.Holding))))
    }
}
