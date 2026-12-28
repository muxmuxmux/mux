package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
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
class BrowserChromeOffscreenTest {
    @Test fun launcherTabsAndViewportAreStableAtDesktopAndPortraitWidths() = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            for (width in listOf(360, 414, 960)) {
                for (direction in LayoutDirection.entries) exercise(width, direction)
            }
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
            Dispatchers.resetMain()
        }
    }

    private fun TestScope.exercise(width: Int, direction: LayoutDirection) {
        val state = FloatingMuxAIState()
        val dock = HubMuxAIDock()
        val footprint = FloatingMuxAIFootprint()
        val stack = BackStack(Screen.Hub)
        val workspace = BrowserWorkspace { FixtureBrowserEngine() }
        var viewport: Rect? = null
        var mounts = 0
        var opened = 0
        var pageClicks = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "muxai.open" -> buildJsonObject { opened++; put("conversation_id", 42) }
                "conversation.get" -> MostJson.encodeToJsonElement(
                    Conversation(42, network = MuxAINetwork, kind = "dm", title = MuxAIName),
                )
                "channel.features" -> buildJsonObject { put("send", true) }
                "channel.items" -> JsonArray(emptyList())
                else -> JsonObject(emptyMap())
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
        fun SemanticsNode.labelled(label: String) = label in config.getOrNull(SemanticsProperties.ContentDescription).orEmpty() ||
            config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == label }
        fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
        fun node(label: String) = assertNotNull(nodes().firstOrNull { it.labelled(label) }, label)
        val height = 700
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, height),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(width, height).use { surface ->
                fun settle() = repeat(26) {
                    scene.render(surface.canvas.asComposeCanvas(), testScheduler.currentTime * 1_000_000)
                    advanceTimeBy(16)
                    runCurrent()
                }
                fun tap(point: Offset) {
                    scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                    scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
                    settle()
                }
                scene.setContent {
                    CompositionLocalProvider(LocalLayoutDirection provides direction, LocalHubMuxAIDock provides dock,
                        LocalFloatingMuxAIFootprint provides footprint) {
                        MostTheme {
                            Box(Modifier.fillMaxSize()) {
                                NavHost(stack, singlePane = true) { screen ->
                                    if (screen == Screen.Browser) {
                                        BrowserScreen(workspace, LocalScreenActive.current, onBack = { stack.pop() }, onShare = state::open,
                                            pageContent = { engine, modifier ->
                                                DisposableEffect(engine) {
                                                    mounts++
                                                    onDispose {}
                                                }
                                                Box(modifier.onGloballyPositioned { viewport = it.boundsInWindow() }
                                                    .clickable { pageClicks++ })
                                            })
                                    } else {
                                        Box(Modifier.width(140.dp).fillMaxHeight()) {
                                            ChannelRail(emptyList(), selected = null, unread = { 0 }, onPick = {}, onAddAccount = {},
                                                labelFraction = 1f, onOpenView = { if (it == RailView.Browser) stack.push(Screen.Browser) })
                                        }
                                    }
                                }
                                AppFloatingMuxAI(api, enabled = true, state)
                            }
                        }
                    }
                }
                settle()
                tap(node("Browser").boundsInRoot.center)
                assertEquals(Screen.Browser, stack.top.screen)
                val tab = assertNotNull(workspace.selected)
                val content = assertNotNull(viewport)
                assertEquals("", tab.page.url)
                assertEquals(1, mounts, "Mount the blank tab before its native URL becomes visible")
                val bubble = assertNotNull(footprint.bubble)
                assertTrue(bubble.bottom <= content.top)
                val add = node("New browser tab").boundsInRoot
                assertTrue(add.left >= 0 && add.right <= width)
                val engine = tab.engine as FixtureBrowserEngine
                engine.page.value = BrowserPage(url = "https://fixtures.example.com/first", title = "First")
                settle()
                assertEquals(content, viewport)
                val address = node("Web address").boundsInRoot
                val firstPill = assertNotNull(nodes().firstOrNull { candidate ->
                    candidate.config.getOrNull(SemanticsProperties.IsTraversalGroup) == true &&
                        candidate.descendants().any { it.labelled("Close First") } &&
                        candidate.descendants().any { it.config.getOrNull(SemanticsProperties.Selected) == true }
                })
                assertTrue(firstPill.boundsInRoot.contains(node("Close First").boundsInRoot.center))
                repeat(3) { workspace.addTab() }
                workspace.select(tab)
                settle()
                assertEquals(add, node("New browser tab").boundsInRoot)
                assertNotNull(node("Open in browser"))
                val beforeLoadMounts = mounts
                engine.page.value = engine.page.value.copy(loading = true)
                settle()
                assertEquals(address, node("Web address").boundsInRoot)
                assertEquals(content, viewport)
                engine.page.value = engine.page.value.copy(loading = false, url = "https://fixtures.example.com/redirected")
                settle()
                assertEquals(address, node("Web address").boundsInRoot)
                assertEquals(content, viewport)
                assertEquals(beforeLoadMounts, mounts)

                tap(bubble.center)
                assertTrue(state.expanded && state.chatOpen)
                assertFalse(state.wantsFocus)
                assertFalse(state.takeTalk())
                assertEquals(bubble, footprint.bubble)
                val panel = assertNotNull(footprint.panel)
                assertTrue(panel.top >= content.top && !panel.overlaps(address))
                val exposed = assertNotNull(macBrowserViewport(content, listOf(bubble, panel)))
                assertTrue(exposed.height >= 160f && exposed.width >= 160f)
                tap(exposed.center)
                assertEquals(1, pageClicks)
                tap(bubble.center)
                assertFalse(state.expanded)
                assertNull(footprint.panel)
                assertEquals(content, viewport)

                state.openFromNavigation(42)
                settle()
                assertEquals(42L, state.navigationConversation)
                val beforeSwitch = opened
                workspace.select(workspace.tabs.last())
                settle()
                assertEquals(42L, state.navigationConversation)
                assertEquals(beforeSwitch, opened)
                assertTrue(state.expanded)
                DesktopBackActions.back()
                settle()
                assertFalse(state.expanded)
                assertEquals(Screen.Browser, stack.top.screen)
            }
        } finally {
            scene.close()
        }
    }

    private class FixtureBrowserEngine : BrowserEngine {
        override val page = mutableStateOf(BrowserPage())
        override fun load(url: String) = Unit
        override fun back() = Unit
        override fun forward() = Unit
        override fun reload() = Unit
        override fun scroll(direction: Int) = Unit
        override fun stop() = Unit
        override suspend fun evaluate(script: String): String? = null
        override fun close() = Unit
    }
}
