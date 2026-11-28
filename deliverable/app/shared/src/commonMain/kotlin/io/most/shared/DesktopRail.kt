package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

internal val RailResizeHandleWidth = 20.dp
private val MinimumHubListWidth = 200.dp
private val MaximumRailWidth = 220.dp

internal fun desktopRailWidth(preferred: Dp, available: Dp): Dp =
    if (preferred <= 0.dp) 0.dp else preferred.coerceIn(
        RailWidth,
        (available - MinimumHubListWidth - RailResizeHandleWidth).coerceIn(RailWidth, MaximumRailWidth),
    )

internal fun settledDesktopRailWidth(dragWidth: Dp, available: Dp): Dp =
    if (dragWidth < RailWidth / 2) 0.dp else desktopRailWidth(dragWidth, available)

internal class DesktopRailState(
    private val preferred: MutableState<Float>,
    private val savedWidth: MutableState<Float>,
    private val available: () -> Dp,
) {
    private var dragWidth by mutableFloatStateOf(Float.NaN)
    val width: Dp get() = desktopRailWidth(
        if (dragWidth.isNaN()) preferred.value.dp else dragWidth.dp,
        available(),
    )
    val labels: Float get() = ((width - RailWidth) / (120.dp - RailWidth)).coerceIn(0f, 1f)

    fun begin() { dragWidth = width.value }
    fun drag(delta: Dp) {
        val maximum = desktopRailWidth(MaximumRailWidth, available()).value
        dragWidth = (dragWidth + delta.value).coerceIn(0f, maximum)
    }
    fun settle() {
        val target = settledDesktopRailWidth(dragWidth.dp, available())
        if (target > 0.dp) savedWidth.value = target.value
        preferred.value = target.value
        dragWidth = Float.NaN
    }
    fun toggle() {
        if (width == 0.dp) preferred.value = savedWidth.value
        else {
            savedWidth.value = preferred.value
            preferred.value = 0f
        }
    }
}

@Composable
internal fun rememberDesktopRail(available: Dp): DesktopRailState {
    val preferred = rememberSaveable { mutableStateOf(RailWidth.value) }
    val savedWidth = rememberSaveable { mutableStateOf(RailWidth.value) }
    val current by rememberUpdatedState(available)
    return remember { DesktopRailState(preferred, savedWidth) { current } }
}

@Composable
internal fun DesktopRailHandle(rail: DesktopRailState) {
    val density = LocalDensity.current
    val drag = rememberDraggableState { px -> rail.drag(with(density) { px.toDp() }) }
    val hidden = rail.width == 0.dp
    val label = if (hidden) "Show sidebar" else "Hide sidebar"
    Box(
        Modifier.fillMaxSize()
            .draggable(drag, Orientation.Horizontal, onDragStarted = { rail.begin() }, onDragStopped = { rail.settle() })
            .clickable(role = Role.Button, onClickLabel = label, onClick = rail::toggle)
            .background(MaterialTheme.colorScheme.surfaceContainer),
    ) {
        Icon(
            SettingsGlyphs.Chevron, contentDescription = label,
            modifier = Modifier.align(Alignment.TopCenter).size(16.dp).rotate(if (hidden) 0f else 180f),
            tint = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Box(
            Modifier.align(Alignment.Center).width(2.dp).height(30.dp)
                .background(MaterialTheme.colorScheme.outlineVariant),
        )
    }
}
