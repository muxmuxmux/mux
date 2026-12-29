package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** The composer's draft while Send later saves it (views.md "Composer"). */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ReplyComposerScheduleOffscreenTest {
    @Test
    fun schedulingEmptiesTheComposer() = schedule(typedMeanwhile = null, left = "")

    @Test
    fun textTypedWhileSchedulingStays() = schedule(typedMeanwhile = "See you at noon. Bring Bob", left = "See you at noon. Bring Bob")

    private fun schedule(typedMeanwhile: String?, left: String) = runTest {
        val saved = CompletableDeferred<Unit>()
        val scheduled = mutableListOf<String>()
        var draft by mutableStateOf("See you at noon")
        val channel = PersonChannel(17, "fixture-account", "signal", kind = "dm")
        // Editing a pending message opens the composer in send-later mode.
        val pending = PendingSends(Api(FakeCore()), this)
        pending.startEdit(ScheduledSend(id = 3, conversationId = 17, text = draft, dueTs = nowMillis() + 3_600_000))
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 450),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(360, 450).use { surface ->
                scene.setContent {
                    MaterialTheme {
                        ReplyComposer(listOf(channel), emptyList(), ReplyTarget.Existing(channel), false, {},
                            draft, { draft = it }, onSend = { error("Send later is on") },
                            onSchedule = { text, _, _ -> scheduled += text; saved.await() }, pending = pending)
                    }
                }
                var nanos = 0L
                fun render() = repeat(8) {
                    scene.render(surface.canvas.asComposeCanvas(), nanos)
                    nanos += 16_000_000
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                render()
                val send = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.firstNotNullOfOrNull { node ->
                    node.config.getOrNull(SemanticsActions.OnClick)?.takeIf { it.label == "Schedule" }?.action
                }
                assertTrue(assertNotNull(send, "The composer is not in send-later mode")())
                render()
                assertEquals(listOf("See you at noon"), scheduled)
                typedMeanwhile?.let { draft = it }
                render()
                saved.complete(Unit)
                render()
                assertEquals(left, draft)
            }
        } finally { scene.close() }
    }
}
