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
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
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
class EmojiPickerSendOffscreenTest {
    @Test
    fun twoTapsOnSendBeforeARedrawSendTheStickerOnce() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "prefs.get" -> JsonObject(emptyMap())
                "media.recent_stickers" -> JsonArray(listOf(JsonObject(mapOf(
                    "id" to JsonPrimitive(5), "event_type" to JsonPrimitive("m.sticker"),
                    "native_id" to JsonPrimitive("sticker-fixture"), "blob_ref" to JsonPrimitive("sticker-blob"),
                ))))
                "media.path" -> JsonObject(emptyMap())
                else -> error("Unexpected fictional call: $method")
            }
        })
        val sent = mutableListOf<Long>()
        var dismissals = 0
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
            fun SemanticsNode.says(label: String) =
                config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == label }
            fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
            // Activates the control showing [label] [times] times with no frame in between.
            fun click(label: String, times: Int = 1) {
                val node = assertNotNull(nodes().lastOrNull {
                    it.config.getOrNull(SemanticsActions.OnClick) != null && it.nodes().any { target -> target.says(label) }
                }, "Missing control: $label")
                val action = assertNotNull(node.config.getOrNull(SemanticsActions.OnClick)?.action)
                repeat(times) { action() }
                frame()
            }
            val stickers = StickerSource(api, MediaFeatures(kinds = mapOf("sticker" to MediaKind())),
                onSendItem = { sent += it.id }, onSendGif = { error("No GIF is sent here") })
            try {
                scene.setContent {
                    MaterialTheme {
                        if (open) EmojiPickerDialog(api, allowed = emptyList(), onPick = {}, stickers = stickers,
                            onDismiss = { dismissals++; open = false })
                    }
                }
                frame()
                click("Stickers")
                click("Sticker")
                assertTrue(nodes().any { it.says("Send this sticker?") })
                click("Send", times = 2)
                assertEquals(listOf(5L), sent)
                assertEquals(1, dismissals)
                assertFalse(nodes().any { it.says("Send this sticker?") })
            } finally {
                scene.close()
            }
        }
    }
}
