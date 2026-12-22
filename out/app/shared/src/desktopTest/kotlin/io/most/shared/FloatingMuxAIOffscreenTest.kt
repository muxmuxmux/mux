package io.most.shared

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.IntSize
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
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class FloatingMuxAIOffscreenTest {
    @Test fun appRootBubbleOpensTheChatAndRemainsVisible() =
        exerciseAppRoot(LayoutDirection.Ltr)

    @Test fun rtlRootKeepsTheBubbleOnThePhysicalRight() =
        exerciseAppRoot(LayoutDirection.Rtl)

    @Test fun fullWidthNativeEmailOnlyYieldsWhenItIntersectsTheAssistant() {
        val footprint = FloatingMuxAIFootprint().apply { bubble = Rect(948f, 471f, 1000f, 523f) }
        assertTrue(footprint.overlaps(Rect(0f, 380f, 1000f, 740f)))
        assertFalse(footprint.overlaps(Rect(0f, 380f, 948f, 740f)))
        assertFalse(footprint.overlaps(Rect(0f, 100f, 1000f, 471f)))
        footprint.bubble = null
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
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
            yield(this@descendants)
            children.forEach { yieldAll(it.descendants()) }
        }
        fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
        fun launcherCount(label: String) = nodes().count {
            label in it.config.getOrNull(SemanticsProperties.ContentDescription).orEmpty()
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 520),
            coroutineContext = coroutineContext, platformContext = platform)
        val surface = Surface.makeRasterN32Premul(360, 520)
        scene.setContent {
            CompositionLocalProvider(
                LocalLayoutDirection provides direction,
                LocalFloatingMuxAIFootprint provides footprint,
            ) {
                MostTheme { AppFloatingMuxAI(api, enabled = true, state = state) }
            }
        }
        try {
            fun frame() {
                scene.render(surface.canvas.asComposeCanvas(), testScheduler.currentTime * 1_000_000)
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
            val bubble = assertNotNull(footprint.bubble)
            assertEquals(1, launcherCount("Open Mux AI"))
            tap(bubble.center.x, bubble.center.y)
            assertTrue(state.expanded)
            assertTrue(state.chatOpen)
            assertFalse(state.wantsFocus)
            assertFalse(state.takeTalk())
            assertEquals(1, opened)
            assertEquals(1, launcherCount("Close Mux AI"))
            assertTrue(nodes().flatMap { it.config.getOrNull(SemanticsProperties.Text).orEmpty().asSequence() }
                .none { it.text == "Talk" || it.text == "Talk unavailable" || it.text == "Close" })
            val panel = assertNotNull(footprint.panel)
            assertTrue(panel.bottom < bubble.top)
            assertEquals(bubble, footprint.bubble)
            assertTrue(footprint.overlaps(panel))
            assertTrue(footprint.overlaps(bubble))

            DesktopBackActions.back()
            repeat(4) { frame() }
            assertFalse(state.expanded)
            assertFalse(state.wantsFocus)
            assertNull(footprint.panel)
            assertEquals(bubble, footprint.bubble)

            if (direction == LayoutDirection.Rtl) {
                tap(26f, bubble.center.y)
                assertFalse(state.expanded)
            }
            tap(bubble.center.x, bubble.center.y)
            assertTrue(state.expanded)
            tap(bubble.center.x, bubble.center.y)
            assertFalse(state.expanded)
            tap(bubble.center.x, bubble.center.y)
            FloatingMuxAIPage.setMuxForeground(false)
            repeat(4) { frame() }
            assertFalse(state.expanded)
            assertEquals(bubble, footprint.bubble)
        } finally {
            scene.close()
            surface.close()
            assertNull(footprint.bubble)
            assertNull(footprint.panel)
        }
    }
}
