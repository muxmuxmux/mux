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
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class AnalyzerChatInputOffscreenTest {
    @Test
    fun automaticChatInputExpandsCollapsesAndClearsOnAccessChange() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject) = error("Opening the preview should not call Core")
        })
        val token = "mux-local://v1/fixture__token." + "A".repeat(43)
        val entry = AnalyzerActivityEntry(9, 5, "model_started", "", evidence = listOf(
            FollowUpEvidence(4, 6, "Fixture conversation", network = "signal", link = token, preview = "Fictional message excerpt"),
        ), auditedInput = true)
        val state = AnalyzerChatState().apply { activity = AnalyzerActivity(entries = listOf(entry)) }
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(400, 480),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(400, 480).use { surface ->
                var nanos = 0L
                fun frame() = repeat(12) {
                    scene.render(surface.canvas.asComposeCanvas(), nanos)
                    nanos += 16_000_000L
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
                fun SemanticsNode.shows(text: String) =
                    config.getOrNull(SemanticsProperties.Text).orEmpty().any { text in it.text }
                fun sees(text: String) = nodes().any { it.shows(text) }
                fun clickInput() {
                    val action = nodes().firstNotNullOfOrNull { node ->
                        node.config.getOrNull(SemanticsActions.OnClick)?.action
                            ?.takeIf { node.nodes().any { it.shows("Input sources · 1 source") } }
                    }
                    assertTrue(assertNotNull(action).invoke())
                    frame()
                }
                scene.setContent {
                    MaterialTheme {
                        state.activity?.entries?.singleOrNull()?.let { AnalyzerChatEntry(api, "work", state, it) }
                    }
                }
                frame()
                assertTrue(sees("Analyzer · Automatic activity"))
                assertTrue(sees("Fixture conversation"))
                assertFalse(sees("Fictional message excerpt"))
                clickInput()
                assertTrue(sees("Fictional message excerpt"))
                clickInput()
                assertFalse(sees("Fictional message excerpt"))
                clickInput()
                val old = state.activity
                val oldEpoch = state.accessEpoch
                state.onEvent(Json.decodeFromString<JsonObject>(
                    """{"type":"conversation.removed","conversation_id":4}"""), "work")
                state.acceptRead(oldEpoch, old)
                frame()
                assertFalse(sees("Fictional message excerpt"))
                assertFalse(sees("Fixture conversation"))
            }
        } finally {
            scene.close()
        }
    }
}
