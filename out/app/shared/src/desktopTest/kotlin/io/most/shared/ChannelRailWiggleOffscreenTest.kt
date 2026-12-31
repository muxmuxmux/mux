package io.most.shared

import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/**
 * Edit mode's wiggle (views.md "Channel rail") is drawn, not recomposed: while the tiles tilt back
 * and forth, the rail does not rebuild its sections or ask for its badges again.
 */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ChannelRailWiggleOffscreenTest {
    @Test
    fun aWiggleFrameDoesNotRecomposeTheRail() = runTest {
        val channels = listOf(
            RailChannel("whatsapp", "WhatsApp", "whatsapp"),
            RailChannel("telegram", "Telegram", "telegram"),
            RailChannel("signal", "Signal", "signal"),
        )
        // The rail reads a badge for each entry whenever it composes its entries.
        var badgeReads = 0
        val scene = ImageComposeScene(320, 900, Density(1f), coroutineContext = coroutineContext) {
            MostTheme {
                ChannelRail(channels, selected = null, unread = { badgeReads++; 0 }, onPick = {}, onAddAccount = {},
                    edit = RailEdit(editing = true))
            }
        }
        var time = 0L
        fun frames(n: Int) = repeat(n) {
            scene.render(time * 1_000_000L).close()
            time += 16
            runCurrent()
        }
        try {
            frames(30)
            assertTrue(badgeReads > 0, "the rail composed no entries")
            val settled = badgeReads
            // Two seconds of wiggle: more than six swings of the 150 ms tilt.
            frames(125)
            assertEquals(settled, badgeReads, "the wiggle recomposed the rail")
        } finally {
            scene.close()
        }
    }
}
