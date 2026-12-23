package io.most.shared

import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.absoluteOffset
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.AbsoluteAlignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.math.roundToInt

internal val LocalFloatingMuxAIPreference = compositionLocalOf<FloatingMuxAIPreference?> { null }

// Native views share window coordinates with Compose but sit above its painted layers.
internal val LocalFloatingMuxAIFootprint = compositionLocalOf<FloatingMuxAIFootprint?> { null }

internal class FloatingMuxAIFootprint {
    var bubble by mutableStateOf<Rect?>(null)
    var panel by mutableStateOf<Rect?>(null)

    fun overlaps(visible: Rect): Boolean = visible.width > 0 && visible.height > 0 &&
        sequenceOf(bubble, panel).filterNotNull().any {
            it.width > 0 && it.height > 0 && it.left < visible.right && visible.left < it.right &&
                it.top < visible.bottom && visible.top < it.bottom
        }
}

internal const val FloatingMuxAIPrefKey = "muxai.floating_in_app"

internal class FloatingMuxAIPreference(
    private val api: Api,
    private val scope: CoroutineScope,
    private val previouslyEnabled: Boolean,
) {
    var enabled by mutableStateOf(false)
        private set
    var ready by mutableStateOf(false)
        private set
    var saving by mutableStateOf(false)
        private set
    var error by mutableStateOf<String?>(null)
        private set

    private var loading = false

    suspend fun load() {
        if (ready || loading) return
        loading = true
        error = null
        try {
            val prefs = api.client.call("prefs.get", buildJsonObject { put("conversation_id", 0) }) as? JsonObject
                ?: error("Expected a settings object")
            enabled = floatingMuxAIEnabled(prefs, previouslyEnabled)
                ?: error("Invalid Floating Mux AI setting")
            ready = true
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = "Couldn’t read the Floating Mux AI setting."
        } finally {
            loading = false
        }
    }

    fun retry() { scope.launch { load() } }

    fun updateEnabled(value: Boolean) {
        if (!ready || saving || value == enabled) return
        saving = true
        error = null
        scope.launch {
            try {
                api.setPref(key = FloatingMuxAIPrefKey, value = value.toString())
                enabled = value
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = "Couldn’t save Floating Mux AI."
            } finally {
                saving = false
            }
        }
    }
}

internal fun floatingMuxAIEnabled(prefs: JsonObject, previouslyEnabled: Boolean): Boolean? {
    val saved = prefs[FloatingMuxAIPrefKey] ?: return previouslyEnabled
    return (saved as? JsonPrimitive)?.takeIf { it.isString }?.content?.toBooleanStrictOrNull()
}

@Composable
internal fun rememberFloatingMuxAIPreference(api: Api, previouslyEnabled: Boolean): FloatingMuxAIPreference {
    val scope = rememberCoroutineScope()
    val setting = remember(api, previouslyEnabled) { FloatingMuxAIPreference(api, scope, previouslyEnabled) }
    LaunchedEffect(setting) { setting.load() }
    return setting
}

internal data class FloatingMuxDock(val right: Boolean = true, val height: Float = .75f)
internal data class FloatingMuxFrame(val x: Int, val y: Int, val width: Int, val height: Int) {
    val bottom: Int get() = y + height
    val right: Int get() = x + width
}

internal fun FloatingMuxDock.bubble(
    width: Int, height: Int, top: Int, handle: Int, gap: Int,
): FloatingMuxFrame {
    val size = handle.coerceAtMost(minOf(width, height - top) - gap * 2).coerceAtLeast(0)
    val anchor = top + gap + ((height - top - size - gap * 2) * this.height.coerceIn(0f, 1f)).roundToInt()
    return FloatingMuxFrame(if (right) width - gap - size else gap, anchor, size, size)
}

internal fun FloatingMuxDock.panel(
    bubble: FloatingMuxFrame, width: Int, height: Int, top: Int, gap: Int,
    desiredWidth: Int, desiredHeight: Int, minimumSideWidth: Int,
): FloatingMuxFrame? {
    val viewport = height - top - gap * 2
    val leftWidth = bubble.x - gap * 2
    val rightWidth = width - bubble.right - gap * 2
    if (maxOf(leftWidth, rightWidth) >= minimumSideWidth) {
        val placeLeft = if (right) leftWidth >= minimumSideWidth else rightWidth < minimumSideWidth
        val w = minOf(desiredWidth, if (placeLeft) leftWidth else rightWidth)
        val h = minOf(desiredHeight, viewport)
        if (h <= 0) return null
        val y = (bubble.bottom - h).coerceIn(top + gap, height - gap - h)
        return FloatingMuxFrame(if (placeLeft) bubble.x - gap - w else bubble.right + gap, y, w, h)
    }
    val above = bubble.y - top - gap * 2
    val belowStart = maxOf(top, bubble.bottom) + gap
    val below = height - belowStart - gap
    val h = minOf(desiredHeight, maxOf(above, below))
    val w = minOf(desiredWidth, width - gap * 2)
    if (h <= 0 || w <= 0) return null
    return FloatingMuxFrame(if (right) width - gap - w else gap,
        if (above >= below) bubble.y - gap - h else belowStart, w, h)
}

internal fun FloatingMuxFrame.drag(delta: Offset, width: Int, height: Int, top: Int, gap: Int): FloatingMuxFrame = copy(
    x = (x + delta.x).roundToInt().coerceIn(gap, width - this.width - gap),
    y = (y + delta.y).roundToInt().coerceIn(top + gap, height - this.height - gap),
)

internal fun FloatingMuxFrame.dock(viewportWidth: Int, viewportHeight: Int, top: Int, gap: Int): FloatingMuxDock =
    FloatingMuxDock(x + width / 2 >= viewportWidth / 2,
        ((y - top - gap).toFloat() / (viewportHeight - top - height - gap * 2).coerceAtLeast(1)).coerceIn(0f, 1f))

internal fun hubMuxAIFrame(bounds: Rect, viewport: Offset, width: Int, height: Int): FloatingMuxFrame? {
    val x = (bounds.left - viewport.x).roundToInt()
    val y = (bounds.top - viewport.y).roundToInt()
    val w = bounds.width.roundToInt()
    val h = bounds.height.roundToInt()
    return FloatingMuxFrame(x, y, w, h).takeIf {
        w > 0 && h > 0 && x >= 0 && y >= 0 && it.right <= width && it.bottom <= height
    }
}

@Composable
internal fun AppFloatingMuxAI(
    api: Api,
    enabled: Boolean,
    state: FloatingMuxAIState = remember(api) { FloatingMuxAIState() },
) {
    val foreground by FloatingMuxAIPage.foreground.collectAsState()
    val focus = LocalFocusManager.current
    // The window can remain visible while unfocused, but its draft/recorder surface closes.
    LaunchedEffect(enabled, foreground) {
        if (!enabled || !foreground) {
            if (state.expanded) focus.clearFocus()
            state.collapse()
        }
    }
    if (!enabled) return
    val footprint = LocalFloatingMuxAIFootprint.current
    val hubDock = LocalHubMuxAIDock.current
    var viewportOrigin by remember { mutableStateOf<Offset?>(null) }
    DisposableEffect(footprint) {
        onDispose {
            footprint?.bubble = null
            footprint?.panel = null
        }
    }
    PlatformBackHandler(enabled = state.expanded) {
        focus.clearFocus()
        state.collapse()
    }
    var right by rememberSaveable { mutableStateOf(true) }
    var height by rememberSaveable { mutableStateOf(.75f) }
    Box(Modifier.fillMaxSize().safeDrawingPadding().imePadding()) {
        BoxWithConstraints(
            modifier = Modifier.fillMaxSize().clipToBounds().onGloballyPositioned { viewportOrigin = it.positionInWindow() },
            contentAlignment = AbsoluteAlignment.TopLeft,
        ) {
            val w = constraints.maxWidth
            val h = constraints.maxHeight
            if (w <= 0 || h <= 0) return@BoxWithConstraints
            val density = LocalDensity.current
            val top = with(density) { 56.dp.roundToPx() }.coerceAtMost(h / 4)
            val gap = with(density) { 8.dp.roundToPx() }.coerceAtMost(minOf(w, h - top) / 4)
            val dock = FloatingMuxDock(right, height)
            val hubBounds = hubDock?.bounds
            val viewport = viewportOrigin
            val hubFrame = if (hubBounds != null && viewport != null) hubMuxAIFrame(hubBounds, viewport, w, h) else null
            val origin = dock.bubble(w, h, top, with(density) { HubButtonSize.roundToPx() }, gap)
            if (origin.width <= 0) return@BoxWithConstraints
            var delta by remember(w, h, dock, hubFrame != null) { mutableStateOf(Offset.Zero) }
            val frame = hubFrame ?: origin.drag(delta, w, h, top, gap)
            val panelDock = if (hubFrame == null) dock else dock.copy(right = hubFrame.x + hubFrame.width / 2 >= w / 2)
            val onBrowser = hubDock?.browser == true
            val compactBrowser = onBrowser && w < with(density) { 700.dp.roundToPx() }
            val browserTop = hubDock?.browserContentTop
            val panelTop = if (onBrowser && browserTop != null && viewport != null) {
                maxOf(top, (browserTop - viewport.y).roundToInt()).coerceAtMost(h)
            } else top
            val panelHeight = with(density) { 540.dp.roundToPx() }
            val panel = if (state.expanded && foreground) panelDock.panel(
                frame, w, h, panelTop, gap,
                with(density) { 380.dp.roundToPx() },
                if (compactBrowser) panelHeight.coerceAtMost((h - panelTop) / 2) else panelHeight,
                if (compactBrowser) w else with(density) { 300.dp.roundToPx() },
            ) else null
            val dragHandle = if (state.expanded || hubFrame != null) Modifier else Modifier.pointerInput(w, h, dock) {
                detectDragGestures(
                    onDragCancel = { delta = Offset.Zero },
                    onDragEnd = {
                        val next = origin.drag(delta, w, h, top, gap).dock(w, h, top, gap)
                        delta = Offset.Zero
                        right = next.right
                        height = next.height
                    },
                ) { change, amount ->
                    change.consume()
                    delta += amount
                }
            }
            fun position(box: FloatingMuxFrame): Modifier = Modifier.absoluteOffset { IntOffset(box.x, box.y) }
                .size(with(density) { box.width.toDp() }, with(density) { box.height.toDp() })
            if (panel != null) {
                Box(position(panel).onGloballyPositioned { footprint?.panel = it.boundsInWindow() }) {
                    FloatingMuxAI(api, state, onClose = {})
                }
            }
            DisposableEffect(footprint, panel != null) {
                onDispose { footprint?.panel = null }
            }
            Box(position(frame).onGloballyPositioned { footprint?.bubble = it.boundsInWindow() }) {
                FloatingMuxAIButton(expanded = state.expanded,
                    action = {
                        if (state.expanded) {
                            focus.clearFocus()
                            state.collapse()
                        } else if (foreground) state.open()
                    },
                    modifier = dragHandle.fillMaxSize(),
                )
            }
        }
    }
}
