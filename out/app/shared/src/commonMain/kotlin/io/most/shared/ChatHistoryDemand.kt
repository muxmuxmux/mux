package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.unit.Velocity

internal const val ChannelHistoryPage = 50
internal const val MergedHistoryPage = 60

/** The query asks for one extra cached row to detect exhaustion without another gesture. */
internal fun <T> List<T>.historyPage(size: Int): List<T> = takeLast(size)

/** A single pointer gesture can request one earlier page, even if the list changes under it. */
internal class ChatHistoryDemand {
    private var armed = false
    private var older = false
    private var requested = false

    fun begin() {
        armed = true
        older = false
        requested = false
    }

    fun scroll(delta: Float, atOldest: Boolean): Boolean {
        if (!armed || delta == 0f) return false
        older = delta > 0f
        return older && claim(atOldest)
    }

    fun finish(atOldest: Boolean): Boolean {
        val load = armed && older && claim(atOldest)
        armed = false
        return load
    }

    private fun claim(atOldest: Boolean): Boolean {
        if (!atOldest || requested) return false
        requested = true
        return true
    }
}

/** Reverse-layout timelines move toward their oldest edge on a positive vertical gesture. */
@Composable
internal fun Modifier.loadEarlierOnScroll(list: LazyListState, onEarlier: () -> Unit): Modifier {
    val request by rememberUpdatedState(onEarlier)
    val demand = remember(list) { ChatHistoryDemand() }
    val nested = remember(list, demand) {
        object : NestedScrollConnection {
            private fun atOldest() = !list.canScrollForward && list.layoutInfo.visibleItemsInfo.isNotEmpty()

            override fun onPostScroll(consumed: Offset, available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput && demand.scroll(consumed.y + available.y, atOldest())) request()
                return Offset.Zero
            }

            override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
                if (demand.finish(atOldest())) request()
                return Velocity.Zero
            }
        }
    }
    return pointerInput(demand) {
        awaitPointerEventScope {
            var pressed = false
            var lastWheel: Long? = null
            while (true) {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                val down = event.changes.any { it.pressed }
                if (down && !pressed) {
                    demand.begin()
                    lastWheel = null
                } else if (event.type == PointerEventType.Scroll) {
                    val time = event.changes.maxOfOrNull { it.uptimeMillis } ?: continue
                    if (lastWheel?.let { time - it > 180 } != false) demand.begin()
                    lastWheel = time
                }
                pressed = down
            }
        }
    }.nestedScroll(nested)
}

@Composable
internal fun EarlierMessagesButton(loading: Boolean, failed: Boolean, onClick: () -> Unit) {
    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
        TextButton(onClick = onClick, enabled = !loading) {
            Text(when {
                loading -> "Loading earlier messages…"
                failed -> "Retry earlier messages"
                else -> "Load earlier messages"
            })
        }
    }
}
