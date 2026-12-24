package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The suggestion cards' state logic (people.md "Suggestions"). */
class SuggestionCardsTest {
    private data class P(val id: Long, val recent: Long = 0)
    private data class S(val a: P, val b: P)


    @Test
    fun pairsChainIntoOneCluster() {
        val card = P(1); val mailA = P(2); val mailB = P(3); val sms = P(4, recent = 9); val bob = P(5); val bobTg = P(6)
        // The two mail senders are never paired with each other, but both are linked through the card.
        val clusters = clusterPairs(listOf(S(mailA, card), S(card, mailB), S(sms, card), S(bob, bobTg)),
            members = { it.a to it.b }, key = { it.id }, recency = { it.recent })
        assertEquals(2, clusters.size)
        // The card is in the most pairs, so it comes first; then the recently active one.
        assertEquals(listOf(1L, 4L, 2L, 3L), clusters[0].map { it.id })
        assertEquals(listOf(5L, 6L), clusters[1].map { it.id })
    }

    @Test
    fun sameNetworkVerifiedGroupMatchesStaySeparateFromPossibleMatches() {
        val first = Conversation(id = 1, network = "whatsapp", accountId = "first", title = "Book club")
        val second = Conversation(id = 2, network = "whatsapp", accountId = "second", title = "Book club")
        val possible = Conversation(id = 3, network = "signal", title = "Book club")
        val cards = groupCards(listOf(
            GroupSuggestionView("legacy", "Same title", listOf(second, first)),
            GroupSuggestionView("near", "One different member", listOf(second, possible)),
            GroupSuggestionView("verified", conversations = listOf(first, second), exactRoster = true, memberCount = 4),
            GroupSuggestionView("duplicate", conversations = listOf(second, first), exactRoster = true, memberCount = 4),
        ))

        assertEquals(2, cards.size)
        assertEquals(listOf("verified"), cards[0].pairs.map { it.id })
        assertEquals(listOf(first, second), cards[0].members)
        assertEquals("Book club · 2 groups", cards[0].heading)
        assertEquals(listOf("Same verified members · 4 other members"), cards[0].evidence)
        assertEquals(listOf("near"), cards[1].pairs.map { it.id })
        assertEquals(listOf("Possible match", "One different member"), cards[1].evidence)
    }

    @Test
    fun groupReviewFreezesOnlyDisplayedSelectedPairsAndCrossingDismissals() {
        val first = Conversation(id = 1)
        val second = Conversation(id = 2)
        val third = Conversation(id = 3)
        val fourth = Conversation(id = 4)
        fun pair(id: String, a: Conversation, b: Conversation) =
            GroupSuggestionView(id, conversations = listOf(a, b), exactRoster = true, memberCount = 3)
        val card = groupCards(listOf(
            pair("one-two", first, second),
            pair("one-three", first, third),
            pair("two-three", second, third),
            pair("three-four", third, fourth),
        )).single()
        val ids = card.members.map { it.id }

        assertNull(card.review(CardSelection(ids, ids.toSet())))
        val review = card.review(CardSelection(ids, setOf(1L, 2L, 3L)))
        assertEquals(setOf(1L, 2L, 3L), review?.conversations?.map { it.id }?.toSet())
        assertEquals(listOf("one-two", "one-three", "two-three"), review?.suggestionIds)
        assertEquals(listOf("three-four"), review?.dismissSuggestionIds)
    }

    @Test
    fun possibleGroupReviewNeedsTheSelectedRoomsToBeConnected() {
        val first = Conversation(id = 1)
        val second = Conversation(id = 2)
        val third = Conversation(id = 3)
        val card = groupCards(listOf(
            GroupSuggestionView("one-two", conversations = listOf(first, second)),
            GroupSuggestionView("two-three", conversations = listOf(second, third)),
        )).single()
        val ids = card.members.map { it.id }
        assertNull(card.review(CardSelection(ids, setOf(1L, 3L))))
        assertEquals(listOf("one-two", "two-three"), card.review(CardSelection(ids, ids.toSet()))?.suggestionIds)
    }

    @Test
    fun largerCardsStartCheckedAndRequireTwoSelectedMembers() {
        var sel = CardSelection(listOf(1, 2, 3, 4))
        assertTrue(sel.showsCheckboxes)
        assertTrue(sel.canMerge)
        assertEquals(listOf(1L, 2L, 3L, 4L), sel.chosen)
        sel = sel.toggle(1).toggle(3)
        assertEquals(listOf(2L, 4L), sel.chosen)
        assertEquals(listOf(1L, 3L), sel.rest)
        sel = sel.toggle(4).toggle(99)
        assertEquals(listOf(2L), sel.chosen)
        assertFalse(sel.canMerge)

        val refreshed = sel.reconcile(listOf(1, 2, 5))
        assertEquals(listOf(2L, 5L), refreshed.chosen)
    }

    @Test
    fun aPairAlwaysActsOnBothMembersWithoutCheckboxes() {
        val pair = CardSelection(listOf(1, 2, 3)).toggle(2).reconcile(listOf(1, 2))
        assertFalse(pair.showsCheckboxes)
        assertEquals(listOf(1L, 2L), pair.toggle(2).chosen)
        assertTrue(pair.canMerge)
        assertEquals(emptyList(), pair.rest)
    }

    @Test
    fun partialMergeKeepsTwoUncheckedRowsOnTheSameCard() {
        val review = continuation(3, 4)
        val refreshed = listOf(cluster(listOf(1, 3, 4), listOf(1, 3), listOf(3, 4)))
        val cards = continuePersonCards(refreshed, listOf(review), emptySet())
        assertEquals(listOf("p:original"), cards.map { it.key })
        assertEquals(listOf(3L, 4L), cards.single().members.map { it.id })
    }

    @Test
    fun aSingleUncheckedRowDoesNotBecomeASuggestion() {
        val review = continuation(3)
        val refreshed = listOf(cluster(listOf(1, 3), listOf(1, 3)))
        assertTrue(continuePersonCards(refreshed, listOf(review), emptySet()).isEmpty())
    }

    @Test
    fun overflowRequiresAnExactCurrentPairAndKeepsCanonicalOnceWithinTheCap() {
        val review = continuation(3, 4).copy(overflow = setOf(5, 6, 7))
        val refreshed = listOf(cluster(listOf(1, 3, 4, 5, 6, 7),
            listOf(1, 5), listOf(1, 6), listOf(5, 7)))
        val shown = continuePersonCards(refreshed, listOf(review), emptySet()).first()
        assertEquals(listOf(3L, 4L, 1L, 5L), shown.members.map { it.id })
        val afterDismiss = listOf(cluster(listOf(1, 3, 4, 5, 7), listOf(1, 3), listOf(5, 7)))
        assertEquals(listOf(3L, 4L), continuePersonCards(afterDismiss, listOf(review), emptySet()).first().members.map { it.id })
    }

    private fun continuation(vararg ids: Long) = PersonCardContinuation(
        "p:original", setOf(1, 2), ids.map { PersonSummary(it) }, 1, emptySet(), ids.size + 2,
    )

    private fun cluster(ids: List<Long>, vararg pairs: List<Long>) =
        ClusterView("current", persons = ids.map { PersonSummary(it) }, pairs = pairs.toList())

    @Test
    fun headerAndDetails() {
        assertEquals("Tesla · 4 possible matches", cardHeader("Tesla", 4))
        val mail = IdentityInfo(1, network = "gmail", nativeId = "noreply@tesla.example", emails = listOf("noreply@tesla.example"))
        assertEquals("noreply@tesla.example", identityDetail("gmail", listOf(mail)))
        val sms = IdentityInfo(2, network = "gmessages", phones = listOf("+16135550101"))
        assertEquals("+16135550101", identityDetail("gmessages", listOf(sms)))
        val tg = IdentityInfo(3, network = "telegram", nativeId = "12345", username = "alice")
        assertEquals("@alice", identityDetail("telegram", listOf(tg)))
        assertEquals("", identityDetail("telegram", listOf(tg.copy(username = ""))))
        val slack = IdentityInfo(4, network = "slack", nativeId = "T1-U1")
        assertEquals("Example Co workspace", identityDetail("slack", listOf(slack), listOf("Example Co")))
        val card = IdentityInfo(5, network = "androidcontacts", phones = listOf("+16135550102"))
        assertEquals("In your contacts · +16135550102", identityDetail("androidcontacts", listOf(card)))
        assertEquals("3 messages", memberActivity(0, 3, 0))
        assertEquals("", memberActivity(0, 0, 0))
    }
}
