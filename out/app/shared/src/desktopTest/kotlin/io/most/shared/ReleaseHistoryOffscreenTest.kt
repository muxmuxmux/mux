package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.jetbrains.skia.Bitmap
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ReleaseHistoryOffscreenTest {
    @Test
    fun aNarrowChangelogShowsItsDateAndOnlyOneDividerForNewEntries() {
        val history = ReleaseHistory(listOf(
            ReleaseNote(ReleaseVersion(1, 0, 97), listOf("New release"), archived = false, date = "2026-12-18"),
            ReleaseNote(ReleaseVersion(1, 0, 96), listOf("Older release"), archived = false, date = "2026-12-17"),
        ))
        val width = 280
        val height = 410
        fun render(openedThrough: String?): Pair<Int, Boolean> {
            val scene = ImageComposeScene(width, height, Density(1f, 1.5f)) {
                val progress = ReleaseHistoryProgress(read = { openedThrough }, save = {})
                MaterialTheme(colorScheme = lightColorScheme(outlineVariant = Color.Magenta, onSurfaceVariant = Color.Green)) {
                    CompositionLocalProvider(LocalScreenActive provides false) {
                        ReleaseHistoryScreen(history, openedThrough, progress, onBack = {})
                    }
                }
            }
            try {
                return scene.render(0).use { image ->
                    Bitmap.makeFromImage(image).use { bitmap ->
                        val dividerLines = (0 until height).count { y ->
                            (0 until width).count { x -> bitmap.getColor(x, y) == 0xffff00ff.toInt() } > width * 2 / 3
                        }
                        val hasDateAtRight = (0 until height).any { y ->
                            (width / 2 until width).any { x -> bitmap.getColor(x, y) == 0xff00ff00.toInt() }
                        }
                        dividerLines to hasDateAtRight
                    }
                }
            } finally {
                scene.close()
            }
        }
        val (dividerLines, hasDateAtRight) = render("1.0.96")
        assertEquals(1, dividerLines)
        assertTrue(hasDateAtRight)
        assertEquals(0, render("1.0.97").first)
        assertEquals(0, render(null).first)
    }

    @Test
    fun theLatestVersionBecomesReadOnlyWhenTheActiveScreenDisplaysIt() = runTest {
        val active = mutableStateOf(false)
        var saved: String? = null
        val progress = ReleaseHistoryProgress(read = { saved }, save = { saved = it })
        val history = ReleaseHistory(listOf(ReleaseNote(ReleaseVersion(1, 0, 94), listOf("A fixture release"), archived = false)))
        val scene = ImageComposeScene(360, 440, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                CompositionLocalProvider(LocalScreenActive provides active.value) {
                    ReleaseHistoryScreen(history, openedThrough = null, progress = progress, onBack = {})
                }
            }
        }
        try {
            fun frames() = repeat(5) {
                runCurrent()
                scene.render(testScheduler.currentTime * 1_000_000).close()
                advanceTimeBy(16)
            }
            assertNull(saved)
            frames()
            assertNull(saved)
            active.value = true
            frames()
            assertEquals("1.0.94", saved)
        } finally {
            scene.close()
        }
    }
}
