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
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import org.jetbrains.skia.Surface
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** What a test does with a screen or dialog drawn offscreen: draw it, read its text, press its buttons. */
internal class ButtonScene(private val owners: Set<SemanticsOwner>, private val draw: () -> Unit) {
    fun frame() = draw()

    private fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
        yield(this@nodes)
        children.forEach { yieldAll(it.nodes()) }
    }

    private fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }

    private fun SemanticsNode.says(text: String) =
        config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == text } ||
            text in config.getOrNull(SemanticsProperties.ContentDescription).orEmpty()

    fun shows(text: String): Boolean = nodes().any { it.says(text) }

    private fun button(label: String): SemanticsNode = assertNotNull(nodes().firstOrNull { node ->
        node.config.getOrNull(SemanticsActions.OnClick) != null && node.nodes().any { it.says(label) }
    }, "Missing $label")

    fun isOn(label: String): Boolean = !button(label).config.contains(SemanticsProperties.Disabled)

    /** Presses the button without drawing a frame after it. */
    fun press(label: String) {
        assertTrue(isOn(label), "$label is off")
        assertTrue(assertNotNull(button(label).config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
    }

    fun longPress(label: String) {
        val action = nodes().firstNotNullOfOrNull { node ->
            node.config.getOrNull(SemanticsActions.OnLongClick)?.action?.takeIf { node.nodes().any { it.says(label) } }
        }
        assertTrue(assertNotNull(action, "Missing long press for $label").invoke())
    }
}

/** Draws [content], dialogs included, and runs [steps] on it. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
internal fun TestScope.buttonScene(content: @Composable () -> Unit, steps: ButtonScene.() -> Unit) {
    val owners = mutableSetOf<SemanticsOwner>()
    val platform = object : PlatformContext by PlatformContext.Empty {
        override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
            override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
            override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
            override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
            override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
        }
    }
    val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(480, 720),
        coroutineContext = coroutineContext, platformContext = platform)
    Surface.makeRasterN32Premul(480, 720).use { surface ->
        var nanos = 0L
        try {
            scene.setContent { MaterialTheme { content() } }
            val drawn = ButtonScene(owners) {
                repeat(12) {
                    scene.render(surface.canvas.asComposeCanvas(), nanos)
                    nanos += 16_000_000L
                    runCurrent()
                }
            }
            drawn.frame()
            drawn.steps()
        } finally {
            scene.close()
        }
    }
}
