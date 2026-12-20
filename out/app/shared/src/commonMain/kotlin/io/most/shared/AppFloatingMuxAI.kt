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
    var bounds by mutableStateOf<Rect?>(null)

    fun overlaps(visible: Rect): Boolean {
        val panel = bounds ?: return false
        return panel.width > 0 && panel.height > 0 && visible.width > 0 && visible.height > 0 &&
            panel.left < visible.right && visible.left < panel.right &&
            panel.top < visible.bottom && visible.top < panel.bottom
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

internal data class FloatingMuxDock(val right: Boolean = true, val height: Float = .6f, val tucked: Boolean = false)
internal data class FloatingMuxFrame(val x: Int, val y: Int, val width: Int, val height: Int)

internal fun FloatingMuxDock.frame(
    viewportWidth: Int, viewportHeight: Int, top: Int, handle: Int, panelWidth: Int, panelHeight: Int, expanded: Boolean,
): FloatingMuxFrame {
    val room = viewportHeight - top
    val bubble = handle.coerceAtMost(minOf(viewportWidth, room))
    val w = if (expanded) panelWidth.coerceAtMost(viewportWidth) else bubble
    val h = if (expanded) panelHeight.coerceAtMost(room) else bubble
    val anchor = top + ((room - bubble) * height.coerceIn(0f, 1f)).roundToInt()
    val y = if (expanded) (anchor + bubble - h).coerceIn(top, viewportHeight - h) else anchor
    val edge = if (right) viewportWidth - w else 0
    val tuck = if (tucked && !expanded) bubble / 2 * if (right) 1 else -1 else 0
    return FloatingMuxFrame(edge + tuck, y, w, h)
}

internal fun FloatingMuxFrame.drag(delta: Offset, width: Int, height: Int, top: Int): FloatingMuxFrame = copy(
    x = (x + delta.x).roundToInt().coerceIn(-this.width / 2, width - (this.width + 1) / 2),
    y = (y + delta.y).roundToInt().coerceIn(top, height - this.height),
)

internal fun FloatingMuxFrame.dock(viewportWidth: Int, viewportHeight: Int, top: Int): FloatingMuxDock {
    val right = x + width / 2 >= viewportWidth / 2
    val tucked = if (right) x + width > viewportWidth + width / 4 else x < -width / 4
    return FloatingMuxDock(right, ((y - top).toFloat() / (viewportHeight - top - height).coerceAtLeast(1)).coerceIn(0f, 1f), tucked)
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
        if (!enabled || !foreground) state.collapse()
    }
    if (!enabled || !foreground && state.expanded) return
    val footprint = LocalFloatingMuxAIFootprint.current
    DisposableEffect(footprint) { onDispose { footprint?.bounds = null } }
    PlatformBackHandler(enabled = state.expanded) {
        focus.clearFocus()
        state.collapse()
    }
    var right by rememberSaveable { mutableStateOf(true) }
    var height by rememberSaveable { mutableStateOf(.6f) }
    var tucked by rememberSaveable { mutableStateOf(false) }
    BoxWithConstraints(
        modifier = Modifier.fillMaxSize().safeDrawingPadding().imePadding().clipToBounds(),
        contentAlignment = AbsoluteAlignment.TopLeft,
    ) {
        val w = constraints.maxWidth
        val h = constraints.maxHeight
        if (w <= 0 || h <= 0) return@BoxWithConstraints
        val density = LocalDensity.current
        val top = with(density) { 56.dp.roundToPx() }.coerceAtMost(h / 4)
        val handle = with(density) { 52.dp.roundToPx() }
        val panelWidth = with(density) { 360.dp.roundToPx() }
        val panelHeight = with(density) { (if (state.chatOpen) 520 else 104).dp.roundToPx() }
        val dock = FloatingMuxDock(right, height, tucked)
        val origin = dock.frame(w, h, top, handle, panelWidth, panelHeight, state.expanded)
        var delta by remember(w, h, dock) { mutableStateOf(Offset.Zero) }
        val frame = if (state.expanded) origin else origin.drag(delta, w, h, top)
        val dragHandle = if (state.expanded) Modifier else Modifier.pointerInput(w, h, dock, foreground) {
            detectDragGestures(
                onDragCancel = { delta = Offset.Zero },
                onDragEnd = {
                    val next = origin.drag(delta, w, h, top).dock(w, h, top)
                    delta = Offset.Zero
                    right = next.right
                    height = next.height
                    tucked = next.tucked
                    if (foreground && dock.tucked && !next.tucked && dock.right == next.right) state.open()
                },
            ) { change, amount ->
                change.consume()
                delta += amount
            }
        }
        val reportFootprint = if (footprint == null) Modifier else Modifier.onGloballyPositioned {
            footprint.bounds = it.boundsInWindow().takeIf { bounds -> bounds.width > 0 && bounds.height > 0 }
        }
        Box(Modifier.absoluteOffset { IntOffset(frame.x, frame.y) }
            .size(with(density) { frame.width.toDp() }, with(density) { frame.height.toDp() })
            .then(reportFootprint)) {
            FloatingMuxAI(api, state, onClose = {}, handleModifier = dragHandle.fillMaxSize())
        }
    }
}
