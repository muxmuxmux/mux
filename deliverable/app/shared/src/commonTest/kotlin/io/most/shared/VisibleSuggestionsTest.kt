package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** Merge suggestions show at most 4 cards at a time (views.md "Merge suggestions page"). */
class VisibleSuggestionsTest {
    @Test
    fun atMostFourCardsShowGroupsFirstAndTheRestAreCounted() {
        val v = visibleSuggestionCards(listOf("g1"), listOf("p1", "p2", "p3", "p4", "p5"))
        assertEquals(listOf("g1"), v.groups)
        assertEquals(listOf("p1", "p2", "p3"), v.persons)
        assertEquals(2, v.more)
        assertEquals("2 more suggestions", moreSuggestionsLine(v.more))
    }

    @Test
    fun theNextCardMovesUpWhenOneIsHandled() {
        val before = visibleSuggestionCards(emptyList<String>(), listOf("p1", "p2", "p3", "p4", "p5"))
        val after = visibleSuggestionCards(emptyList<String>(), listOf("p2", "p3", "p4", "p5"))
        assertEquals(listOf("p1", "p2", "p3", "p4"), before.persons)
        assertEquals(listOf("p2", "p3", "p4", "p5"), after.persons)
        assertEquals(0, after.more)
    }

    @Test
    fun fewerThanFourShowAllWithNoCount() {
        val v = visibleSuggestionCards(listOf("g1", "g2", "g3", "g4", "g5"), listOf("p1"))
        assertEquals(4, v.groups.size)
        assertEquals(emptyList(), v.persons)
        assertEquals(2, v.more)
        assertEquals("1 more suggestion", moreSuggestionsLine(1))
    }
}
