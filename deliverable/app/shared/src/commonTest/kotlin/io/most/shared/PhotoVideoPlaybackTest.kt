package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

class PhotoVideoPlaybackTest {
    @Test
    fun precomposedNeighborsAndRapidSwipesOnlyPlayTheSettledPage() {
        val owner = PhotoVideoPlayback()
        val events = mutableListOf<String>()
        var player: PhotoVideoPlayback.Lease? = null
        var previous = -1
        fun frame(current: Int, settled: Int, scrolling: Boolean) {
            val page = (0..3).singleOrNull { viewerPageCanPlay(it, current, settled, scrolling) } ?: -1
            if (page == previous) return
            player?.close()
            previous = page
            player = if (page == -1) null else owner.acquire { events += "stop $page" }.also { events += "play $page" }
        }
        frame(0, 0, false)
        val first = player!!
        frame(0, 0, true)
        frame(1, 0, true)
        frame(2, 0, true)
        frame(2, 2, false)
        first.close()
        frame(3, 2, true)
        frame(3, 3, false)
        owner.close()
        assertEquals(listOf("play 0", "stop 0", "play 2", "stop 2", "play 3", "stop 3"), events)
        assertFalse(player!!.active)
    }

    @Test
    fun swipeAndExitStopThePreviousPlayerAndIgnoreLateCallbacks() {
        val playback = PhotoVideoPlayback()
        val events = mutableListOf<String>()
        val first = playback.acquire { events += "stop first" }
        if (first.active) events += "play first"

        val second = playback.acquire { events += "stop second" }
        if (first.active) events += "late first"
        first.close()
        if (second.active) events += "play second"

        playback.close()
        if (second.active) events += "late second"
        second.close()

        assertFalse(first.active)
        assertFalse(second.active)
        assertEquals(listOf("play first", "stop first", "play second", "stop second"), events)
    }
}
