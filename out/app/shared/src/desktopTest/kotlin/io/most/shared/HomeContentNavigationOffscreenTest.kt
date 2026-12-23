package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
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
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class HomeContentNavigationOffscreenTest {
    @Test
    fun destinationSlidesOverItsHomeOriginAndBackKeepsTheOriginAfterReorder() = runTest {
        for ((width, direction) in listOf(360 to LayoutDirection.Ltr, 1024 to LayoutDirection.Ltr, 360 to LayoutDirection.Rtl)) {
            for (origin in listOf(HomePagerPage.Inbox, HomePagerPage.Calendar, HomePagerPage.LeftRail, HomePagerPage.RightRail)) {
                val home = mutableStateOf(HomePagerState.create(profileId = "scope").open(origin))
                val screens = BackStack(Screen.Hub)
                val destination = if (HomePagerPage.isRail(origin)) Screen.HubChannel(CalendarChannel)
                    else Screen.Channel(17, "Fixture")
                val nested = Screen.Settings
                val scene = ImageComposeScene(width, 240, Density(1f), coroutineContext = coroutineContext) {
                    CompositionLocalProvider(LocalLayoutDirection provides direction) {
                        MaterialTheme {
                            NavHost(screens, singlePane = true) { screen ->
                                val active = LocalScreenActive.current
                                if (screen == Screen.Hub) {
                                    HomePager(home.value, { home.value = it }, swipeEnabled = active, desktop = width > 600) { page, selected ->
                                        val color = when (page) {
                                            HomePagerPage.Inbox -> Color.Green
                                            HomePagerPage.Calendar -> Color.Yellow
                                            else -> Color.Red
                                        }
                                        Box(Modifier.fillMaxSize().background(color).clickable(enabled = active && selected) {
                                            screens.push(destination)
                                        })
                                    }
                                } else {
                                    Box(Modifier.fillMaxSize()
                                        .background(if (screen == destination) Color.Blue else Color.Magenta)
                                        .clickable(enabled = active && screen == destination) { screens.push(nested) })
                                }
                            }
                        }
                    }
                }
                try {
                    fun frame(): Pair<Color, Color> {
                        val pixels = scene.render(testScheduler.currentTime * 1_000_000).use { image ->
                            val map = image.toComposeImageBitmap().toPixelMap()
                            map[width / 8, 120] to map[width * 7 / 8, 120]
                        }
                        advanceTimeBy(16)
                        runCurrent()
                        return pixels
                    }
                    fun settle() = repeat(25) { frame() }
                    fun tap() {
                        val x = if (screens.size == 1 && HomePagerPage.isRail(origin)) {
                            val onLeft = (origin == HomePagerPage.LeftRail) == (direction == LayoutDirection.Ltr)
                            if (onLeft) width / 8f else width * 7 / 8f
                        } else width / 2f
                        val point = Offset(x, 120f)
                        scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                        scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
                    }
                    settle()
                    val source = frame()
                    tap()
                    assertEquals(destination, screens.top.screen)
                    val states = List(25) { frame() }
                    assertTrue(states.any { (left, right) ->
                        if (direction == LayoutDirection.Ltr) left != Color.Blue && right == Color.Blue
                        else left == Color.Blue && right != Color.Blue
                    }, "Destination should enter from the trailing edge at $width, $direction, $origin")
                    assertEquals(Color.Blue to Color.Blue, frame())
                    tap()
                    settle()
                    assertEquals(nested, screens.top.screen)
                    val order = if (HomePagerPage.isRail(origin)) home.value.permanentOrder
                        else listOf(HomePagerPage.Calendar, HomePagerPage.Inbox)
                    home.value = home.value.configure(order, "scope")
                    DesktopBackActions.back()
                    settle()
                    assertEquals(destination, screens.top.screen)
                    DesktopBackActions.back()
                    val back = List(25) { frame() }
                    assertTrue(back.any { (left, right) ->
                        if (direction == LayoutDirection.Ltr) left != Color.Blue && right == Color.Blue
                        else left == Color.Blue && right != Color.Blue
                    }, "Back should uncover the origin from its leading edge")
                    assertEquals(source, frame())
                    assertEquals(origin, home.value.selected)
                    assertEquals("scope", home.value.profileId)
                    assertEquals(listOf(HomePagerPage.LeftRail) + order + HomePagerPage.RightRail, home.value.pages)
                } finally {
                    scene.close()
                }
            }
        }
    }
}
