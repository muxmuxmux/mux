package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class StoryStripTest {
    private val alice = GraphStoryPerson(GraphPerson(1, "Alice"), listOf("telegram", "whatsapp"), unseenTs = 20)
    private val bob = GraphStoryPerson(GraphPerson(2, "Bob"), listOf("whatsapp"))
    private val carol = GraphStoryPerson(GraphPerson(3, "Carol"), listOf("telegram"), unseenTs = 10)

    @Test
    fun onlyNewStoriesAppearInTheUnfilteredPinStrip() {
        val stories = listOf(alice, carol, bob)
        assertEquals(listOf(alice, carol), storyStripPeople(stories, unfiltered = true, searching = false, selecting = false))
        assertTrue(storyStripPeople(stories, unfiltered = false, searching = false, selecting = false).isEmpty())
        assertTrue(storyStripPeople(stories, unfiltered = true, searching = true, selecting = false).isEmpty())
        assertTrue(storyStripPeople(stories, unfiltered = true, searching = false, selecting = true).isEmpty())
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
