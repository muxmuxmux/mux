package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

/** Suggestions group into one matching card per anchor (people.md "Suggestions"). */
class SuggestionGroupsTest {
    private data class P(val id: Long, val recent: Long = 0)
    private data class S(val id: String, val a: P, val b: P)

    private fun group(list: List<S>) = groupByAnchor(list, members = { it.a to it.b }, key = { it.id }, recency = { it.recent })

    @Test
    fun severalCandidatesShareOneCard() {
        val matt = P(1); val mattA = P(2); val mattB = P(3)
        val nadja = P(4, recent = 9); val nadia = P(5)
        val cards = group(listOf(S("s1", mattA, matt), S("s2", matt, mattB), S("s3", nadia, nadja)))
        assertEquals(2, cards.size)
        // Matt is in two suggestions, so he anchors one card with both candidates.
        assertEquals(1L, cards[0].anchor.id)
        assertEquals(listOf(2L, 3L), cards[0].candidates.map { it.second.id })
        // A single pair: the more recently active person anchors it.
        assertEquals(4L, cards[1].anchor.id)
        assertEquals(listOf("s3"), cards[1].candidates.map { it.first.id })
    }

    @Test
    fun eachPersonAnchorsAtMostOnce() {
        val a = P(1); val b = P(2); val c = P(3)
        val cards = group(listOf(S("ab", a, b), S("ac", a, c), S("bc", b, c)))
        val anchors = cards.map { it.anchor.id }
        assertEquals(anchors.distinct(), anchors)
        assertEquals(3, cards.sumOf { it.candidates.size })
    }
}
