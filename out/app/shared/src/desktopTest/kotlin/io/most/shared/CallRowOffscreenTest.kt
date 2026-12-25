package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.Snapshot
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertTrue

/** A call's row follows its stored item, which the core updates in place as the call goes on. */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class CallRowOffscreenTest {
    @Test
    fun anUpdatedCallChangesItsRow() = runTest {
        fun call(state: String) = Item(31, conversationId = 17, accountId = "whatsapp:alice", kind = "call", ts = 100,
            payload = buildJsonObject { put("most.call_state", state); put("most.call_direction", "incoming") })
        var item by mutableStateOf(call("ringing"))
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 120),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(360, 120).use { surface ->
                scene.setContent { MaterialTheme { CallRow(item, "whatsapp") } }
                var frame = 0L
                fun render() = repeat(4) {
                    Snapshot.sendApplyNotifications()
                    runCurrent()
                    scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                fun shows(text: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.any { node ->
                    node.config.getOrNull(SemanticsProperties.Text)?.any { it.text.startsWith(text) } == true
                }
                render()
                assertTrue(!shows("Missed WhatsApp voice call"))
                item = call("missed")
                render()
                assertTrue(shows("Missed WhatsApp voice call"), "the row kept the call's first state")
            }
        } finally { scene.close() }
    }
}
