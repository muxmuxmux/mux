package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
import java.awt.image.BufferedImage
import java.nio.file.Files
import javax.imageio.ImageIO
import kotlin.test.Test
import kotlin.test.assertEquals

@OptIn(ExperimentalComposeUiApi::class)
class ContactPhotoCropOffscreenTest {
    @Test
    fun wideShortCropKeepsSaveReachableAndDisablesRepeatedSubmit() {
        val input = Files.createTempFile("avatar-ui-fixture", ".png").toFile()
        try {
            ImageIO.write(BufferedImage(80, 60, BufferedImage.TYPE_INT_RGB), "png", input)
            val submitted = mutableListOf<CropRect>()
            val busy = mutableStateOf(false)
            val scene = ImageComposeScene(800, 320, Density(1f)) {
                MaterialTheme {
                    CropPhoto(Cropping(input.path), "Alice", busy.value, null, onCancel = {}, onSave = {
                        submitted += it
                        busy.value = true
                    })
                }
            }
            try {
                // Allow the real asynchronous decoder to complete before tapping the crop controls.
                val deadline = System.nanoTime() + 10_000_000_000L
                var frame = 0L
                while (submitted.isEmpty() && System.nanoTime() < deadline) {
                    scene.render(frame * 16_000_000).close()
                    scene.tapAt(Offset(439f, 280f), frame * 16)
                    java.lang.Thread.sleep(5)
                    frame++
                }
                scene.render((frame + 10) * 16_000_000).close()
                scene.tapAt(Offset(439f, 280f), (frame + 11) * 16)
                assertEquals(1, submitted.size)
            } finally {
                scene.close()
            }
        } finally {
            input.delete()
        }
    }

    private fun ImageComposeScene.tapAt(target: Offset, millis: Long) {
        sendPointerEvent(PointerEventType.Press, target, timeMillis = millis, type = PointerType.Mouse,
            buttons = PointerButtons(isPrimaryPressed = true))
        sendPointerEvent(PointerEventType.Release, target, timeMillis = millis + 8, type = PointerType.Mouse,
            buttons = PointerButtons())
    }
}
