package io.most.shared

import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyItemScope
import androidx.compose.foundation.lazy.LazyListLayoutInfo
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.material3.Icon
import androidx.compose.material3.SmallFloatingActionButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

/** Indices grow toward older messages because the list uses reverse layout. */
internal fun LazyListLayoutInfo.unreadDividerAboveViewport(dividerIndex: Int): Boolean {
    if (dividerIndex !in 0 until totalItemsCount) return false
    val newestEdge = viewportStartOffset + beforeContentPadding
    val oldestEdge = viewportEndOffset - afterContentPadding
    val oldestVisible = visibleItemsInfo.lastOrNull {
        it.size > 0 && it.offset < oldestEdge && it.offset + it.size > newestEdge
    } ?: return false
    return dividerIndex > oldestVisible.index
}

@Composable
internal fun BoxScope.ChatTimelineJumpButtons(
    state: LazyListState, rowKeys: RowKeys, opener: UnreadOpener, topClearance: Dp,
) {
    val unreadAbove by remember(state, rowKeys, opener) {
        derivedStateOf {
            opener.mark != null && state.layoutInfo.unreadDividerAboveViewport(rowKeys.indexOf(UnreadDividerRowKey))
        }
    }
    if (!LocalScreenActive.current) return
    val inset = 12.dp
    if (unreadAbove) {
        SmallFloatingActionButton(onClick = { opener.jumpToDivider(state, rowKeys) },
            modifier = Modifier.align(Alignment.TopCenter).padding(top = topClearance + inset)) {
            Icon(MenuGlyphs.ArrowUp, "Jump to new messages", Modifier.size(20.dp))
        }
    }
    if (state.canScrollBackward) {
        SmallFloatingActionButton(onClick = { opener.jumpToLatest(state) },
            modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = inset)) {
            Icon(MenuGlyphs.ArrowDown, "Jump to latest message", Modifier.size(20.dp))
        }
    }
}

/** Keeps the divider in its own keyed row between the first unread bubble and its day label. */
internal fun KeyedRows.itemsAroundUnreadDivider(
    count: Int, key: (Int) -> Any, unread: UnreadMark?, unreadIndex: Int, unreadDay: Long?,
    message: @Composable LazyItemScope.(Int) -> Unit,
) {
    fun rows(start: Int, end: Int) {
        if (start < end) items(end - start, key = { key(start + it) }) { message(start + it) }
    }
    if (unread == null || unreadIndex !in 0 until count) {
        rows(0, count)
        return
    }
    rows(0, unreadIndex + 1)
    item(UnreadDividerRowKey) { UnreadDivider(unread.count) }
    if (unreadDay != null) item("unread-day:${key(unreadIndex)}") { ChatDayDivider(unreadDay) }
    rows(unreadIndex + 1, count)
}
