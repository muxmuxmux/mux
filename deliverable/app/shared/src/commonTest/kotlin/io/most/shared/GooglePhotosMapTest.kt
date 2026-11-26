package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class GooglePhotosMapTest {
    @Test
    fun ranges() {
        assertEquals(listOf("All time", "Last 12 months", "Last 5 years"), PhotoRanges.map { it.first })
        assertEquals(0L, PhotoRanges[0].second)
    }

    @Test
    fun photoMapRequest() {
        // The viewer's Show on map opens the Map's Photos layer at the photo's place.
        val stack = BackStack(Screen.Hub)
        applyNavRequest(stack, NavRequest.PhotoMap("Vienna"))
        assertEquals(Screen.GraphMap("Vienna", photos = true), stack.top.screen)
    }
}
