package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class GooglePhotosMapTest {
    @Test
    fun clustersByScreenCell() {
        // Two photos close together, one far away; order (newest first) is kept.
        val xs = doubleArrayOf(10.0, 30.0, 500.0, 12.0)
        val ys = doubleArrayOf(10.0, 20.0, 500.0, 50.0)
        val groups = clusterScreen(xs, ys, 64.0)
        assertEquals(listOf(listOf(0, 1, 3), listOf(2)), groups)
        assertEquals(4, clusterScreen(xs, ys, 1.0).size)
    }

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
