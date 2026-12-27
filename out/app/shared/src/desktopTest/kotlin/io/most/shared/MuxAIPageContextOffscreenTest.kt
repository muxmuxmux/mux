package io.most.shared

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
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class MuxAIPageContextOffscreenTest {
    @Test
    fun openingAndEditingDoNotSubmitAndSendUsesTheCurrentMapSelection() = runTest {
        val sent = mutableListOf<JsonObject>()
        var unscopedSends = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "muxai.ask_from_page" -> {
                    sent += params
                    buildJsonObject {
                        put("conversation_id", 9)
                        put("turn_id", "turn_fixture")
                        put("item_id", "u_fixture")
                    }
                }
                "channel.send" -> {
                    unscopedSends++
                    throw CoreError("Expected a scoped Mux AI request")
                }
                "muxai.open" -> buildJsonObject { put("conversation_id", 9) }
                "conversation.get" -> MostJson.encodeToJsonElement(
                    Conversation(9, network = MuxAINetwork, kind = "dm", title = MuxAIName),
                )
                "channel.features" -> buildJsonObject { put("send", true) }
                "channel.items" -> JsonArray(emptyList())
                "prefs.get", "prefs.set", "channel.read" -> JsonObject(emptyMap())
                else -> throw CoreError("Unexpected fixture method")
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
        val state = FloatingMuxAIState()
        fun select(person: Long, name: String, place: String, target: MapsTarget, label: String) {
            val selection = muxAIMapPage(person, name, place, target, label).context
            FloatingMuxAIPage.publish(MuxPageContext("map", GlobalProfileId, selection), GlobalProfileId)
        }
        select(5, "Alice", "park", MapsTarget(43.0, -79.0), "Park")
        FloatingMuxAIPage.setMuxForeground(true)
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 720),
                coroutineContext = coroutineContext, platformContext = platform)
            try {
                Surface.makeRasterN32Premul(360, 720).use { surface ->
                    var time = 0L
                    fun frame() = repeat(8) {
                        scene.render(surface.canvas.asComposeCanvas(), time * 1_000_000)
                        time += 16
                        runCurrent()
                    }
                    fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                        yield(this@nodes)
                        children.forEach { yieldAll(it.nodes()) }
                    }
                    fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
                    fun click(label: String) {
                        val node = assertNotNull(nodes().firstOrNull {
                            val matches = it.config.getOrNull(SemanticsProperties.ContentDescription)?.contains(label) == true ||
                                it.config.getOrNull(SemanticsProperties.Text)?.any { text -> text.text == label } == true
                            matches && it.config.getOrNull(SemanticsActions.OnClick)?.action != null
                        }, "Missing $label")
                        assertTrue(assertNotNull(node.config.getOrNull(SemanticsActions.OnClick)?.action)())
                        frame()
                    }
                    scene.setContent { MostTheme { AppFloatingMuxAI(api, enabled = true, state = state) } }
                    frame()
                    click("Open Mux AI")
                    assertTrue(sent.isEmpty())
                    val field = assertNotNull(nodes().firstNotNullOfOrNull { it.config.getOrNull(SemanticsActions.SetText)?.action })
                    assertTrue(field(AnnotatedString("Tell me about this place")))
                    frame()
                    select(6, "Bob", "other", MapsTarget(42.0, -78.0), "Office")
                    frame()
                    assertTrue(sent.isEmpty())
                    assertEquals(0, unscopedSends)
                    click("Send")
                    assertEquals(1, sent.size)
                    assertEquals(0, unscopedSends)
                    assertEquals(buildJsonObject {
                        put("profile_id", GlobalProfileId)
                        put("text", "Tell me about this place")
                        put("context", buildJsonObject {
                            put("page", "map")
                            put("person_id", 6)
                            put("place_id", "other")
                            put("latitude", 42.0)
                            put("longitude", -78.0)
                            put("place_label", "Office")
                        })
                    }, sent.single())
                }
            } finally {
                scene.close()
            }
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
            Dispatchers.resetMain()
        }
    }
}
