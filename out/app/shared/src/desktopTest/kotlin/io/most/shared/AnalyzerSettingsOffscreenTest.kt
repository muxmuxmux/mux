package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonPrimitive
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class AnalyzerSettingsOffscreenTest {
    @Test
    fun automaticAnalysisSwitchPausesAndResumesTheProfileWithNoModelLoaded() = runTest {
        var enabled = true
        var generation = 7
        val writes = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                when (method) {
                    "analyzer.status" -> assertEquals("""{"profile_id":"global"}""", params.toString())
                    "analyzer.set_enabled" -> {
                        writes += params.toString()
                        enabled = params.getValue("enabled").jsonPrimitive.boolean
                        generation++
                    }
                    else -> error("Unexpected call: $method")
                }
                val reason = if (enabled) "runtime_unavailable" else "disabled"
                return Json.decodeFromString("""{"profile_id":"global","enabled":$enabled,"generation":$generation,
                    "runtime_available":false,"reason":"$reason","call_limit":8,"calls_today":0}""")
            }
        })
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val size = IntSize(350, 400)
        val scene = CanvasLayersComposeScene(Density(1f), size = size, coroutineContext = coroutineContext, platformContext = platform)
        Surface.makeRasterN32Premul(size.width, size.height).use { surface ->
            var frameNanos = 0L
            fun frame() = repeat(8) {
                scene.render(surface.canvas.asComposeCanvas(), frameNanos)
                frameNanos += 16_000_000
                runCurrent()
            }
            fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                yield(this@nodes)
                children.forEach { yieldAll(it.nodes()) }
            }
            fun find(text: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.firstOrNull {
                it.config.getOrNull(SemanticsProperties.Text)?.any { label -> label.text == text } == true
            }
            fun toggle() {
                val click = find("Automatic analysis")?.config?.getOrNull(SemanticsActions.OnClick)?.action
                assertTrue(assertNotNull(click).invoke())
                frame()
            }
            try {
                scene.setContent { MaterialTheme { AnalyzerSettings(api) } }
                frame()
                assertNotNull(find("On-device Analyzer unavailable"))
                toggle()
                assertNotNull(find("Paused"))
                toggle()
                assertNotNull(find("On-device Analyzer unavailable"))
                assertEquals(listOf(
                    """{"profile_id":"global","generation":7,"enabled":false}""",
                    """{"profile_id":"global","generation":8,"enabled":true}""",
                ), writes)
            } finally {
                scene.close()
            }
        }
    }
}
