package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

@Composable
internal fun ChatThreadBody(insets: PaddingValues, content: @Composable ColumnScope.() -> Unit) {
    Column(Modifier.padding(insets).fillMaxSize().imePadding(), content = content)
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
