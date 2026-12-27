package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toComposeImageBitmap
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.layout.layout
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals

private const val DesktopRailWidthPx = 152

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class HomePagerOffscreenTest {
    @Test
    fun mountedHomePagesShareOneRailCountRefreshAcrossSwipesAndScopeChanges() = runTest {
        val width = 360
        val model = mutableStateOf(HomePagerState.create(profileId = "fixture-home"))
        val shareCounts = mutableStateOf(true)
        val observed = mutableMapOf<String, RailCounts>()
        val requests = mutableMapOf<Triple<String, Boolean, String>, Int>()
        val coreEvents = MutableSharedFlow<JsonObject>()
        var gate: CompletableDeferred<Unit>? = null
        var nextCount = 1
        val privacy = IncognitoState.privacy
        val foreground = AppForeground.visible.value
        val api = Api(object : CoreClient {
            override val events = coreEvents
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                val scope = Triple(params.getValue("profile_id").jsonPrimitive.content, IncognitoState.on, method)
                requests[scope] = requests.getOrElse(scope) { 0 } + 1
                return when (method) {
                    "hub.threads", "scheduled.list" -> JsonArray(emptyList())
                    "requests.list" -> {
                        gate?.await()
                        JsonObject(mapOf("count" to JsonPrimitive(nextCount)))
                    }
                    else -> error("Unexpected Core method $method")
                }
            }
        })
        val scene = ImageComposeScene(width, 240, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                val home = model.value
                val counts = rememberRailCounts(api, home.profileId)
                val shared = HomeRailCounts(api, home.profileId, IncognitoState.on, counts).takeIf { shareCounts.value }
                CompositionLocalProvider(LocalHomeRailCounts provides shared) {
                    HomePager(home, { model.value = it }, swipeEnabled = true, desktop = false) { page, _ ->
                        if (!HomePagerPage.isRail(page)) {
                            val current = if (page == HomePagerPage.Inbox) counts.value
                                else rememberRailCounts(api, home.profileId).value
                            SideEffect { observed[page] = current }
                        }
                        Box(Modifier.fillMaxSize())
                    }
                }
            }
        }
        try {
            AppForeground.set(true)
            IncognitoState.privacy = privacy.copy(incognito = false)
            fun frames(count: Int = 12) = repeat(count) {
                scene.render(testScheduler.currentTime * 1_000_000).close()
                advanceTimeBy(16)
                runCurrent()
            }
            fun swipe(to: Float) {
                fun event(type: PointerEventType, x: Float, down: Boolean) {
                    scene.sendPointerEvent(type, Offset(x, 120f), type = PointerType.Touch,
                        buttons = PointerButtons(isPrimaryPressed = down), timeMillis = testScheduler.currentTime)
                    frames(2)
                }
                event(PointerEventType.Press, 260f, true)
                event(PointerEventType.Move, to, true)
                event(PointerEventType.Release, to, false)
                frames(28)
            }
            fun assertRound(profile: String, incognito: Boolean, times: Int) {
                for (method in listOf("hub.threads", "scheduled.list", "requests.list")) {
                    assertEquals(times, requests[Triple(profile, incognito, method)], method)
                }
            }
            fun assertMountedCounts(value: Int) {
                assertEquals(value, observed.getValue(HomePagerPage.Inbox).requests)
                assertEquals(value, observed.getValue(HomePagerPage.Calendar).requests)
            }

            frames()
            assertMountedCounts(1)
            assertRound("fixture-home", false, 1)
            swipe(220f)
            assertEquals(HomePagerPage.Inbox, model.value.selected)
            swipe(60f)
            assertEquals(HomePagerPage.Calendar, model.value.selected)
            assertRound("fixture-home", false, 1)

            nextCount = 2
            coreEvents.emit(JsonObject(mapOf("type" to JsonPrimitive("requests.changed"))))
            advanceTimeBy(2_001)
            frames()
            assertRound("fixture-home", false, 2)
            assertMountedCounts(2)

            val newProfile = CompletableDeferred<Unit>()
            gate = newProfile
            nextCount = 3
            model.value = model.value.configure(model.value.permanentOrder, "fixture-other")
            frames()
            assertMountedCounts(0)
            newProfile.complete(Unit)
            frames()
            assertRound("fixture-other", false, 1)
            assertMountedCounts(3)

            val privateScope = CompletableDeferred<Unit>()
            gate = privateScope
            nextCount = 4
            IncognitoState.privacy = privacy.copy(incognito = true)
            frames()
            assertMountedCounts(0)
            privateScope.complete(Unit)
            frames()
            assertRound("fixture-other", true, 1)
            assertMountedCounts(4)

            // Without the Home scope, each mounted Hub has the same independent reads as before.
            shareCounts.value = false
            gate = null
            model.value = model.value.configure(model.value.permanentOrder, "fixture-unshared")
            frames()
            assertRound("fixture-unshared", true, 2)
        } finally {
            scene.close()
            IncognitoState.privacy = privacy
            AppForeground.set(foreground)
        }
    }

    @Test
    fun unpressedHorizontalScrollTracksEdgesAndMomentumCommitsOnlyOnce() = runTest {
        for (width in listOf(360, 1024)) {
            val model = mutableStateOf(HomePagerState.create().open(HomePagerPage.LeftRail))
            var commits = 0
            val scene = ImageComposeScene(width, 240, Density(1f), coroutineContext = coroutineContext) {
                MaterialTheme {
                    HomePager(model.value, { model.value = it; commits++ }, swipeEnabled = true, desktop = true) { page, _ ->
                        Box(Modifier.fillMaxSize().background(if (HomePagerPage.isRail(page)) Color.Red else Color.Green))
                    }
                }
            }
            try {
                fun frame() {
                    scene.render(testScheduler.currentTime * 1_000_000).close()
                    advanceTimeBy(16)
                    runCurrent()
                }
                fun settle() = repeat(65) { frame() }
                fun scroll(x: Float, y: Float = 0f) {
                    scene.sendPointerEvent(PointerEventType.Scroll, Offset(width / 2f, 120f),
                        scrollDelta = Offset(x, y), type = PointerType.Mouse, timeMillis = testScheduler.currentTime)
                    frame()
                }
                fun pixel(x: Int): Color = scene.render(testScheduler.currentTime * 1_000_000).use {
                    it.toComposeImageBitmap().toPixelMap()[x, 120]
                }
                settle()
                scroll(1f, 12f)
                settle()
                assertEquals(0, commits)
                assertEquals(Color.Red, pixel(DesktopRailWidthPx - 10))
                val shiftedRailWidth = DesktopRailWidthPx - 30
                scroll(3f)
                assertEquals(Color.Red, pixel(shiftedRailWidth - 4))
                assertEquals(Color.Green, pixel(shiftedRailWidth + 4))
                repeat(14) { scroll(2f) }
                settle()
                assertEquals(HomePagerPage.Inbox, model.value.selected)
                assertEquals(1, commits)
                model.value = model.value.open(HomePagerPage.RightRail)
                settle()
                scroll(-3f)
                assertEquals(Color.Green, pixel(width - shiftedRailWidth - 4))
                assertEquals(Color.Red, pixel(width - shiftedRailWidth + 4))
                repeat(14) { scroll(-2f) }
                settle()
                assertEquals(HomePagerPage.Calendar, model.value.selected)
                assertEquals(2, commits)
            } finally { scene.close() }
        }
    }

    @Test
    fun dragMovesPaintWithoutInterruptingSelectedPageOrMeasuringNeighbors() = runTest {
        val width = 360
        val model = mutableStateOf(HomePagerState.create())
        val activeTransitions = mutableListOf<String>()
        var measures = 0
        val scene = ImageComposeScene(width, 240, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                HomePager(model.value, { model.value = it }, swipeEnabled = true, desktop = false) { page, active ->
                    DisposableEffect(page, active) {
                        if (active) activeTransitions += "active:$page"
                        onDispose { if (active) activeTransitions += "inactive:$page" }
                    }
                    Box(Modifier.fillMaxSize().layout { measurable, constraints ->
                        measures++
                        val child = measurable.measure(constraints)
                        layout(child.width, child.height) { child.place(0, 0) }
                    }.background(if (page == HomePagerPage.Calendar) Color.Blue else Color.Green))
                }
            }
        }
        try {
            fun frame(): Color {
                val result = scene.render(testScheduler.currentTime * 1_000_000).use {
                    it.toComposeImageBitmap().toPixelMap()[width - 5, 120]
                }
                advanceTimeBy(16)
                runCurrent()
                return result
            }
            fun event(type: PointerEventType, x: Float, down: Boolean) {
                scene.sendPointerEvent(type, Offset(x, 120f), type = PointerType.Touch,
                    buttons = PointerButtons(isPrimaryPressed = down), timeMillis = testScheduler.currentTime)
                runCurrent()
            }
            repeat(12) { frame() }
            assertEquals(listOf("active:${HomePagerPage.Inbox}"), activeTransitions)
            assertEquals(Color.Green, frame())
            val settledMeasures = measures

            event(PointerEventType.Press, 250f, true)
            event(PointerEventType.Move, 222f, true)
            assertEquals(Color.Blue, frame())
            event(PointerEventType.Move, 197f, true)
            assertEquals(Color.Blue, frame())
            assertEquals(listOf("active:${HomePagerPage.Inbox}"), activeTransitions)
            assertEquals(settledMeasures, measures, "pointer movement should only move paint layers")

            event(PointerEventType.Release, 197f, false)
            repeat(28) { frame() }
            assertEquals(Color.Green, frame())
            assertEquals(HomePagerPage.Inbox, model.value.selected)
            assertEquals(listOf("active:${HomePagerPage.Inbox}"), activeTransitions)
        } finally { scene.close() }
    }

    @Test
    fun sidewaysPointerMovesFullPagesAndCancelsShortDrags() = runTest {
        for ((width, desktop) in listOf(360 to false, 1024 to true)) {
            val rail = if (desktop) DesktopRailWidthPx else 180
            val model = mutableStateOf(HomePagerState.create())
            val sizes = mutableMapOf<String, Int>()
            var clicked: String? = null
            val scene = ImageComposeScene(width, 240, Density(1f), coroutineContext = coroutineContext) {
                MaterialTheme {
                    HomePager(model.value, { model.value = it }, swipeEnabled = true, desktop = desktop) { page, _ ->
                        Box(Modifier.fillMaxSize().onSizeChanged { sizes[page] = it.width }.background(
                            if (HomePagerPage.isRail(page)) Color.Red else Color.Green)
                            .clickable(indication = null, interactionSource = null) { clicked = page })
                    }
                }
            }
            try {
                fun frame() {
                    scene.render(testScheduler.currentTime * 1_000_000).close()
                    advanceTimeBy(16)
                    runCurrent()
                }
                fun settle() = repeat(65) { frame() }
                fun event(type: PointerEventType, x: Float, down: Boolean, pointer: PointerType = PointerType.Touch) {
                    scene.sendPointerEvent(type, Offset(x, 120f), type = pointer,
                        buttons = PointerButtons(isPrimaryPressed = down), timeMillis = testScheduler.currentTime)
                    repeat(3) { frame() }
                }
                fun gesture(from: Float, to: Float, pointer: PointerType = PointerType.Touch) {
                    event(PointerEventType.Press, from * width, true, pointer)
                    for (step in 1..10)
                        event(PointerEventType.Move, (from + (to - from) * step / 10) * width, true, pointer)
                    event(PointerEventType.Release, to * width, false, pointer)
                    settle()
                }
                fun pixel(x: Int): Color = scene.render(testScheduler.currentTime * 1_000_000).use {
                    it.toComposeImageBitmap().toPixelMap()[x, 120]
                }
                settle()
                gesture(.85f, .15f)
                assertEquals(HomePagerPage.Calendar, model.value.selected)
                assertEquals(width, sizes[HomePagerPage.Calendar])
                gesture(.55f, .50f)
                assertEquals(HomePagerPage.Calendar, model.value.selected)
                gesture(.15f, .85f)
                assertEquals(HomePagerPage.Inbox, model.value.selected)
                assertEquals(width, sizes[HomePagerPage.Inbox])
                gesture(.15f, .85f, PointerType.Mouse)
                assertEquals(HomePagerPage.LeftRail, model.value.selected)
                assertEquals(rail, sizes[HomePagerPage.LeftRail])
                assertEquals(Color.Red, pixel(rail - if (desktop) 2 else 1))
                assertEquals(Color.Green, pixel(rail))
                assertEquals(Color.Green, pixel(width - 1))
                assertEquals(width, sizes[HomePagerPage.Inbox])
                event(PointerEventType.Press, 50f, true)
                event(PointerEventType.Release, 50f, false)
                assertEquals(HomePagerPage.LeftRail, clicked)
                for (pointer in listOf(PointerType.Touch, PointerType.Mouse)) {
                    event(PointerEventType.Press, 100f, true, pointer)
                    event(PointerEventType.Move, 80f, true, pointer)
                    assertEquals(Color.Red, pixel(rail - 23))
                    assertEquals(Color.Green, pixel(rail - 17))
                    event(PointerEventType.Release, 80f, false, pointer)
                    settle()
                    assertEquals(HomePagerPage.LeftRail, model.value.selected)
                    assertEquals(Color.Green, pixel(rail))
                }
                model.value = model.value.open(HomePagerPage.Calendar)
                settle()
                gesture(.8f, .1f)
                assertEquals(HomePagerPage.RightRail, model.value.selected)
                assertEquals(rail, sizes[HomePagerPage.RightRail])
                assertEquals(width, sizes[HomePagerPage.Calendar])
                assertEquals(Color.Green, pixel(width - rail - 1))
                assertEquals(Color.Red, pixel(width - rail + if (desktop) 1 else 0))
                assertEquals(Color.Red, pixel(width - 1))
                event(PointerEventType.Press, width - 50f, true)
                event(PointerEventType.Release, width - 50f, false)
                assertEquals(HomePagerPage.RightRail, clicked)
                if (desktop) {
                    val edge = width - rail + 3f
                    event(PointerEventType.Press, edge, true, PointerType.Mouse)
                    event(PointerEventType.Move, edge + 90, true, PointerType.Mouse)
                    event(PointerEventType.Release, edge + 90, false, PointerType.Mouse)
                    settle()
                    assertEquals(64, sizes[HomePagerPage.RightRail])
                    assertEquals(width, sizes[HomePagerPage.Calendar])
                    assertEquals(HomePagerPage.RightRail, model.value.selected)
                }
            } finally { scene.close() }
        }
    }
}
