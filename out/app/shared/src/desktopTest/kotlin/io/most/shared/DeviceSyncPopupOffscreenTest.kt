package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toComposeImageBitmap
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class DeviceSyncPopupOffscreenTest {
    @Test
    fun popupDimsOnlyItsSettingsPaneAndDismissesAtItsEdge() = runTest {
        var opened by mutableStateOf(true)
        val scene = ImageComposeScene(500, 440, Density(1f), coroutineContext = coroutineContext) {
            MaterialTheme {
                Box(Modifier.fillMaxSize().background(Color.Blue), contentAlignment = Alignment.Center) {
                    Box(Modifier.size(width = 340.dp, height = 300.dp).background(Color.White)) {
                        if (opened) DeviceSyncPopup(onDismiss = { opened = false }, title = "Remove paired device?",
                            content = { Text("Existing chats stay on this device.") },
                            actions = { TextButton(onClick = { opened = false }) { Text("Cancel") } })
                    }
                }
            }
        }
        var time = 0L
        fun frame() = scene.render((time++ * 16) * 1_000_000L)
        fun tap(x: Float, y: Float) {
            val at = Offset(x, y)
            scene.sendPointerEvent(PointerEventType.Press, at, timeMillis = time * 16, type = PointerType.Mouse,
                buttons = PointerButtons(isPrimaryPressed = true))
            scene.sendPointerEvent(PointerEventType.Release, at, timeMillis = time * 16 + 12,
                type = PointerType.Mouse, buttons = PointerButtons())
            frame().close()
            runCurrent()
        }
        try {
            frame().close()
            runCurrent()
            frame().use { image ->
                val pixels = image.toComposeImageBitmap().toPixelMap()
                assertEquals(Color.Blue, pixels[20, 20])
                assertNotEquals(Color.White, pixels[88, 120])
            }
            tap(20f, 20f)
            assertTrue(opened)
            tap(250f, 220f)
            assertTrue(opened)
            tap(88f, 120f)
            assertFalse(opened)
        } finally {
            scene.close()
        }
    }
}
