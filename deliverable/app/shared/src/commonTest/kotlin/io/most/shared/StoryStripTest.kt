package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class StoryStripTest {
    private val alice = GraphStoryPerson(GraphPerson(1, "Alice"), listOf("telegram", "whatsapp"), unseenTs = 20)
    private val bob = GraphStoryPerson(GraphPerson(2, "Bob"), listOf("whatsapp"))
    private val carol = GraphStoryPerson(GraphPerson(3, "Carol"), listOf("telegram"), unseenTs = 10)

    @Test
    fun currentStoriesAreEligibleOnlyOutsideFilters() {
        val stories = listOf(alice, carol, bob)
        assertEquals(stories, storyStripPeople(stories, unfiltered = true, searching = false, selecting = false))
        assertTrue(storyStripPeople(stories, unfiltered = false, searching = false, selecting = false).isEmpty())
        assertTrue(storyStripPeople(stories, unfiltered = true, searching = true, selecting = false).isEmpty())
        assertTrue(storyStripPeople(stories, unfiltered = true, searching = false, selecting = true).isEmpty())
    }

    @Test
    fun pinnedPeopleKeepTheirCurrentStoryWithoutAnExtraTile() {
        val stories = listOf(alice, carol, bob)
        assertEquals(listOf(carol), unpinnedStoryPeople(stories, setOf(alice.person.id, bob.person.id)))
        assertEquals(stories, unpinnedStoryPeople(stories, emptySet()))
    }

    @Test
    fun viewedStoriesKeepTheirPositionAndCanFillAnOtherwiseEmptyStrip() {
        val stories = listOf(bob, alice, carol)
        assertEquals(listOf(bob, carol), unpinnedStoryPeople(stories, setOf(alice.person.id)))
        assertEquals(listOf(bob), unpinnedStoryPeople(listOf(bob), emptySet()))
        assertTrue(unpinnedStoryPeople(emptyList(), emptySet()).isEmpty())
    }

    @Test
    fun storyPreviewPrefersOriginalTextOrCaption() {
        assertEquals("On the way", GraphStoryPreview(kind = "video", text = "On the way").label())
        assertEquals("Running late", GraphStoryPreview(kind = "text", text = "Running late").label())
        assertEquals("Photo story", GraphStoryPreview(kind = "image").label())
        assertEquals("Story unavailable", GraphStoryPreview(kind = "text").label())
    }

    @Test
    fun theViewerStartsAtTheFirstUnseenStoryRegardlessOfSource() {
        val earlier = GraphStory(network = "whatsapp", viewed = true)
        val unseen = GraphStory(network = "telegram")
        assertEquals(1, firstNewStory(listOf(earlier, unseen)))
        assertEquals(0, firstNewStory(listOf(earlier)))
        assertEquals(0, firstNewStory(emptyList()))
    }
}
