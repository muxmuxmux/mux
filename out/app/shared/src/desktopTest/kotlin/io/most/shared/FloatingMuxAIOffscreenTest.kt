package io.most.shared

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import java.awt.Canvas
import java.awt.event.KeyEvent as AwtKeyEvent
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class FloatingMuxAIOffscreenTest {
    @Test fun appRootHandleTypingAndBackKeepTheSameConversation() =
        exerciseAppRoot(LayoutDirection.Ltr)

    @Test fun rtlRootKeepsTheHandleOnThePhysicalRightAndClipsTheTuck() =
        exerciseAppRoot(LayoutDirection.Rtl)

    @Test fun fullWidthNativeEmailOnlyYieldsWhenItIntersectsTheAssistant() {
        val frame = FloatingMuxDock().frame(1000, 800, 56, 52, 360, 520, false)
        assertEquals(FloatingMuxFrame(948, 471, 52, 52), frame)
        val footprint = FloatingMuxAIFootprint().apply { bounds = Rect(948f, 471f, 1000f, 523f) }
        assertTrue(footprint.overlaps(Rect(0f, 380f, 1000f, 740f)))
        assertFalse(footprint.overlaps(Rect(0f, 380f, 948f, 740f)))
        assertFalse(footprint.overlaps(Rect(0f, 100f, 1000f, 471f)))
        footprint.bounds = null
        assertFalse(footprint.overlaps(Rect(0f, 380f, 1000f, 740f)))
    }

    private fun exerciseAppRoot(direction: LayoutDirection) = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            exerciseScene(direction)
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
            Dispatchers.resetMain()
        }
    }

    private fun TestScope.exerciseScene(direction: LayoutDirection) {
        val state = FloatingMuxAIState()
        val footprint = FloatingMuxAIFootprint()
        var opened = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "muxai.open" -> buildJsonObject { opened++; put("conversation_id", 42) }
                "conversation.get" -> MostJson.encodeToJsonElement(Conversation(42, network = MuxAINetwork, kind = "dm", title = MuxAIName))
                "channel.features" -> buildJsonObject { put("send", true) }
                "channel.items" -> JsonArray(emptyList())
                "prefs.get", "prefs.set", "channel.read" -> JsonObject(emptyMap())
                else -> throw CoreError("Fixture has no answer for this method")
            }
        })
        FloatingMuxAIPage.publish(null, GlobalProfileId)
        FloatingMuxAIPage.setMuxForeground(true)
        val scene = ImageComposeScene(360, 520, Density(1f), coroutineContext = coroutineContext) {
            CompositionLocalProvider(
                LocalLayoutDirection provides direction,
                LocalFloatingMuxAIFootprint provides footprint,
            ) {
                MostTheme { AppFloatingMuxAI(api, enabled = true, state = state) }
            }
        }
        try {
            fun frame() {
                scene.render(testScheduler.currentTime * 1_000_000).close()
                advanceTimeBy(16)
                runCurrent()
            }
            fun tap(x: Float, y: Float) {
                val point = Offset(x, y)
                scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
                repeat(4) { frame() }
            }

            frame()
            val dock = FloatingMuxDock()
            val handle = dock.frame(360, 520, 56, 52, 360, 104, false)
            val top = handle.y.toFloat()
            val bottom = (handle.y + handle.height).toFloat()
            assertTrue(footprint.overlaps(Rect(0f, top, 360f, bottom)))
            assertFalse(footprint.overlaps(Rect(0f, top, handle.x.toFloat(), bottom)))
            tap(handle.x + 26f, handle.y + 26f)
            assertTrue(state.expanded)
            assertFalse(state.chatOpen)
            assertFalse(state.wantsFocus)
            assertEquals(1, opened)

            // Material text field vertical placement follows configured density and insets.
            val composer = dock.frame(360, 520, 56, 52, 360, 104, true)
            assertTrue(footprint.overlaps(Rect(0f, composer.y.toFloat(), 20f, top)))
            for (y in 54..94 step 8) {
                tap(100f, composer.y + y.toFloat())
                if (state.wantsFocus) break
            }
            assertTrue(state.wantsFocus)
            val typed = AwtKeyEvent(Canvas(), AwtKeyEvent.KEY_TYPED, 160, 0, AwtKeyEvent.VK_UNDEFINED, 'x')
            assertTrue(scene.sendKeyEvent(KeyEvent(Key.Unknown, KeyEventType.Unknown, 'x'.code, nativeEvent = typed)))
            repeat(4) { frame() }
            assertTrue(state.chatOpen)

            assertEquals(1, opened)
            DesktopBackActions.back()
            repeat(4) { frame() }
            assertFalse(state.expanded)
            assertFalse(state.wantsFocus)

            if (direction == LayoutDirection.Rtl) {
                val y = handle.y + 26f
                tap(26f, y)
                assertFalse(state.expanded, "RTL must not move the physical right handle to the left")
                scene.sendPointerEvent(PointerEventType.Press, Offset(315f, y), type = PointerType.Touch)
                for (x in listOf(334f, 346f, 359f)) {
                    scene.sendPointerEvent(PointerEventType.Move, Offset(x, y), type = PointerType.Touch)
                    frame()
                }
                scene.sendPointerEvent(PointerEventType.Release, Offset(359f, y), type = PointerType.Touch)
                repeat(4) { frame() }
                tap(320f, y)
                assertFalse(state.expanded, "Only the visible half of the tucked handle should accept input")
                tap(347f, y)
            } else {
                tap(handle.x + 26f, handle.y + 26f)
            }
            assertTrue(state.expanded)
            FloatingMuxAIPage.setMuxForeground(false)
            repeat(4) { frame() }
            assertFalse(state.expanded)
        } finally {
            scene.close()
            assertNull(footprint.bounds)
        }
    }
}
