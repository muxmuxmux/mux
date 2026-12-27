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
import androidx.compose.ui.text.AnnotatedString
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

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ComposerAttachmentOffscreenTest {
    @Test
    fun inlineRemovalAndOrdinarySendUseTheSameComposerText() = exerciseAttachmentSend(immediate = false)

    @Test
    fun pendingPhotoAppearsAndNextMessageCanBeTypedAndSentBeforePreparationEnds() =
        exerciseAttachmentSend(immediate = true)

    private fun exerciseAttachmentSend(immediate: Boolean) = runTest {
        val prepares = CompletableDeferred<Unit>()
        val previews = ImmediateChatSends()
        val route = ImmediateChatRoute(17, "fixture-account", EverythingProfileId)
        val laterTexts = mutableListOf<String>()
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
                        val imageName = if (immediate) "send.png" else "send.pdf"
                        androidx.compose.foundation.layout.Column {
                        previews.visible(listOf(route), emptyList()).forEach { ImmediateSendBubble(it) {} }
                        ReplyComposer(listOf(channel), emptyList(), ReplyTarget.Existing(channel), false, {},
                            text, { text = it }, onSend = {
                                check(immediate) { "The text should accompany the attachment" }
                                laterTexts += text
                                text = ""
                            },
                            leading = {
                                val draft = checkNotNull(LocalComposerAttachments.current)
                                SideEffect {
                                    if (!picked) {
                                        draft.add(PickSource.File, PickedFile("/fixture/remove.pdf", "application/pdf", "remove.pdf"), "file")
                                        val mime = if (immediate) "image/png" else "application/pdf"
                                        draft.add(if (immediate) PickSource.Gallery else PickSource.File,
                                            PickedFile("/fixture/$imageName", mime, imageName), if (immediate) "image" else "file")
                                        picked = true
                                    }
                                    draft.immediate = immediate
                                    draft.submit = { files, caption ->
                                        submits += files.map { it.file.name } to caption
                                        if (immediate) {
                                            val preview = previews.add(route, caption, files.single().file)
                                            prepares.await()
                                            previews.remove(preview)
                                        } else files.forEach { draft.remove(it.id) }
                                        ComposerAttachmentResult(files.size, Item(1, conversationId = 17))
                                    }
                                }
                            })
                        }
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
                val fileName = if (immediate) "send.png" else "send.pdf"
                assertTrue(nodes().any { it.says("Remove $fileName") })
                assertTrue(submits.isEmpty())
                val send = nodes().firstOrNull { it.config.getOrNull(SemanticsActions.OnClick)?.label == "Send" }
                assertTrue(assertNotNull(send?.config?.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                frame()
                assertEquals(listOf(listOf(fileName) to "Existing composer text"), submits)
                if (immediate) {
                    assertTrue(nodes().none { it.says("Remove $fileName") })
                    assertTrue(nodes().any { node ->
                        node.config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == "Sending" }
                    })
                    val enter = nodes().firstNotNullOfOrNull { it.config.getOrNull(SemanticsActions.SetText)?.action }
                    assertTrue(assertNotNull(enter).invoke(AnnotatedString("A second message")))
                    frame()
                    val sendNext = nodes().firstNotNullOfOrNull {
                        it.config.getOrNull(SemanticsActions.OnClick)?.takeIf { action -> action.label == "Send" }?.action
                    }
                    assertTrue(assertNotNull(sendNext).invoke())
                    assertEquals(listOf("A second message"), laterTexts)
                    assertTrue(!prepares.isCompleted)
                    prepares.complete(Unit)
                    frame()
                    assertTrue(previews.visible(listOf(route), emptyList()).isEmpty())
                }
            } finally { scene.close() }
        }
    }
}
