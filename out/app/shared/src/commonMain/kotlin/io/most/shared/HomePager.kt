package io.most.shared

import androidx.compose.animation.core.animate
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.pointerHoverIcon
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs

internal data class HostedHubPage(
    val key: String,
    val chrome: HubChrome,
    val destination: Boolean = false,
    val searchOnly: Boolean = false,
)

internal val LocalHostedHubPage = compositionLocalOf<HostedHubPage?> { null }
internal val LocalHomeSidebarLabels = compositionLocalOf { 1f }

internal class HubHomeShell(
    val selected: String,
    val active: Boolean,
    val onPickChannel: (RailChannel?) -> Unit,
    val onPickView: (RailView) -> Unit,
    val content: @Composable (RailSections, @Composable () -> Unit, @Composable () -> Unit) -> Unit,
)

internal fun homeSidebarWidth(window: Dp, desktop: Boolean, editing: Boolean, expanded: Boolean = true): Dp {
    val requested = when {
        desktop -> desktopRailWidth(editing || expanded)
        editing -> 264.dp
        else -> railLabelsWidth(window)
    }
    return requested.coerceAtMost((window - RailWidth).coerceAtLeast(0.dp))
}

private fun translatedPagerPosition(page: Float, last: Int, width: Int, rail: Int): Float = when {
    page <= 1f -> (page - 1f) * rail
    page >= last - 1 -> (last - 2) * width + (page - (last - 1)) * rail
    else -> (page - 1f) * width
}

@Composable
internal fun HomePager(
    model: HomePagerState,
    onChange: (HomePagerState) -> Unit,
    swipeEnabled: Boolean,
    modifier: Modifier = Modifier,
    editing: Boolean = false,
    desktop: Boolean = platformCapabilities.resizableRail,
    content: @Composable (String, Boolean) -> Unit,
) = BoxWithConstraints(modifier.fillMaxSize().clipToBounds()) {
    var expanded by rememberSaveable { mutableStateOf(true) }
    var resizingWidth by remember { mutableStateOf<Dp?>(null) }
    val railWidth = resizingWidth?.takeIf { desktop && !editing }
        ?.coerceAtMost((maxWidth - RailWidth).coerceAtLeast(0.dp))
        ?: homeSidebarWidth(maxWidth, desktop, editing, expanded)
    val labels = if (desktop && !editing)
        ((railWidth - RailWidth) / (DesktopExpandedRailWidth - RailWidth)).coerceIn(0f, 1f) else 1f
    val density = LocalDensity.current
    val railPixels = with(density) { railWidth.roundToPx() }
    val modelNow by rememberUpdatedState(model)
    val change by rememberUpdatedState(onChange)
    val pager = rememberPagerState(model.pages.indexOf(model.selected).coerceAtLeast(0)) { modelNow.pages.size }
    val reducedMotion = rememberReducedMotion()
    val scope = rememberCoroutineScope()
    val direction = if (LocalLayoutDirection.current == LayoutDirection.Rtl) -1 else 1
    var movingByAction by remember { mutableStateOf(false) }
    var settledKey by remember { mutableStateOf(model.selected) }
    var previousPages by remember { mutableStateOf(model.pages) }
    var swipeOwner by remember { mutableStateOf<HomePagerSwipe?>(null) }
    var swipePosition by remember { mutableStateOf<Float?>(null) }

    LaunchedEffect(model) {
        val index = model.pages.indexOf(model.selected)
        if (index < 0) return@LaunchedEffect
        val oldPages = previousPages
        previousPages = model.pages
        movingByAction = true
        try {
            swipeOwner = null
            swipePosition = null
            if (model.selected != settledKey) {
                if (reducedMotion) pager.scrollToPage(index)
                else pager.animateScrollToPage(index)
            } else if (oldPages != model.pages || pager.settledPage != index) {
                pager.scrollToPage(index)
            }
            settledKey = model.selected
        } finally { movingByAction = false }
    }
    fun move(delta: Int): Boolean {
        if (!swipeEnabled) return false
        val current = modelNow
        val next = current.move(delta)
        if (next === current) return false
        change(next)
        return true
    }

    val railPixelsNow by rememberUpdatedState(railPixels)

    fun shift(plan: HomePagerSwipe, pixels: Float) {
        if (swipeOwner !== plan) return
        val origin = plan.origin
        val start = origin.pages.indexOf(origin.selected).toFloat()
        val end = origin.pages.indexOf(plan.target).toFloat()
        val pageWidth = pager.layoutInfo.pageSize
        val distance = if (HomePagerPage.isRail(plan.target) || HomePagerPage.isRail(origin.selected)) railPixelsNow else pageWidth
        swipePosition = ((swipePosition ?: start) + pixels / distance.coerceAtLeast(1)).coerceIn(minOf(start, end), maxOf(start, end))
    }

    suspend fun settle(plan: HomePagerSwipe, released: Boolean) {
        try {
            val origin = plan.origin
            if (swipeOwner !== plan || modelNow !== origin) return
            val position = swipePosition ?: return
            val oldIndex = origin.pages.indexOf(origin.selected)
            val distance = abs(position - oldIndex)
            val commit = released && distance >= 0.35f
            val page = if (commit) plan.target else origin.selected
            val index = origin.pages.indexOf(page)
            if (!reducedMotion) animate(position, index.toFloat(), animationSpec = tween(220)) { value, _ ->
                if (swipeOwner === plan) swipePosition = value
            }
            if (commit && swipeOwner === plan && modelNow === origin) {
                // Keep the absolute painted position while the pager re-anchors its laid-out pages.
                swipePosition = index.toFloat()
                pager.scrollToPage(index)
                if (swipeOwner !== plan || modelNow !== origin) return
                settledKey = page
                change(origin.commitSwipe(plan))
            }
        } finally {
            if (swipeOwner === plan) {
                swipePosition = null
                swipeOwner = null
            }
        }
    }

    // Mac Compose scroll units use a 10 dp factor. Wait for momentum to go quiet before settling
    // so one burst stays bound to the original page and cannot carry into a second page.
    val wheel = if (!desktop || !swipeEnabled) Modifier else Modifier.pointerInput(pager, direction) {
        var origin: HomePagerState? = null
        var plan: HomePagerSwipe? = null
        var idle: Job? = null
        try {
            awaitPointerEventScope {
                while (true) {
                    val event = awaitPointerEvent()
                    if (event.type != PointerEventType.Scroll || event.changes.any { it.isConsumed || it.pressed }) continue
                    val x = event.changes.sumOf { it.scrollDelta.x.toDouble() }.toFloat()
                    val y = event.changes.sumOf { it.scrollDelta.y.toDouble() }.toFloat()
                    if (abs(x) <= abs(y) * 1.25f) continue
                    if (origin == null) {
                        if (movingByAction || swipeOwner != null) continue
                        val current = modelNow
                        plan = current.planSwipe(if (x * direction > 0) 1 else -1) ?: continue
                        origin = current
                        swipeOwner = plan
                    }
                    val started = origin ?: continue
                    val action = plan ?: continue
                    if (modelNow !== started) continue
                    shift(action, x * direction * 10.dp.toPx())
                    event.changes.forEach { it.consume() }
                    idle?.cancel()
                    idle = scope.launch {
                        delay(160)
                        origin = null
                        plan = null
                        settle(action, released = true)
                    }
                }
            }
        } finally {
            val started = origin
            val action = plan
            if (started != null && action != null) {
                idle?.cancel()
                scope.launch { settle(action, released = false) }
            }
        }
    }
    val drag = if (!swipeEnabled) Modifier else Modifier.pointerInput(pager, direction) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            if ((down.type != PointerType.Mouse && down.type != PointerType.Touch) || movingByAction || swipeOwner != null) return@awaitEachGesture
            val origin = modelNow
            var horizontal = 0f
            var vertical = 0f
            var plan: HomePagerSwipe? = null
            var released = false
            try {
                while (true) {
                    val event = awaitPointerEvent()
                    val next = event.changes.firstOrNull { it.id == down.id } ?: break
                    if (next.isConsumed || modelNow !== origin || event.changes.any { it.id != down.id && it.pressed }) break
                    if (!next.pressed) {
                        released = true
                        if (plan != null) next.consume()
                        break
                    }
                    val delta = next.positionChange()
                    horizontal += delta.x
                    vertical += delta.y
                    val firstStep = plan == null
                    if (firstStep) {
                        if (abs(horizontal) < viewConfiguration.touchSlop && abs(vertical) < viewConfiguration.touchSlop) continue
                        if (abs(horizontal) <= abs(vertical) * 1.25f || movingByAction || swipeOwner != null) break
                        plan = origin.planSwipe(if (horizontal * direction < 0f) 1 else -1) ?: break
                        swipeOwner = plan
                    }
                    val action = plan ?: break
                    shift(action, -(if (firstStep) horizontal else delta.x) * direction)
                    next.consume()
                }
            } finally {
                val action = plan
                if (action != null) scope.launch { settle(action, released) }
            }
        }
    }

    HorizontalPager(
        state = pager,
        userScrollEnabled = false,
        beyondViewportPageCount = 1,
        key = { modelNow.pages.getOrNull(it) ?: "home:missing:$it" },
        modifier = Modifier.fillMaxSize().then(wheel).then(drag)
            .onPreviewKeyEvent {
                if (it.type != KeyEventType.KeyDown || !it.isAltPressed) false
                else when (it.key) {
                    Key.DirectionLeft -> move(-direction)
                    Key.DirectionRight -> move(direction)
                    else -> false
                }
            }.focusable().semantics {
                customActions = buildList {
                    if (swipeEnabled && model.planSwipe(-1) != null) add(CustomAccessibilityAction("Previous Home page") { move(-1) })
                    if (swipeEnabled && model.planSwipe(1) != null) add(CustomAccessibilityAction("Next Home page") { move(1) })
                }
            },
    ) { index ->
        val entry = modelNow.pages.getOrNull(index) ?: return@HorizontalPager
        val rail = HomePagerPage.isRail(entry)
        // The pager anchors the layout. Read the finger's position only in the paint layer so a
        // pointer frame does not recompose or remeasure the already composed pages.
        val last = modelNow.pages.lastIndex
        val modifier = Modifier.graphicsLayer {
            val width = pager.layoutInfo.pageSize
            val layoutPosition = pager.currentPage + pager.currentPageOffsetFraction
            val position = swipePosition ?: layoutPosition
            val physicalStart = when (index) {
                0 -> -railPixels
                last -> (last - 1) * width
                else -> (index - 1) * width
            }
            val virtualX = (index - layoutPosition) * width
            val actualX = physicalStart - translatedPagerPosition(position, last, width, railPixels)
            translationX = (actualX - virtualX) * direction
        }
        Box(if (rail) modifier.width(railWidth).fillMaxHeight() else modifier.fillMaxSize()) {
            val active = entry == settledKey
            if (!rail) content(entry, active)
            else {
                CompositionLocalProvider(LocalHomeSidebarLabels provides labels) { content(entry, active) }
                if (desktop && !editing && entry == model.selected) {
                    val left = index == 0
                    val resize = rememberDraggableState { pixels ->
                        val delta = with(density) { pixels.toDp() } * if (left) 1 else -1
                        resizingWidth = ((resizingWidth ?: railWidth) + delta).coerceIn(RailWidth, DesktopExpandedRailWidth)
                    }
                    fun snap() {
                        resizingWidth = null
                        expanded = !expanded
                    }
                    var focused by remember { mutableStateOf(false) }
                    Box(Modifier.align(if (left) Alignment.CenterEnd else Alignment.CenterStart)
                        .width(8.dp).fillMaxHeight()
                        .pointerHoverIcon(horizontalResizePointer)
                        .onFocusChanged { focused = it.isFocused }
                        .draggable(resize, Orientation.Horizontal, startDragImmediately = true,
                            reverseDirection = direction < 0, onDragStopped = {
                                resizingWidth?.let { expanded = it >= (RailWidth + DesktopExpandedRailWidth) / 2 }
                                resizingWidth = null
                            })
                        .onKeyEvent {
                            if (it.key != Key.Enter && it.key != Key.Spacebar) false else {
                                if (it.type == KeyEventType.KeyUp) snap()
                                true
                            }
                        }.focusable().semantics {
                            contentDescription = "Resize sidebar"
                            onClick(label = if (expanded) "Collapse sidebar" else "Expand sidebar") { snap(); true }
                        }, contentAlignment = if (left) Alignment.CenterEnd else Alignment.CenterStart) {
                        Box(Modifier.width(if (focused) 2.dp else 1.dp).fillMaxHeight().background(
                            if (focused) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.outlineVariant,
                        ))
                    }
                }
            }
        }
    }
}
