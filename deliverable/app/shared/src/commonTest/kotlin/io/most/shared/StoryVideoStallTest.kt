package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class StoryVideoStallTest {
    @Test
    fun aSilentStallRestartsThePlayerOnce() {
        assertEquals(StoryVideoStall.Retry, storyVideoStall(attempt = 0, playerError = false))
        assertEquals(StoryVideoStall.Unavailable, storyVideoStall(attempt = 1, playerError = false))
    }

    @Test
    fun aPlayerErrorIsFinalAtOnce() {
        assertEquals(StoryVideoStall.Unavailable, storyVideoStall(attempt = 0, playerError = true))
        assertEquals(StoryVideoStall.Unavailable, storyVideoStall(attempt = 1, playerError = true))
    }
}
