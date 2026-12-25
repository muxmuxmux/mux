package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.pointerInput

/** Observe mouse hover without claiming input from map taps, drags, or zoom. */
@Composable
internal fun Modifier.mapMouseHover(type: PointerEventType, onHover: (Offset) -> Unit): Modifier {
    val latestHover = rememberUpdatedState(onHover)
    return pointerInput(type) {
        awaitPointerEventScope {
            while (true) {
                val event = awaitPointerEvent()
                if (event.type != type) continue
                event.changes.firstOrNull { it.type == PointerType.Mouse && !it.pressed }?.let { change ->
                    latestHover.value(change.position)
                }
            }
        }
    }
}
