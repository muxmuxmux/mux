package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ChatHistoryDemandOffscreenTest {
    @Test
    fun programmaticTopAndAContinuedDragCannotCascadePages() = runTest {
        val count = mutableIntStateOf(MergedHistoryPage)
        val park = mutableIntStateOf(0)
        var pages = 0
        val scene = ImageComposeScene(360, 300, Density(1f), coroutineContext = coroutineContext) {
            val state = rememberLazyListState()
            LaunchedEffect(park.intValue) {
                if (park.intValue > 0) state.scrollToItem(count.intValue - 1)
            }
            LazyColumn(state = state, reverseLayout = true, modifier = Modifier.fillMaxSize().loadEarlierOnScroll(state) {
                pages++
                count.intValue += MergedHistoryPage
            }) {
                items((600 downTo 601 - count.intValue).toList(), key = { it }) {
                    Box(Modifier.fillMaxWidth().height(4.dp))
                }
            }
        }
        try {
            fun frames(n: Int = 8) = repeat(n) {
                scene.render(testScheduler.currentTime * 1_000_000).close()
                advanceTimeBy(16)
                runCurrent()
            }
            fun event(type: PointerEventType, y: Float) {
                scene.sendPointerEvent(type, Offset(180f, y), type = PointerType.Touch,
                    timeMillis = testScheduler.currentTime)
                frames()
            }
            frames()
            assertEquals(0, pages)
            park.intValue++
            frames()
            assertEquals(0, pages)
            event(PointerEventType.Press, 12f)
            for (y in 32..292 step 20) event(PointerEventType.Move, y.toFloat())
            frames(40)
            assertEquals(1, pages)
            event(PointerEventType.Release, 292f)
            frames(40)
            assertEquals(1, pages)

            park.intValue++
            frames()
            assertEquals(1, pages)
            event(PointerEventType.Press, 32f)
            event(PointerEventType.Move, 85f)
            event(PointerEventType.Release, 85f)
            frames(40)
            assertEquals(2, pages)
        } finally { scene.close() }
    }
}
