package io.most.shared

import androidx.compose.foundation.gestures.scrollBy
import androidx.compose.foundation.interaction.DragInteraction
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

// Opening a timeline at its unread divider (views.md "Message bubbles"): the channel view, the
// person view and merged groups.

/**
 * Where the unread messages start in a timeline that may mix conversations: the oldest of the last
 * [unreadBy] incoming messages of each conversation. Null when nothing is unread.
 */
fun unreadMarkOf(items: List<Item>, unreadBy: Map<Long, Int>): UnreadMark? {
    var first: Item? = null
    var total = 0
    for ((conv, n) in unreadBy) {
        if (n <= 0) continue
        total += n
        val start = items.filter { it.conversationId == conv && !it.fromMe }.takeLast(n).firstOrNull() ?: continue
        if (first == null || start.ts < first.ts || (start.ts == first.ts && start.id < first.id)) first = start
    }
    return first?.let { UnreadMark(it.id, total) }
}

/** Whether the loaded items hold fewer incoming messages of some conversation than it has unread. */
fun unreadBeyondPage(items: List<Item>, unreadBy: Map<Long, Int>): Boolean =
    unreadBy.any { (conv, n) -> n > 0 && items.count { it.conversationId == conv && !it.fromMe } < n }

/**
 * The unread divider of one opening of a screen. The first load with unread counts fixes it: it
 * pages back until the first unread message is loaded, then scrolls so the divider sits at the top.
 * The mark stays while the screen stays open, even after the chat is marked read.
 */
class UnreadOpener internal constructor(private val scope: CoroutineScope) {
    var mark by mutableStateOf<UnreadMark?>(null)
        private set
    private var opened = false

    /**
     * Call after every load, before marking read. [loadOlder] loads one older page and returns false
     * when there is none; [rowOf] is the list row of the divider (or of the row that holds it).
     */
    suspend fun onLoaded(
        listState: LazyListState,
        unreadBy: Map<Long, Int>,
        items: () -> List<Item>,
        loadOlder: suspend () -> Boolean,
        rowOf: (UnreadMark) -> Int,
    ) {
        if (opened) return
        opened = true
        var pages = 0
        while (unreadBeyondPage(items(), unreadBy) && pages < 20 && loadOlder()) pages++
        val m = unreadMarkOf(items(), unreadBy) ?: return
        mark = m
        scope.launch { listState.openAtRow(rowOf(m)) }
    }
}

@Composable
fun rememberUnreadOpener(key: Any?, scope: CoroutineScope): UnreadOpener = remember(key) { UnreadOpener(scope) }

/**
 * Scrolls a reverse-layout list so row [row] sits at the top of the viewport, with newer rows below
 * it, or as far up as the content allows. It waits until the row exists, then keeps it there while
 * pictures and emails take their final size, for [settleMs] after the last change, until the user
 * drags the list.
 */
suspend fun LazyListState.openAtRow(row: Int, settleMs: Long = 1500) {
    withTimeoutOrNull(3_000) { snapshotFlow { layoutInfo.totalItemsCount }.first { it > row } } ?: return
    suspend fun place() {
        scrollToItem(row)
        val info = layoutInfo
        val viewport = info.viewportEndOffset - info.viewportStartOffset
        val size = info.visibleItemsInfo.firstOrNull { it.index == row }?.size ?: return
        // In a reverse layout, scrolling backwards brings newer rows in below and moves the row up.
        if (viewport > size) scrollBy(-(viewport - size).toFloat())
    }
    place()
    coroutineScope {
        var userMoved = false
        val watcher = launch {
            interactionSource.interactions.first { it is DragInteraction.Start }
            userMoved = true
        }
        while (!userMoved) {
            val changed = withTimeoutOrNull(settleMs) {
                snapshotFlow { layoutInfo.visibleItemsInfo.map { it.key to it.size } }.drop(1).first()
            } ?: break
            if (!userMoved && changed.isNotEmpty()) place()
        }
        watcher.cancel()
    }
}
