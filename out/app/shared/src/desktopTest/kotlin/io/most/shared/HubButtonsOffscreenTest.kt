package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** The hub's floating buttons and pull-to-refresh (views.md "Hub buttons"). */
@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class HubButtonsOffscreenTest {
    private fun place(width: Int, buttons: List<HubButton>): Map<HubButton, Rect> {
        val placed = mutableMapOf<HubButton, Rect>()
        val scene = ImageComposeScene(width, 760, Density(1f)) {
            MaterialTheme {
                Scaffold(floatingActionButton = {
                    HubButtonStack(buttons, visible = true, onClick = {}, onPlaced = { b, r -> placed[b] = r })
                }) { Box(Modifier.fillMaxSize()) }
            }
        }
        try {
            scene.render(0).close()
            scene.render(1_000_000_000).close()
        } finally {
            scene.close()
        }
        return placed
    }

    @Test
    fun stackAlignsLabelledSearchAndDialPadWithoutOverlap() {
        val all = hubButtons(canDial = true)
        assertEquals(listOf(HubButton.Search, HubButton.DialPad), all)
        for (width in listOf(360, 412)) {
            val placed = place(width, all)
            assertEquals(all.toSet(), placed.keys, "every button is placed at $width dp")
            val rects = all.map { placed.getValue(it) }
            for (r in rects) {
                assertEquals(HubButtonSize.value, r.width, "width of $r at $width dp")
                assertEquals(HubButtonSize.value, r.height, "height of $r at $width dp")
                assertEquals(width - HubButtonMargin.value, r.right, "$r sits at the right edge at $width dp")
            }
            assertEquals(760 - HubButtonMargin.value, rects.first().bottom, "Search is in the bottom-right corner at $width dp")
            for ((lower, upper) in rects.zipWithNext()) {
                assertEquals(HubButtonGap.value, lower.top - upper.bottom, "the gap above $lower at $width dp")
                assertFalse(lower.overlaps(upper), "$lower and $upper overlap at $width dp")
            }
        }
    }

    @Test
    fun absentButtonsCollapseTheStack() {
        assertEquals(listOf(HubButton.Search), hubButtons(canDial = false))
        val placed = place(360, hubButtons(canDial = false))
        assertEquals(setOf(HubButton.Search), placed.keys)
        assertEquals("Search and add", HubButton.Search.label)
        assertEquals(760f - HubButtonMargin.value, placed.getValue(HubButton.Search).bottom)
    }

    @Test
    fun searchAndAddIsAnIconOnlyButton() = runTest {
        probePage(content = {
            HubButtonStack(listOf(HubButton.Search), visible = true, onClick = {})
        }) {
            assertFalse(shows("Search and add"))
        }
    }

    @Test
    fun theStackStaysAwayWhileSearchOrTheDialPadIsOpen() {
        assertTrue(hubButtonsShown(available = true, searching = false, scrolledUp = true))
        assertFalse(hubButtonsShown(available = true, searching = true, scrolledUp = true), "search and the dial pad hide the stack")
        assertFalse(hubButtonsShown(available = true, searching = false, scrolledUp = false), "scrolling down hides it")
        assertFalse(hubButtonsShown(available = false, searching = false, scrolledUp = true), "selection and other views hide it")
    }

    @Test
    fun aHiddenStackPlacesNoButtonOverTheDialPad() {
        val placed = mutableMapOf<HubButton, Rect>()
        val scene = ImageComposeScene(360, 760, Density(1f)) {
            MaterialTheme {
                Scaffold(floatingActionButton = {
                    HubButtonStack(hubButtons(canDial = true),
                        visible = hubButtonsShown(available = true, searching = true, scrolledUp = true),
                        onClick = {}, onPlaced = { b, r -> placed[b] = r })
                }) { Box(Modifier.fillMaxSize()) }
            }
        }
        try {
            scene.render(0).close()
            scene.render(1_000_000_000).close()
        } finally {
            scene.close()
        }
        assertTrue(placed.isEmpty(), "no button is placed while the dial pad is open: $placed")
    }

    @Test
    fun listKeepsRoomForTheWholeStack() {
        assertEquals(0f, hubButtonsClearance(0).value)
        assertEquals(56f * 3 + 12f * 2 + 16f * 2, hubButtonsClearance(3).value)
    }

    @Test
    fun stackHidesOnScrollDownAndReturnsOnScrollUp() {
        val hide = HubButtonsScrollHide()
        hide.onPostScroll(Offset(0f, -2f), Offset.Zero, NestedScrollSource.UserInput)
        assertTrue(hide.visible, "a small movement keeps the stack")
        hide.onPostScroll(Offset(0f, -40f), Offset.Zero, NestedScrollSource.UserInput)
        assertFalse(hide.visible, "scrolling down hides the stack")
        hide.onPostScroll(Offset(0f, 40f), Offset.Zero, NestedScrollSource.SideEffect)
        assertFalse(hide.visible, "a programmatic or inertial scroll does not change the stack")
        hide.onPostScroll(Offset(0f, 40f), Offset.Zero, NestedScrollSource.UserInput)
        assertTrue(hide.visible, "scrolling up shows it again")
    }

    @Test fun muxAIUsesItsOwnSlotAtNarrowAndWideSizesInBothDirections() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject) = JsonObject(emptyMap())
        })
        for (width in listOf(320, 1050)) {
            for (direction in LayoutDirection.entries) {
                val dock = HubMuxAIDock()
                val footprint = FloatingMuxAIFootprint()
                val placed = mutableMapOf<HubButton, Rect>()
                val shown = mutableStateOf(true)
                val state = FloatingMuxAIState()
                val scene = ImageComposeScene(width, 620, Density(1f), coroutineContext = coroutineContext) {
                    CompositionLocalProvider(LocalLayoutDirection provides direction, LocalHubMuxAIDock provides dock,
                        LocalFloatingMuxAIFootprint provides footprint) {
                        MaterialTheme {
                            Box(Modifier.fillMaxSize().padding(start = 14.dp, end = 22.dp, top = 8.dp, bottom = 28.dp)) {
                                Scaffold(floatingActionButton = {
                                    HubButtonStack(hubButtons(canDial = true), shown.value, onClick = {},
                                        onPlaced = { button, bounds -> placed[button] = bounds }, muxAIDock = dock)
                                }) { Box(Modifier.fillMaxSize()) }
                                AppFloatingMuxAI(api, enabled = true, state = state)
                            }
                        }
                    }
                }
                try {
                    fun settle() = repeat(30) {
                        scene.render(testScheduler.currentTime * 1_000_000).close()
                        advanceTimeBy(16)
                        runCurrent()
                    }
                    settle()
                    val ai = assertNotNull(footprint.bubble)
                    assertEquals(dock.bounds, ai)
                    assertEquals(HubButtonSize.value, ai.width)
                    assertEquals(620f - 28f - HubButtonMargin.value, ai.bottom)
                    assertEquals(if (direction == LayoutDirection.Ltr) width - 22f - HubButtonMargin.value
                        else 22f + HubButtonMargin.value + HubButtonSize.value, ai.right)
                    val search = placed.getValue(HubButton.Search)
                    if (direction == LayoutDirection.Ltr) assertEquals(search.right, ai.right)
                    else assertEquals(search.left, ai.left)
                    assertEquals(HubButtonGap.value, ai.top - search.bottom)
                    assertTrue(placed.values.none(ai::overlaps))
                    assertFalse(state.takeTalk())
                    shown.value = false
                    settle()
                    assertEquals(ai, footprint.bubble)
                } finally {
                    scene.close()
                }
            }
        }
    }

    @Test fun restoredListKeepsControlsUntilUserScrollAndHomeReturnRevealsThem() = runTest {
        val list = LazyListState(firstVisibleItemIndex = 12, firstVisibleItemScrollOffset = 20)
        val homeActive = mutableStateOf(true)
        val scrollTarget = mutableStateOf<Int?>(null)
        var scroll: HubButtonsScrollHide? = null
        val scene = ImageComposeScene(360, 620, Density(1f), coroutineContext = coroutineContext) {
            val hide = rememberHubButtonsScrollHide(homeActive.value, profile = "fixture", channel = null, workspaceDetail = null)
            scroll = hide
            val target = scrollTarget.value
            LaunchedEffect(target) { if (target != null) list.animateScrollToItem(target) }
            MaterialTheme {
                LazyColumn(Modifier.fillMaxSize().nestedScroll(hide), state = list) {
                    items(100) { Box(Modifier.fillMaxWidth().height(64.dp)) }
                }
            }
        }
        try {
            fun frame(count: Int = 1) = repeat(count) {
                scene.render(testScheduler.currentTime * 1_000_000).close()
                advanceTimeBy(16)
                runCurrent()
            }
            fun gesture(down: Boolean) {
                val start = if (down) 440f else 140f
                val change = if (down) -28f else 28f
                scene.sendPointerEvent(PointerEventType.Press, Offset(120f, start),
                    type = PointerType.Touch, timeMillis = testScheduler.currentTime)
                frame()
                repeat(8) { index ->
                    scene.sendPointerEvent(PointerEventType.Move, Offset(120f, start + change * (index + 1)),
                        type = PointerType.Touch, timeMillis = testScheduler.currentTime)
                    frame()
                }
                scene.sendPointerEvent(PointerEventType.Release, Offset(120f, start + change * 8),
                    type = PointerType.Touch, timeMillis = testScheduler.currentTime)
                frame()
                repeat(120) {
                    if (!list.isScrollInProgress) return
                    frame()
                }
                assertFalse(list.isScrollInProgress)
            }

            frame(4)
            assertEquals(12, list.firstVisibleItemIndex)
            assertEquals(20, list.firstVisibleItemScrollOffset)
            assertTrue(assertNotNull(scroll).visible)
            scrollTarget.value = 24
            frame(80)
            assertFalse(list.isScrollInProgress)
            assertEquals(24, list.firstVisibleItemIndex)
            assertTrue(assertNotNull(scroll).visible)
            gesture(down = true)
            assertTrue(list.firstVisibleItemIndex > 24)
            assertFalse(assertNotNull(scroll).visible)
            val savedIndex = list.firstVisibleItemIndex
            val savedOffset = list.firstVisibleItemScrollOffset
            homeActive.value = false
            frame()
            homeActive.value = true
            frame(4)
            assertTrue(assertNotNull(scroll).visible)
            assertEquals(savedIndex, list.firstVisibleItemIndex)
            assertEquals(savedOffset, list.firstVisibleItemScrollOffset)
            gesture(down = true)
            assertFalse(assertNotNull(scroll).visible)
            gesture(down = false)
            assertTrue(assertNotNull(scroll).visible)
        } finally {
            scene.close()
        }
    }

    @Test
    fun refreshRunsOnceAndEndsWhenDone() = runBlocking {
        val refresher = HubRefresher()
        val release = CompletableDeferred<Unit>()
        var runs = 0
        var reloads = 0
        refresher.start(this, refresh = { runs++; release.await() }, done = { reloads++ })
        assertTrue(refresher.refreshing)
        refresher.start(this, refresh = { runs++ }, done = { reloads++ })
        delay(20)
        assertEquals(1, runs, "a second pull while refreshing starts nothing")
        release.complete(Unit)
        withTimeout(2_000) { while (refresher.refreshing) delay(5) }
        assertEquals(1, reloads, "the hub reloads once the refresh ends")
    }

    @Test
    fun anIgnoredPullStillShowsTheSpinnerBriefly() = runBlocking {
        val refresher = HubRefresher(minimumMs = 200)
        val started = System.currentTimeMillis()
        refresher.start(this, refresh = { HubRefreshResult(debounced = true) }, done = {})
        withTimeout(2_000) { while (refresher.refreshing) delay(5) }
        assertTrue(System.currentTimeMillis() - started >= 190, "the spinner shows for its minimum")
    }

    @Test
    fun failedNetworksAreNamedOnce() {
        assertEquals(null, refreshFailureNote(null))
        assertEquals(null, refreshFailureNote(HubRefreshResult(results = listOf(RefreshResult("telegram", status = "ok"),
            RefreshResult("messenger", status = "skipped"), RefreshResult("signal", status = "running")))))
        assertEquals("${networkLabel("messenger")} couldn't refresh", refreshFailureNote(HubRefreshResult(results = listOf(
            RefreshResult("messenger", "a", "failed"), RefreshResult("messenger", "b", "failed"), RefreshResult("telegram", status = "ok")))))
        assertEquals("${networkLabel("messenger")} and ${networkLabel("signal")} couldn't refresh", refreshFailureNote(HubRefreshResult(
            results = listOf(RefreshResult("messenger", status = "failed"), RefreshResult("signal", status = "failed")))))
    }

    @Test
    fun deviceSourcesAreReadAtMostEvery30Seconds() {
        var reads = 0
        DeviceRefreshHook.refresh = { reads++ }
        try {
            DeviceRefreshHook.run(1_000_000)
            DeviceRefreshHook.run(1_010_000)
            assertEquals(1, reads, "a second pull within 30 s skips the device providers")
            DeviceRefreshHook.run(1_031_000)
            assertEquals(2, reads)
        } finally {
            DeviceRefreshHook.refresh = null
        }
    }

    @Test
    fun refreshEndsAfterItsTimeoutAndOnFailure() = runBlocking {
        val slow = HubRefresher(timeoutMs = 50)
        var reloads = 0
        slow.start(this, refresh = { awaitCancellation() }, done = { reloads++ })
        withTimeout(2_000) { while (slow.refreshing) delay(5) }
        assertEquals(1, reloads, "a refresh that never answers ends at its timeout")

        val failing = HubRefresher()
        failing.start(this, refresh = { error("offline") }, done = { reloads++ })
        withTimeout(2_000) { while (failing.refreshing) delay(5) }
        assertEquals(2, reloads, "a failed refresh ends and still reloads")
    }

    @Test
    fun aRefreshThatFailsAtOnceStillShowsTheSpinnerBriefly() = runBlocking {
        val refresher = HubRefresher(minimumMs = 200)
        val started = System.currentTimeMillis()
        refresher.start(this, refresh = { error("offline") }, done = {})
        withTimeout(2_000) { while (refresher.refreshing) delay(5) }
        assertTrue(System.currentTimeMillis() - started >= 190, "the spinner shows for its minimum")
    }
}
