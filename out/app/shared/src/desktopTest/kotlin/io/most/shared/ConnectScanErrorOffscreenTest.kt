package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.CompositionLocalProvider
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
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** A failed tap on one scanned code is not shown on the card of the next one (views.md "Connect"). */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class ConnectScanErrorOffscreenTest {
    @Test
    fun theNextCodeDoesNotCarryTheLastOnesFailure() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "connect.self" -> MostJson.encodeToJsonElement(SelfCodes(name = "Alice Example", phones = listOf("+16135550101")))
                "chat.capabilities" -> MostJson.encodeToJsonElement(
                    listOf(NetworkChatCaps("whatsapp", accountId = "whatsapp:alice", startChat = true)))
                "connect.message" -> throw CoreError("Not on WhatsApp")
                else -> buildJsonObject {}
            }
        })
        var deliver: ((String) -> Unit)? = null
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(400, 860),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(400, 860).use { surface ->
                scene.setContent {
                    CompositionLocalProvider(LocalConnectScanner provides { modifier, onCode, _, _ ->
                        deliver = onCode
                        Box(modifier)
                    }) {
                        MostTheme { ConnectScreen(api, onBack = {}, onOpenConversation = { _, _ -> }, onOpenPerson = {}) }
                    }
                }
                var frame = 0L
                fun render() = repeat(60) {
                    Snapshot.sendApplyNotifications()
                    runCurrent()
                    scene.render(surface.canvas.asComposeCanvas(), frame++ * 16_000_000L)
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                fun label(text: String) = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }.firstOrNull { node ->
                    node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == text } == true
                }
                render()
                assertNotNull(deliver)("https://wa.me/16135550102")
                render()
                val message = assertNotNull(label("Message on WhatsApp")?.config?.getOrNull(SemanticsActions.OnClick)?.action)
                assertTrue(message())
                render()
                assertNotNull(label("Not on WhatsApp"))

                deliver!!("https://wa.me/16135550103")
                render()
                assertNotNull(label("Message on WhatsApp"))
                assertNull(label("Not on WhatsApp"), "the next code showed the last one's failure")
            }
        } finally { scene.close() }
    }
}
