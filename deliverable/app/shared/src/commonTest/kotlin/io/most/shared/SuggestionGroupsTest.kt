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
    fun higherTierAnchorsFirst() {
        // Two directory people each in two suggestions; the engaged person, in one, still anchors.
        val tier = mapOf(1L to "engaged", 2L to "directory", 3L to "directory", 4L to "card")
        val engaged = P(1); val dirA = P(2, recent = 9); val dirB = P(3, recent = 9); val card = P(4)
        val cards = groupByAnchor(listOf(S("s1", dirA, engaged), S("s2", dirA, card), S("s3", dirB, card)),
            members = { it.a to it.b }, key = { it.id }, recency = { it.recent }, rank = { tierRank(tier[it.id] ?: "") })
        assertEquals(listOf(1L, 4L), cards.map { it.anchor.id })
        assertEquals(listOf(2L, 3L), cards[1].candidates.map { it.second.id })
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
