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
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import org.jetbrains.skia.Surface
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** A page drawn off screen on the test's own clock, read and tapped through its semantics. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
internal class AccountPageScene(private val test: TestScope, width: Int = 420, height: Int = 1200, content: @Composable () -> Unit) :
    AutoCloseable {
    private val owners = mutableSetOf<SemanticsOwner>()
    private val surface = Surface.makeRasterN32Premul(width, height)
    private val platform = object : PlatformContext by PlatformContext.Empty {
        override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
            override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
            override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
            override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
            override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
        }
    }
    private val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, height),
        coroutineContext = test.coroutineContext, platformContext = platform)

    init {
        scene.setContent { MaterialTheme { content() } }
        frame()
    }

    fun frame() = repeat(12) {
        scene.render(surface.canvas.asComposeCanvas(), test.testScheduler.currentTime * 1_000_000)
        test.advanceTimeBy(16)
        test.runCurrent()
    }

    private fun SemanticsNode.withChildren(): Sequence<SemanticsNode> = sequence {
        yield(this@withChildren)
        children.forEach { yieldAll(it.withChildren()) }
    }

    private fun SemanticsNode.shows(text: String) = config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == text }

    fun nodes(): List<SemanticsNode> = owners.toList().flatMap { it.rootSemanticsNode.withChildren().toList() }

    fun shows(text: String): Boolean = nodes().any { it.shows(text) }

    /** Taps the last clickable that shows [text], which in a dialog is the dialog's own. */
    fun tap(text: String) {
        val target = nodes().lastOrNull { node ->
            node.config.getOrNull(SemanticsActions.OnClick) != null && node.withChildren().any { it.shows(text) }
        }
        assertTrue(assertNotNull(target?.config?.getOrNull(SemanticsActions.OnClick)?.action, "Nothing to tap shows $text").invoke())
        frame()
    }

    override fun close() {
        scene.close()
        surface.close()
    }
}
