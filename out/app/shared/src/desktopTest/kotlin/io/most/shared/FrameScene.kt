package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import org.jetbrains.skia.Surface
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/**
 * An offscreen screen driven through its semantics, dialogs included. Nothing redraws between two
 * calls to [frame], so [click] with several times is a set of taps that land before a redraw.
 */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
internal class FrameScene(
    private val test: TestScope,
    private val scene: androidx.compose.ui.scene.ComposeScene,
    private val surface: Surface,
    private val owners: Set<SemanticsOwner>,
) {
    /** Draws a few frames without moving the test clock past any delay. */
    fun frame() = repeat(12) {
        scene.render(surface.canvas.asComposeCanvas(), frames++ * 16_000_000L)
        test.runCurrent()
    }

    /** Lets [ms] of delays pass, then draws. */
    fun pass(ms: Long) {
        test.advanceTimeBy(ms)
        test.runCurrent()
        frame()
    }

    private var frames = 0L

    private fun SemanticsNode.tree(): Sequence<SemanticsNode> = sequence {
        yield(this@tree)
        children.forEach { yieldAll(it.tree()) }
    }

    private fun nodes() = owners.toList().asSequence().flatMap { it.rootSemanticsNode.tree() }

    private fun SemanticsNode.says(label: String) = tree().any { node ->
        node.config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == label } ||
            node.config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().any { it == label }
    }

    fun shows(label: String): Boolean = nodes().any { it.says(label) }

    /** The innermost clickable that carries [label]. */
    private fun clickable(label: String) =
        nodes().filter { it.config.getOrNull(SemanticsActions.OnClick) != null && it.says(label) }.lastOrNull()

    fun click(label: String, times: Int = 1) {
        val button = assertNotNull(clickable(label), "Missing $label")
        assertFalse(button.config.contains(SemanticsProperties.Disabled), "$label is off")
        val action = assertNotNull(button.config.getOrNull(SemanticsActions.OnClick)?.action)
        repeat(times) { action() }
    }

    /** Flips the [index]th switch on the screen. */
    fun toggle(index: Int = 0) {
        val switch = assertNotNull(
            nodes().filter { it.config.getOrNull(SemanticsProperties.ToggleableState) != null }.elementAtOrNull(index), "Missing switch $index")
        assertTrue(assertNotNull(switch.config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
    }

    /** Replaces the text of the [index]th editable field on the screen. */
    fun type(text: String, index: Int = 0) {
        val field = assertNotNull(
            nodes().filter { it.config.getOrNull(SemanticsActions.SetText) != null }.elementAtOrNull(index), "Missing field $index")
        assertTrue(assertNotNull(field.config.getOrNull(SemanticsActions.SetText)?.action).invoke(AnnotatedString(text)))
    }
}

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class)
internal fun TestScope.frameScene(width: Int = 480, height: Int = 900, content: @Composable () -> Unit, steps: FrameScene.() -> Unit) {
    val owners = linkedSetOf<SemanticsOwner>()
    val platform = object : PlatformContext by PlatformContext.Empty {
        override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
            override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
            override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
            override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
            override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
        }
    }
    val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, height),
        coroutineContext = coroutineContext, platformContext = platform)
    Surface.makeRasterN32Premul(width, height).use { surface ->
        val screen = FrameScene(this, scene, surface, owners)
        try {
            scene.setContent { MaterialTheme { content() } }
            screen.frame()
            screen.steps()
        } finally {
            scene.close()
        }
    }
}
