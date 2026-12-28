package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.drawscope.scale
import androidx.compose.ui.graphics.layer.GraphicsLayer
import androidx.compose.ui.graphics.layer.drawLayer
import androidx.compose.ui.graphics.rememberGraphicsLayer
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlin.math.min
import kotlin.math.round
import kotlin.math.roundToInt

internal const val MuxAIMapImageLimit = 4 * 1024 * 1024
private const val MapImageSide = 1536

@Serializable
internal data class MuxAIMapViewport(val latitude: Double, val longitude: Double, val zoom: Double)

internal class MuxAIMapImage(val viewport: MuxAIMapViewport, val png: ByteArray)

internal fun mapAIViewport(camera: GeoCamera, devicePositionVisible: Boolean,
    protectedViewport: Boolean = false): MuxAIMapViewport? = if (protectedViewport) null else MuxAIMapViewport(
    if (devicePositionVisible) round(camera.lat * 100) / 100 else camera.lat,
    if (devicePositionVisible) round(camera.lng * 100) / 100 else camera.lng,
    camera.zoom,
)

internal class MuxAIMapCapture(private val capture: suspend () -> ByteArray?) {
    // Updated only by the map draw pass, so the camera is for the pixels on screen.
    var drawn: MuxAIMapViewport? = null

    suspend fun snapshot(): MuxAIMapImage? {
        val frame = drawn ?: return null
        val png = capture() ?: return null
        if (drawn != frame || png.isEmpty() || png.size > MuxAIMapImageLimit) return null
        return MuxAIMapImage(frame, png)
    }
}

@Composable
internal fun rememberMuxAIMapCapture(layer: GraphicsLayer, enabled: Boolean): MuxAIMapCapture? {
    val route = LocalMuxPageRoute.current ?: return null
    val density = LocalDensity.current
    val direction = LocalLayoutDirection.current
    val raster = rememberGraphicsLayer()
    val source = remember(route, layer, raster, density, direction) {
        MuxAIMapCapture {
            val dimensions = layer.size
            val largest = maxOf(dimensions.width, dimensions.height)
            if (dimensions.width <= 0 || dimensions.height <= 0) return@MuxAIMapCapture null
            val k = min(1f, MapImageSide.toFloat() / largest)
            val scaled = IntSize((dimensions.width * k).roundToInt().coerceAtLeast(1),
                (dimensions.height * k).roundToInt().coerceAtLeast(1))
            raster.record(density, direction, scaled) {
                scale(k, k, pivot = Offset.Zero) { drawLayer(layer) }
            }
            val image = raster.toImageBitmap()
            withContext(Dispatchers.Default) { encodeMuxAIMapImage(image) }
        }
    }
    if (!enabled || IncognitoState.on) return null
    DisposableEffect(route, source) {
        route.mapCaptures.add(source)
        onDispose {
            source.drawn = null
            route.mapCaptures.remove(source)
        }
    }
    return source
}

internal fun Modifier.muxAIMapFrame(capture: MuxAIMapCapture?, viewport: MuxAIMapViewport?): Modifier =
    if (capture == null || viewport == null) this else drawWithContent {
        drawContent()
        capture.drawn = viewport
    }

internal expect fun encodeMuxAIMapImage(bitmap: ImageBitmap): ByteArray?
