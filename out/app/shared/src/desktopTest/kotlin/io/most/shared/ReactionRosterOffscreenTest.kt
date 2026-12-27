package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.Modifier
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
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ReactionRosterOffscreenTest {
    @Test
    fun chipGesturesAndExactReactionFiltersShowOnlyKnownNames() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement =
                error("The synthetic roster should use its saved fixture")
        })
        val buckets = listOf(
            ReactionRoster("👍", 2, people = listOf(ReactionPerson("Alice"), ReactionPerson("Bob"))),
            ReactionRoster("❤️", 3, namesUnavailable = true),
        )
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 500),
            coroutineContext = coroutineContext, platformContext = platform)
        Surface.makeRasterN32Premul(360, 500).use { surface ->
            var stamp = 0L
            fun frame() = repeat(5) {
                scene.render(surface.canvas.asComposeCanvas(), stamp)
                stamp += 16_000_000
                runCurrent()
            }
            fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
                yield(this@descendants)
                children.forEach { yieldAll(it.descendants()) }
            }
            fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
            fun SemanticsNode.names(text: String) =
                config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == text }
            var toggles = 0
            try {
                scene.setContent {
                    MaterialTheme {
                        var selected by remember { mutableStateOf<String?>(null) }
                        Column {
                            Text("Fixture chip", Modifier.reactionChipActions({ selected = "👍" }, { toggles++ }))
                            selected?.let {
                                ReactionRosterContent(api, buckets, failed = false, selected = it, github = false,
                                    onSelect = { key -> selected = key }, onRetry = {})
                            }
                        }
                    }
                }
                frame()
                val chip = assertNotNull(nodes().firstOrNull { it.names("Fixture chip") })
                assertTrue(assertNotNull(chip.config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                assertEquals(1, toggles)
                assertTrue(assertNotNull(chip.config.getOrNull(SemanticsActions.OnLongClick)?.action).invoke())
                frame()
                assertEquals(1, toggles)
                assertTrue(nodes().any { it.names("Alice") })
                assertTrue(nodes().any { it.names("Bob") })
                assertFalse(nodes().any { it.names("Only the reaction count is available.") })

                val heartFilter = nodes().firstNotNullOfOrNull { node ->
                    node.config.getOrNull(SemanticsActions.OnClick)?.action
                        ?.takeIf { node.descendants().any { it.names("❤️") } }
                }
                assertTrue(assertNotNull(heartFilter).invoke())
                frame()
                assertTrue(nodes().any { it.names("Only the reaction count is available.") })
                assertFalse(nodes().any { it.names("Alice") || it.names("Bob") })
            } finally {
                scene.close()
            }
        }
    }
}
