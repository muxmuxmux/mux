package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

@Composable
internal fun ChatThreadBody(insets: PaddingValues, acceptsFileDrop: Boolean = true, content: @Composable ColumnScope.() -> Unit) {
    val pane = Modifier.padding(insets).fillMaxSize().imePadding()
    if (platformCapabilities.macSystemSources && acceptsFileDrop) {
        val fileDrop = remember { ChatFileDropHost() }
        CompositionLocalProvider(LocalChatFileDrop provides fileDrop) {
            Column(pane.then(chatFileDropModifier(fileDrop)), content = content)
        }
    } else {
        Column(pane, content = content)
    }
}

@Composable
internal fun ChatHistoryProgress(description: String = "Loading messages") {
    LinearProgressIndicator(Modifier.fillMaxWidth().height(2.dp).semantics { contentDescription = description })
}

/** The newest message is next to the composer, with the same gutters for every chat thread. */
@Composable
internal fun ChatMessageTimeline(
    state: LazyListState, reveal: TimeReveal, modifier: Modifier = Modifier, topClearance: Dp = 0.dp,
    bottomClearance: Dp = 0.dp, content: LazyListScope.() -> Unit,
) {
    LazyColumn(
        state = state,
        reverseLayout = true,
        contentPadding = PaddingValues(bottom = 10.dp + bottomClearance, top = topClearance),
        modifier = modifier.padding(horizontal = 8.dp).swipeToRevealTimes(reveal),
        verticalArrangement = Arrangement.spacedBy(4.dp),
        content = content,
    )
}

@Composable
internal fun ChatMessageTimeline(
    state: LazyListState, reveal: TimeReveal, rowKeys: RowKeys, opener: UnreadOpener,
    modifier: Modifier = Modifier, topClearance: Dp = 0.dp,
    outgoing: List<ImmediateChatSend> = emptyList(), dismissOutgoing: (ImmediateChatSend) -> Unit = {},
    content: KeyedRows.() -> Unit,
) {
    val preserveScroll = remember(opener) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput && available.y != 0f) opener.keepUserPosition()
                return Offset.Zero
            }
        }
    }
    Box(modifier.nestedScroll(preserveScroll)) {
        ChatMessageTimeline(state, reveal, Modifier.fillMaxSize(), topClearance = topClearance) {
            keyedRows(rowKeys) {
                outgoing.forEach { entry ->
                    item(key = entry.nativeId) { ImmediateSendBubble(entry) { dismissOutgoing(entry) } }
                }
                content()
            }
        }
        ChatTimelineJumpButtons(state, rowKeys, opener, Modifier.align(Alignment.BottomCenter).padding(bottom = 12.dp))
    }
}
