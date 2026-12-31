package io.most.shared

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.Text
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlin.math.abs
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

class ChatTimelineJumpsOffscreenTest {
    @Test
    fun opensAtUnreadAndBothButtonsReachTheirDestinations() {
        val rowKeys = RowKeys()
        val messages = (1L..60L).map { Item(id = it, conversationId = 7L, ts = it) }
        val newestFirst = messages.asReversed()
        val pending = ImmediateChatSend("fixture-preview", ImmediateChatRoute(7L, "fixture:chat", EverythingProfileId),
            "Pending fixture", file = null, reply = null, ts = 61L)
        lateinit var list: LazyListState
        MuxOffscreenPanel.test({
            val state = rememberLazyListState()
            list = state
            val opener = rememberUnreadOpener(7L, rememberCoroutineScope())
            LaunchedEffect(opener) {
                opener.onLoaded(state, mapOf(7L to 12), { messages },
                    rowOf = { rowKeys.indexOf(UnreadDividerRowKey) })
            }
            ChatMessageTimeline(state, rememberTimeReveal(), rowKeys, opener, Modifier.fillMaxWidth().height(240.dp),
                topClearance = 16.dp, outgoing = listOf(pending)) {
                val unread = opener.mark
                itemsAroundUnreadDivider(newestFirst.size, { newestFirst[it].id },
                    unread, newestFirst.indexOfFirst { it.id == unread?.firstUnreadId }, unreadDay = null) {
                    Text("Message ${newestFirst[it].id}", Modifier.height(42.dp))
                }
            }
        }) { panel ->
            val toUnread = "Jump to new messages"
            val toLatest = "Jump to latest message"
            fun assertDividerAtTop() {
                val info = list.layoutInfo
                val divider = assertNotNull(info.visibleItemsInfo.find { it.key == UnreadDividerRowKey })
                val firstUnread = assertNotNull(info.visibleItemsInfo.find { it.key == 49L })
                assertEquals(divider.index, rowKeys.indexOf(UnreadDividerRowKey))
                assertEquals(13, divider.index, "The pending preview must contribute to every actual row index")
                assertTrue(abs(info.viewportEndOffset - info.afterContentPadding - divider.offset - divider.size) <= 1,
                    "The divider's top should meet the usable top of the viewport")
                assertEquals(divider.index - 1, firstUnread.index)
                assertFalse(panel.shows(toUnread))
            }
            assertDividerAtTop()
            assertTrue(panel.shows(toLatest))
            panel.click(toLatest)
            assertEquals(0, list.firstVisibleItemIndex)
            assertEquals(0, list.firstVisibleItemScrollOffset)
            assertFalse(panel.shows(toLatest))
            assertTrue(panel.shows(toUnread))

            list.scrollToItem(2)
            panel.frame()
            val up = assertNotNull(panel.bounds(toUnread))
            val down = assertNotNull(panel.bounds(toLatest))
            assertTrue(up.top in 28f..36f, "The up button clears the header and top inset: $up")
            assertTrue(down.bottom in 220f..228f, "The down button keeps its bottom inset: $down")
            assertTrue(abs(up.center.x - 350f) <= 1 && abs(down.center.x - 350f) <= 1,
                "Both buttons are centered at opposite ends of the timeline")
            assertTrue(up.bottom < down.top)
            panel.click(toUnread)
            assertDividerAtTop()
        }
    }
}
