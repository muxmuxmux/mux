package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.jetbrains.skia.Bitmap
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertSame
import kotlin.test.assertNull

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class EmailReaderNavigationOffscreenTest {
    @Test
    fun samePaneRetainsTimelineWithAndWithoutSidebar() = runTest {
        for (width in listOf(390, 1100)) {
            val chat = Screen.Channel(15, "Synthetic chat")
            val stack = BackStack(Screen.Hub, chat)
            lateinit var timeline: LazyListState
            lateinit var route: MuxPageRoute
            val selectedEmail = MuxAIPageContext(MuxAIPage.Email, conversationId = 15, itemId = 5)
            val scene = ImageComposeScene(width, 260, Density(1f), coroutineContext = coroutineContext) {
                MaterialTheme {
                    val currentRoute = remember(stack.top.id) { MuxPageRoute() }
                    SideEffect { route = currentRoute }
                    CompositionLocalProvider(LocalMuxPageRoute provides currentRoute) {
                        NavHost(stack) { screen ->
                            when (screen) {
                                Screen.Hub -> Box(Modifier.fillMaxSize().background(Color.Red))
                                chat -> {
                                    val open = checkNotNull(LocalOpenEmailReader.current)
                                    val state = rememberLazyListState(20, 7)
                                    SideEffect { timeline = state }
                                    Column(Modifier.fillMaxSize().background(Color.Green)) {
                                        TextButton(onClick = {
                                            open { back ->
                                                Column(Modifier.fillMaxSize().background(Color.Blue)) {
                                                    BackIconButton(back)
                                                    ReportMuxPageSelection(MuxAIPagePreview(selectedEmail, "Synthetic email"))
                                                    SelectablePlainEmailBody("Synthetic email body", "", itemId = 5)
                                                }
                                            }
                                        }) { Text("Open email") }
                                        LazyColumn(state = state) {
                                            items(50) { Box(Modifier.width(40.dp).height(30.dp)) }
                                        }
                                    }
                                }
                                else -> error("Reader belongs to NavHost")
                            }
                        }
                    }
                }
            }
            try {
                fun settle() {
                    repeat(64) {
                        scene.render(testScheduler.currentTime * 1_000_000).close()
                        advanceTimeBy(20)
                        runCurrent()
                    }
                }
                fun pixel(x: Int, argb: Int) {
                    scene.render(testScheduler.currentTime * 1_000_000).use { image ->
                        Bitmap.makeFromImage(image).use { assertEquals(argb, it.getColor(x, 220)) }
                    }
                }
                fun click(x: Float, y: Float) {
                    scene.sendPointerEvent(PointerEventType.Press, Offset(x, y), type = PointerType.Mouse,
                        buttons = PointerButtons(isPrimaryPressed = true))
                    scene.sendPointerEvent(PointerEventType.Release, Offset(x, y), type = PointerType.Mouse,
                        buttons = PointerButtons())
                }

                settle()
                val originalTimeline = timeline
                val paneStart = hubPaneWidth(width.dp, desktop = true)?.value ?: 0f
                pixel(width - 15, 0xff00ff00.toInt())
                click(paneStart + 24, 22f)
                settle()
                assertEquals(Screen.EmailReader, stack.top.screen)
                assertEquals(selectedEmail, route.selection()?.context)
                assertEquals(listOf(Screen.Hub, chat), BackStack.restore(stack.save())?.screens)
                pixel(width - 15, 0xff0000ff.toInt())
                if (paneStart > 0f) pixel(15, 0xffff0000.toInt())
                if (paneStart > 0f) DesktopBackActions.back() else click(24f, 22f)
                settle()
                assertEquals(chat, stack.top.screen)
                assertNull(route.selection(), "Back must clear the reader's current item")
                pixel(width - 15, 0xff00ff00.toInt())
                assertSame(originalTimeline, timeline)
                assertEquals(20, timeline.firstVisibleItemIndex)
                assertEquals(7, timeline.firstVisibleItemScrollOffset)
            } finally {
                scene.close()
            }
        }
    }
}
