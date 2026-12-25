package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class)
class HubUnreadBadgeOffscreenTest {
    @Test
    fun badgeChangesKeepThePreviewRowAndItsNeighborInPlaceAtBothFontSizes() {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): Nothing = error("Unexpected Core method $method")
        })
        for ((width, density) in listOf(360 to Density(1f), 252 to Density(1.25f, 1.65f))) {
            val chat = mutableStateOf(Thread("one", title = "Alice", preview = "A fictional message with a long preview"))
            var rowHeight = 0
            var nextRowTop = 0f
            val scene = ImageComposeScene(width, 400, density) {
                MaterialTheme {
                    Column {
                        HubThreadRowContent(chat.value, api, Modifier.fillMaxWidth().onGloballyPositioned { rowHeight = it.size.height })
                        Box(Modifier.fillMaxWidth().height(40.dp).onGloballyPositioned { nextRowTop = it.positionInRoot().y })
                    }
                }
            }
            try {
                scene.render(0).close()
                val baseline = rowHeight to nextRowTop
                assertTrue(rowHeight > 0)
                for ((index, badge) in listOf(1 to false, 27 to false, 12345 to true, 0 to true, 0 to false).withIndex()) {
                    val (count, mention) = badge
                    chat.value = chat.value.copy(unreadCount = count, unreadMention = mention)
                    scene.render((index + 1L) * 16_000_000L).close()
                    assertEquals(baseline, rowHeight to nextRowTop, "width=$width count=$count mention=$mention")
                }
            } finally {
                scene.close()
            }
        }
    }
}
