package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.height
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalComposeUiApi::class)
class SuggestionCardActionsOffscreenTest {
    @Test
    fun mergeAndDismissStayOnOppositeSidesOnNarrowAndWideCards() {
        for (width in listOf(320, 800)) {
            val actions = mutableListOf<String>()
            val scene = ImageComposeScene(width, 220, Density(1f)) {
                MaterialTheme {
                    ClusterCard(
                        key = "p:fixture", heading = "Example contacts", reasons = emptyList(),
                        members = listOf(1L, 2L), memberId = { it },
                        member = { Box(Modifier.height(28.dp)) },
                        onMerge = { actions += "merge" },
                        onDismiss = { actions += "dismiss" },
                    )
                }
            }
            try {
                scene.render(0).close()
                scene.tap(Offset(20f, 114f), 16)
                scene.tap(Offset(width / 2f, 114f), 40)
                scene.tap(Offset(width - 40f, 114f), 64)
                scene.render(100_000_000).close()
                assertEquals(listOf("merge", "dismiss"), actions, "card width = $width")
            } finally {
                scene.close()
            }
        }
    }

    private fun ImageComposeScene.tap(position: Offset, millis: Long) {
        sendPointerEvent(PointerEventType.Press, position, timeMillis = millis, type = PointerType.Mouse,
            buttons = PointerButtons(isPrimaryPressed = true))
        sendPointerEvent(PointerEventType.Release, position, timeMillis = millis + 8, type = PointerType.Mouse,
            buttons = PointerButtons())
    }
}
