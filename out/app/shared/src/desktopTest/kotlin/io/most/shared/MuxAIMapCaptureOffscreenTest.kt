package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.rememberGraphicsLayer
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.unit.Density
import java.io.ByteArrayInputStream
import javax.imageio.ImageIO
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull

@OptIn(ExperimentalComposeUiApi::class)
class MuxAIMapCaptureOffscreenTest {
    @Test fun rasterContainsTheRenderedMapLayerInsteadOfTheForegroundOverlay() = runTest {
        val route = MuxPageRoute()
        val viewport = MuxAIMapViewport(40.0, -75.0, 7.0)
        var source: MuxAIMapCapture? = null
        val scene = ImageComposeScene(200, 120, Density(1f), coroutineContext = coroutineContext) {
            CompositionLocalProvider(LocalMuxPageRoute provides route) {
                val layer = rememberGraphicsLayer()
                val capture = rememberMuxAIMapCapture(layer, true)
                SideEffect { source = capture }
                Box(Modifier.fillMaxSize()) {
                    ShareFrame(ShareState(), layer, Modifier.fillMaxSize().muxAIMapFrame(capture, viewport)) {
                        Canvas(Modifier.fillMaxSize()) { drawRect(Color.Green) }
                    }
                    Canvas(Modifier.fillMaxSize()) { drawRect(Color.Red) }
                }
            }
        }
        try {
            scene.render().close()
            val sample = assertNotNull(assertNotNull(source).snapshot())
            val bitmap = assertNotNull(ImageIO.read(ByteArrayInputStream(sample.png)))
            assertEquals(200, bitmap.width)
            assertEquals(120, bitmap.height)
            assertEquals(0xff00ff00.toInt(), bitmap.getRGB(100, 60))
            assertEquals(viewport, sample.viewport)
        } finally {
            scene.close()
        }
    }
}
