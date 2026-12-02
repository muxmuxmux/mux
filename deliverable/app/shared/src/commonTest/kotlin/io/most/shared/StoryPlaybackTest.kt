package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class StoryPlaybackTest {
    @Test
    fun aVideoBarFollowsPlaybackAndAStillBarFillsOverFiveSeconds() {
        assertEquals(0f, storyProgress("video", elapsedMs = 9_000, positionMs = 0, durationMs = 0))
        assertEquals(0.25f, storyProgress("video", elapsedMs = 0, positionMs = 2_500, durationMs = 10_000))
        assertEquals(1f, storyProgress("video", elapsedMs = 0, positionMs = 12_000, durationMs = 10_000))
        assertEquals(0.5f, storyProgress("image", elapsedMs = 2_500, positionMs = 0, durationMs = 0))
        assertEquals(1f, storyProgress("text", elapsedMs = 6_000, positionMs = 0, durationMs = 0))
        assertEquals(0f, storyProgress("image", elapsedMs = -5, positionMs = 0, durationMs = 0))
    }

    @Test
    fun forwardPlaysThePersonThenTheNextPersonThenCloses() {
        assertEquals(StoryStep.Item(1), storyForward(index = 0, count = 2, hasNextPerson = true))
        assertEquals(StoryStep.NextPerson, storyForward(index = 1, count = 2, hasNextPerson = true))
        assertEquals(StoryStep.Close, storyForward(index = 1, count = 2, hasNextPerson = false))
    }

    @Test
    fun backwardStepsBackThenToThePreviousPersonOrRestarts() {
        assertEquals(StoryStep.Item(0), storyBackward(index = 1, hasPreviousPerson = true))
        assertEquals(StoryStep.PreviousPerson, storyBackward(index = 0, hasPreviousPerson = true))
        assertEquals(StoryStep.Item(0), storyBackward(index = 0, hasPreviousPerson = false))
    }

    private val now = 1_000_000L
    private fun person(id: Long, network: String, ts: Long, kind: String = "image", status: Boolean = false, viewed: Boolean = false) =
        GraphStoryPerson(GraphPerson(id, "Person $id"), listOf(network), unseenTs = if (viewed) 0 else ts,
            preview = GraphStoryPreview(key = "k$id", kind = kind, ts = ts, status = status))

    @Test
    fun theViewerFollowsTheStripNewStoriesThenStatusesThenViewedStories() {
        val fbNew = person(1, "messenger", now - 1)
        val fbOld = person(2, "messenger", now - 5)
        val igNew = person(3, "instagram", now - 2)
        val waStatus = person(4, "whatsapp", now - 3, status = true)
        val discord = person(5, "discord", now - 4, kind = "discord_status")
        val pinnedIg = person(6, "instagram", now - 9)
        val viewedTg = person(7, "telegram", now - 6, viewed = true)
        val pins = listOf(Thread("person:6", kind = "person", personId = 6))
        val order = storyViewOrder(pins, listOf(fbNew, fbOld, viewedTg, igNew, waStatus, discord, pinnedIg))
        // A pin opens the chat, so the pinned person is not in the strip viewer's order.
        assertEquals(listOf(1L, 3L, 2L, 4L, 7L), order.map { it.stripId })
        assertEquals(3L, storyNeighbour(order, 1, 1)?.stripId)
        assertEquals(7L, storyNeighbour(order, 4, 1)?.stripId)
        assertNull(storyNeighbour(order, 1, -1))
        assertNull(storyNeighbour(order, 7, 1))
        assertNull(storyNeighbour(order, 6, 1))
        assertNull(storyNeighbour(order, 99, 1))
    }

    @Test
    fun theAuthorsNameOpensTheirChatOrClosesIntoTheChatAlreadyOpen() {
        assertEquals(StoryAuthorAction.Chat(7), storyAuthorAction(7, chatPersonId = null, canOpenChat = true, canOpenProfile = true))
        assertEquals(StoryAuthorAction.Close, storyAuthorAction(7, chatPersonId = 7, canOpenChat = true, canOpenProfile = true))
        assertEquals(StoryAuthorAction.Chat(7), storyAuthorAction(7, chatPersonId = 8, canOpenChat = true, canOpenProfile = false))
        assertEquals(StoryAuthorAction.Profile(7), storyAuthorAction(7, chatPersonId = null, canOpenChat = false, canOpenProfile = true))
        assertEquals(StoryAuthorAction.None, storyAuthorAction(7, chatPersonId = null, canOpenChat = false, canOpenProfile = false))
        assertEquals(StoryAuthorAction.None, storyAuthorAction(0, chatPersonId = null, canOpenChat = true, canOpenProfile = true))
    }
}
