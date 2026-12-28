package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Density
import org.jetbrains.skia.Bitmap
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** The rail's live dot (views.md "Channel rail"): its ring pulses by drawing alone. */
@OptIn(ExperimentalComposeUiApi::class)
class LiveDotOffscreenTest {
    @Test
    fun thePulseRedrawsTheDotWithoutComposingItAgain() {
        // The dot sizes the modifier it is given each time it composes, which this one counts.
        var composed = 0
        val counting = object : Modifier {
            override fun <R> foldIn(initial: R, operation: (R, Modifier.Element) -> R): R = initial
            override fun <R> foldOut(initial: R, operation: (Modifier.Element, R) -> R): R = initial
            override fun any(predicate: (Modifier.Element) -> Boolean): Boolean = false
            override fun all(predicate: (Modifier.Element) -> Boolean): Boolean = true
            override fun then(other: Modifier): Modifier { composed++; return other }
        }
        val scene = ImageComposeScene(16, 16, Density(1f)) { MaterialTheme { RailLiveDot(counting) } }
        try {
            val frames = (0..8).map { frame ->
                scene.render(frame * 150_000_000L).use { image ->
                    Bitmap.makeFromImage(image).use { bitmap -> List(16 * 16) { bitmap.getColor(it % 16, it / 16) } }
                }
            }
            assertTrue(frames.all { it[8 * 16 + 8] ushr 24 == 0xFF }, "Missing dot")
            assertTrue(frames.distinct().size > 2, "The ring does not pulse")
            assertEquals(1, composed)
        } finally {
            scene.close()
        }
    }
}
