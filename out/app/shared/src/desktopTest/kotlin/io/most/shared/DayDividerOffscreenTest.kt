package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import org.jetbrains.skia.Bitmap
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class)
class DayDividerOffscreenTest {
    @Test
    fun theChatAndInboxDrawIdenticalDatesAndRules() {
        val yesterday = zoneMillis(20_000, 12, 0, localZoneId())
        val today = zoneMillis(20_001, 12, 0, localZoneId())
        assertEquals("Yesterday", friendlyDay(yesterday, today))
        assertEquals("Today", friendlyDay(today, today))
        assertEquals("Fri 4 Oct 2024", fullCalendarDay(yesterday))
        for (timestamp in listOf(yesterday, today)) {
            fun render(chat: Boolean): Bitmap {
                val scene = ImageComposeScene(320, 40, Density(1f)) {
                    MaterialTheme { DayDivider(timestamp, today, announceFullDate = chat) }
                }
                try {
                    return scene.render(0).use { Bitmap.makeFromImage(it) }
                } finally {
                    scene.close()
                }
            }
            render(false).use { inbox ->
                render(true).use { chat ->
                    assertTrue((0 until 40).any { y -> chat.getColor(290, y) ushr 24 != 0 }, "Missing rule")
                    assertTrue((0 until 40).any { y -> chat.getColor(20, y) ushr 24 != 0 }, "Missing label")
                    for (y in 0 until 40) for (x in 0 until 320) {
                        assertEquals(inbox.getColor(x, y), chat.getColor(x, y))
                    }
                }
            }
        }
    }
}
