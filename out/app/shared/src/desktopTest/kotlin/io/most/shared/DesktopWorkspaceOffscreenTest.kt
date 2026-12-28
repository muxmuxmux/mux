package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toComposeImageBitmap
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertSame

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class DesktopWorkspaceOffscreenTest {
    @Test
    fun choosingAChatKeepsTheFilteredListAcrossResizeBackAndSettings() = runTest {
        val filtered = Screen.HubChannel(CalendarChannel)
        val first = Screen.Channel(10, "First")
        val second = Screen.Channel(12, "Second")
        val profile = Screen.Profile(7)
        val stack = BackStack(Screen.Hub, filtered, first, profile)
        val width = mutableStateOf(1100)
        var listState: Any? = null
        val scene = ImageComposeScene(1100, 240, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                Box(Modifier.width(width.value.dp).fillMaxHeight()) {
                    NavHost(stack, singlePane = true, desktopWorkspace = true) { screen ->
                        val source = LocalWorkspaceSource.current
                        when (screen) {
                            filtered -> {
                                val state = rememberLazyListState(7, 12)
                                SideEffect { listState = state }
                                DesktopWorkspaceRail(expanded = true, editing = false, onToggle = {},
                                    rail = { Box(Modifier.fillMaxSize().background(Color.Red)) }) {
                                    Box(Modifier.fillMaxSize().background(Color.Green).clickable(enabled = source != null) {
                                        if (source != null) stack.openWorkspaceDetail(source.id, second)
                                    })
                                }
                            }
                            first, second, profile -> Box(Modifier.fillMaxSize().background(Color.Blue))
                            Screen.Settings -> Box(Modifier.fillMaxSize().background(Color.Magenta))
                            else -> Box(Modifier.fillMaxSize().background(Color.Gray))
                        }
                    }
                }
            }
        }
        try {
            fun frame() = scene.render(testScheduler.currentTime * 1_000_000L)
            fun settle() = repeat(30) {
                frame().close()
                advanceTimeBy(16)
                runCurrent()
            }
            fun expect(vararg samples: Pair<Int, Color>) = frame().use { image ->
                val pixels = image.toComposeImageBitmap().toPixelMap()
                samples.forEach { (x, color) -> assertEquals(color, pixels[x, 180], "at x=$x, width=${width.value}") }
            }
            settle()
            val originalList = listState
            val sourceId = stack.entries[1].id
            expect(30 to Color.Red, 280 to Color.Green, 900 to Color.Blue)
            val hit = Offset(280f, 180f)
            scene.sendPointerEvent(PointerEventType.Press, hit, type = PointerType.Touch)
            scene.sendPointerEvent(PointerEventType.Release, hit, type = PointerType.Touch)
            settle()
            assertEquals(listOf(Screen.Hub, filtered, second), stack.screens)
            val selected = stack.top

            width.value = 899
            settle()
            expect(30 to Color.Blue, 840 to Color.Blue)
            assertEquals(selected, stack.top)
            width.value = 900
            settle()
            expect(30 to Color.Red, 280 to Color.Green, 840 to Color.Blue)
            assertSame(originalList, listState)
            assertEquals(sourceId, stack.entries[1].id)

            stack.push(Screen.Settings)
            settle()
            expect(30 to Color.Magenta, 840 to Color.Magenta)
            DesktopBackActions.back()
            settle()
            assertEquals(selected, stack.top)
            expect(30 to Color.Red, 280 to Color.Green, 840 to Color.Blue)
            DesktopBackActions.back()
            settle()
            assertEquals(filtered, stack.top.screen)
            assertEquals(sourceId, stack.top.id)
            assertSame(originalList, listState)
        } finally {
            scene.close()
        }
    }
}
