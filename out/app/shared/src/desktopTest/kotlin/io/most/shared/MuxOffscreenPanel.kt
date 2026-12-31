package io.most.shared

import androidx.compose.foundation.layout.Column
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
import kotlinx.coroutines.test.runTest
import org.jetbrains.skia.Surface
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** One settings panel or screen drawn offscreen, driven through its semantics. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
internal class MuxOffscreenPanel(private val owners: Set<SemanticsOwner>, val frame: () -> Unit) {
    private fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
        yield(this@nodes)
        children.forEach { yieldAll(it.nodes()) }
    }

    private fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }

    private fun SemanticsNode.says(label: String) =
        config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == label } ||
            label in config.getOrNull(SemanticsProperties.ContentDescription).orEmpty()

    fun shows(text: String) = nodes().any { it.says(text) }

    fun bounds(label: String) = nodes().firstOrNull { it.says(label) }?.boundsInRoot

    /** Whether any text on screen contains [part]. */
    fun mentions(part: String) =
        nodes().any { node -> node.config.getOrNull(SemanticsProperties.Text).orEmpty().any { part in it.text } }

    /** Clicks the control named exactly [label]. */
    fun click(label: String) {
        val node = assertNotNull(nodes().firstOrNull { it.says(label) && it.config.getOrNull(SemanticsActions.OnClick) != null },
            "Missing $label")
        assertTrue(assertNotNull(node.config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
        frame()
    }

    companion object {
        fun test(content: @Composable () -> Unit, body: suspend TestScope.(MuxOffscreenPanel) -> Unit) = runTest {
            val owners = mutableSetOf<SemanticsOwner>()
            val platform = object : PlatformContext by PlatformContext.Empty {
                override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                    override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                    override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                    override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                    override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
                }
            }
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(700, 1400),
                coroutineContext = coroutineContext, platformContext = platform)
            Surface.makeRasterN32Premul(700, 1400).use { surface ->
                var time = 0L
                val frame = {
                    repeat(30) {
                        scene.render(surface.canvas.asComposeCanvas(), time * 1_000_000)
                        time += 16
                        runCurrent()
                    }
                }
                try {
                    scene.setContent { MaterialTheme { Column { content() } } }
                    frame()
                    body(MuxOffscreenPanel(owners, frame))
                } finally {
                    scene.close()
                }
            }
        }
    }
}
