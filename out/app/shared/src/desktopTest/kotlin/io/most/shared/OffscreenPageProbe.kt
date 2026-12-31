package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.snapshots.Snapshot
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

/** A page drawn offscreen on the test's virtual clock, read and tapped through its semantics; no window. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
internal class OffscreenPageProbe(private val test: TestScope, width: Int = 600, height: Int = 1600, content: @Composable () -> Unit) {
    private val owners = mutableSetOf<SemanticsOwner>()
    private val platform = object : PlatformContext by PlatformContext.Empty {
        override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
            override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
            override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
            override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
            override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
        }
    }
    private val surface = Surface.makeRasterN32Premul(width, height)
    private val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, height),
        coroutineContext = test.coroutineContext, platformContext = platform)

    init {
        scene.setContent { MaterialTheme { Column { content() } } }
        settle()
    }

    /** Draws 30 frames over 600 ms of virtual time. */
    fun settle() = repeat(30) {
        Snapshot.sendApplyNotifications()
        test.runCurrent()
        scene.render(surface.canvas.asComposeCanvas(), test.testScheduler.currentTime * 1_000_000)
        test.advanceTimeBy(20)
        test.runCurrent()
    }

    fun shows(text: String): Boolean = nodes().any { it.hasText(text) }

    /**
     * Settles until [text] shows. Compose may deliver a state change from its own main thread, so how
     * many frames that takes depends on the machine.
     */
    fun awaitText(text: String) = await("\"$text\" to show") { shows(text) }

    fun await(what: String, condition: () -> Boolean) {
        val deadline = System.nanoTime() + 10_000_000_000L
        while (!condition()) {
            assertTrue(System.nanoTime() < deadline, "Waited for $what")
            settle()
        }
    }

    /** Taps the control that shows [text], waiting for it first. */
    fun click(text: String) {
        fun target() = nodes().firstOrNull { it.takesTap(text) }
        await("\"$text\" to tap") { target() != null }
        assertTrue(assertNotNull(assertNotNull(target()).config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
        settle()
    }

    /** Whether the control that shows [text] takes a tap. */
    fun enabled(text: String): Boolean = nodes().any { it.takesTap(text) }

    fun hasClickAction(label: String): Boolean = nodes().any {
        it.config.getOrNull(SemanticsActions.OnClick)?.label == label
    }

    fun close() {
        scene.close()
        surface.close()
    }

    private fun nodes(): List<SemanticsNode> = owners.toList().flatMap { it.rootSemanticsNode.descendants() }

    private fun SemanticsNode.descendants(): List<SemanticsNode> = listOf(this) + children.flatMap { it.descendants() }

    private fun SemanticsNode.takesTap(text: String): Boolean = hasText(text) &&
        config.getOrNull(SemanticsActions.OnClick) != null && config.getOrNull(SemanticsProperties.Disabled) == null

    private fun SemanticsNode.hasText(text: String): Boolean =
        config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == text } ||
            config.getOrNull(SemanticsProperties.EditableText)?.text == text
}

/** Draws the page, runs [block] on it, and closes it. */
internal fun TestScope.probePage(content: @Composable () -> Unit, block: OffscreenPageProbe.() -> Unit) {
    val probe = OffscreenPageProbe(this, content = content)
    try { probe.block() } finally { probe.close() }
}
