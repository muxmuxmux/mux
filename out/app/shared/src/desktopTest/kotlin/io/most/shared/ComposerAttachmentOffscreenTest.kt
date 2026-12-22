package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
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
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ComposerAttachmentOffscreenTest {
    @Test
    fun inlineRemovalAndOrdinarySendUseTheSameComposerText() = runTest {
        val owners = mutableSetOf<SemanticsOwner>()
        val submits = mutableListOf<Pair<List<String>, String>>()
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
        Surface.makeRasterN32Premul(360, 450).use { surface ->
            var nanos = 0L
            fun frame() = repeat(8) {
                scene.render(surface.canvas.asComposeCanvas(), nanos)
                nanos += 16_000_000
                runCurrent()
            }
            fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
                yield(this@descendants)
                children.forEach { yieldAll(it.descendants()) }
            }
            fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
            fun SemanticsNode.says(label: String): Boolean =
                config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().contains(label)
            try {
                scene.setContent {
                    MaterialTheme {
                        var text by remember { mutableStateOf("Existing composer text") }
                        var picked by remember { mutableStateOf(false) }
                        val channel = PersonChannel(17, "fixture-account", "signal", kind = "dm")
                        ReplyComposer(listOf(channel), emptyList(), ReplyTarget.Existing(channel), false, {},
                            text, { text = it }, onSend = { error("The text should accompany the attachment") },
                            leading = {
                                val draft = checkNotNull(LocalComposerAttachments.current)
                                SideEffect {
                                    if (!picked) {
                                        for (name in listOf("remove.pdf", "send.pdf")) {
                                            draft.add(PickSource.File, PickedFile("/fixture/$name", "application/pdf", name), "file")
                                        }
                                        picked = true
                                    }
                                    draft.submit = { files, caption ->
                                        submits += files.map { it.file.name } to caption
                                        files.forEach { draft.remove(it.id) }
                                        ComposerAttachmentResult(files.size, Item(1, conversationId = 17))
                                    }
                                }
                            })
                    }
                }
                frame()
                assertTrue(submits.isEmpty())
                val remove = nodes().firstNotNullOfOrNull { node ->
                    node.config.getOrNull(SemanticsActions.OnClick)?.action
                        ?.takeIf { node.descendants().any { it.says("Remove remove.pdf") } }
                }
                assertTrue(assertNotNull(remove).invoke())
                frame()
                assertTrue(nodes().none { it.says("Remove remove.pdf") })
                assertTrue(nodes().any { it.says("Remove send.pdf") })
                assertTrue(submits.isEmpty())
                val send = nodes().firstOrNull { it.config.getOrNull(SemanticsActions.OnClick)?.label == "Send" }
                assertTrue(assertNotNull(send?.config?.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                frame()
                assertEquals(listOf(listOf("send.pdf") to "Existing composer text"), submits)
            } finally { scene.close() }
        }
    }
}
