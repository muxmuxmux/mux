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
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class EmailComposeDialogOffscreenTest {
    private val reply = EmailReplyTarget(itemId = 7, conversationId = 3, all = false, label = "alice@example.com", subject = "Re: Lunch")

    /** The reply dialog over a core whose sends wait for [results], one entry per `email.compose` call. */
    private fun TestScope.replyDialog(
        results: List<CompletableDeferred<JsonElement>>,
        steps: (sends: List<JsonObject>, open: () -> Boolean, frame: () -> Unit, type: (String) -> Unit, send: (times: Int) -> Unit) -> Unit,
    ) {
        val sends = mutableListOf<JsonObject>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("email.compose", method)
                sends += params
                return results[sends.size - 1].await()
            }
        })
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
            var open by mutableStateOf(true)
            fun frame() = repeat(12) {
                scene.render(surface.canvas.asComposeCanvas(), nanos)
                nanos += 16_000_000L
                runCurrent()
            }
            fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                yield(this@nodes)
                children.forEach { yieldAll(it.nodes()) }
            }
            fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
            fun type(text: String) {
                val field = assertNotNull(nodes().firstOrNull { it.config.getOrNull(SemanticsActions.SetText) != null }, "Missing message field")
                assertTrue(assertNotNull(field.config.getOrNull(SemanticsActions.SetText)?.action).invoke(AnnotatedString(text)))
                frame()
            }
            // Activates Send [times] times with no frame in between, as taps that land before a redraw do.
            fun send(times: Int) {
                val button = assertNotNull(nodes().firstOrNull { node ->
                    node.config.getOrNull(SemanticsActions.OnClick) != null &&
                        node.nodes().any { it.config.getOrNull(SemanticsProperties.Text).orEmpty().any { text -> text.text == "Send" } }
                }, "Missing Send")
                assertFalse(button.config.contains(SemanticsProperties.Disabled), "Send is off")
                val click = assertNotNull(button.config.getOrNull(SemanticsActions.OnClick)?.action)
                repeat(times) { click() }
                frame()
            }
            try {
                scene.setContent {
                    MaterialTheme { if (open) EmailComposeDialog(api, reply, onDismiss = { open = false }) }
                }
                frame()
                steps(sends, { open }, ::frame, ::type, ::send)
            } finally {
                scene.close()
            }
        }
    }

    @Test
    fun twoTapsOnSendBeforeARedrawSendTheReplyOnce() = runTest {
        val result = CompletableDeferred<JsonElement>()
        replyDialog(listOf(result)) { sends, open, frame, type, send ->
            type("See you at noon")
            send(2)
            assertEquals(1, sends.size)
            assertEquals(JsonPrimitive(7), sends.single()["reply_to_item_id"])
            assertEquals(JsonPrimitive("See you at noon"), sends.single()["body"])
            assertTrue(open(), "the dialog stays while the reply is sending")
            result.complete(JsonObject(mapOf("id" to JsonPrimitive(8))))
            frame()
            assertFalse(open())
            assertEquals(1, sends.size)
        }
    }

    @Test
    fun aFailedSendLeavesSendAvailableForAnotherTap() = runTest {
        val failed = CompletableDeferred<JsonElement>()
        val accepted = CompletableDeferred<JsonElement>()
        replyDialog(listOf(failed, accepted)) { sends, open, frame, type, send ->
            type("See you at noon")
            send(1)
            failed.completeExceptionally(IllegalStateException("The mail server refused the message"))
            frame()
            assertTrue(open())
            assertEquals(1, sends.size)
            send(1)
            assertEquals(2, sends.size)
            accepted.complete(JsonObject(mapOf("id" to JsonPrimitive(8))))
            frame()
            assertFalse(open())
        }
    }
}
