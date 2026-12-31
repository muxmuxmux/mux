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
import kotlinx.serialization.json.JsonObject
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class CalendarHeadingMenuOffscreenTest {
    @Test
    fun calendarHeaderPreservesModeDateAndCalendarActionsAtCompactAndWideWidths() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject) = JsonObject(emptyMap())
        })
        val day = calendarDay(1_772_971_200_000L, "UTC") // March 8, 2026
        for (width in listOf(360, 1024)) {
            val owners = mutableSetOf<SemanticsOwner>()
            val platform = object : PlatformContext by PlatformContext.Empty {
                override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                    override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                    override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                    override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                    override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
                }
            }
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, 720),
                coroutineContext = coroutineContext, platformContext = platform)
            Surface.makeRasterN32Premul(width, 720).use { surface ->
                var nanos = 0L
                fun frame() = repeat(22) {
                    scene.render(surface.canvas.asComposeCanvas(), nanos)
                    nanos += 16_000_000L
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                fun SemanticsNode.has(label: String): Boolean =
                    config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().contains(label) ||
                        config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == label }
                fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
                fun click(label: String) {
                    val node = assertNotNull(nodes().firstOrNull {
                        it.config.getOrNull(SemanticsActions.OnClick) != null && it.nodes().any { target -> target.has(label) }
                    }, "Missing calendar control: $label")
                    assertTrue(assertNotNull(node.config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                    frame()
                }
                try {
                    scene.setContent { MaterialTheme { ProfileCalendarDate(api, "fixture", day, onBack = {}) } }
                    frame()
                    assertEquals(1, nodes().count { it.has("Calendar options") })
                    assertTrue(nodes().any { it.has("Sun, Mar 8") })
                    click("Calendar options")
                    for (view in CalendarView.entries) assertTrue(nodes().any { it.has(view.label) }, view.label)
                    assertTrue(nodes().any { it.has("Day") && it.config.getOrNull(SemanticsProperties.Selected) == true })
                    assertTrue(nodes().any { it.has("Open Google Tasks") })
                    click("Month")
                    assertTrue(nodes().any { it.has("March 2026") })
                    click("Calendar options")
                    click("Calendars")
                    assertTrue(nodes().any { it.has("Calendars") })
                    click("Done")
                    click("Calendar options")
                    click("Choose date")
                    assertTrue(nodes().any { it.has("Choose year, 2026") })
                } finally {
                    scene.close()
                }
            }
        }
    }
}
