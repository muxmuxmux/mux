package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.runtime.CompositionLocalProvider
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
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class MuxAIIncomingOffscreenTest {
    @Test
    fun ordinaryChatCardRechecksInputAndMatterLinks() = runTest {
        var inputAvailable = true
        var matterAvailable = false
        val opened = mutableListOf<Pair<Long, String>>()
        val requests = mutableListOf<String>()
        val stream = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val matterLink = "mux-local://v1/matter_fixture." + "A".repeat(43)
        val sourceLink = "mux-local://v1/source_fixture." + "B".repeat(43)
        val survivingLink = "mux-local://v1/surviving_fixture." + "C".repeat(43)
        val api = Api(object : CoreClient {
            override val events = stream
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                requests += method
                return when (method) {
                    "profiles.list", "prefs.get" -> JsonObject(emptyMap())
                    "muxai.incoming.input" -> {
                        assertEquals("""{"profile_id":"global","turn_id":"incoming_42"}""", params.toString())
                        Json.decodeFromString(if (inputAvailable) """{"available":true,"input_count":2,"evidence":[{"conversation_id":4,
                            "item_id":6,"title":"Fixture conversation","link":"$sourceLink","preview":"Fictional message excerpt"},
                            {"conversation_id":5,"item_id":7,"title":"Second source","link":"$survivingLink","preview":"Still available excerpt"}],
                            "activity":[{"kind":"reasoning_summary","text":"Provider summary"},
                            {"kind":"tool_call","tool":"mux.update_matter"},
                            {"kind":"tool_result","tool":"mux.update_matter"},
                            {"kind":"assistant","text":"**Background reply**"}]}"""
                        else """{"available":false,"input_count":2,"reason":"partial_sources","evidence":[
                            {"conversation_id":5,"item_id":7,"title":"Second source","link":"$survivingLink","preview":"Still available excerpt"}]}""")
                    }
                    "muxai.resolve_link" -> {
                        assertEquals("""{"link":"$matterLink","profile_id":"global"}""", params.toString())
                        Json.decodeFromString(if (matterAvailable) """{"followup_id":31}""" else """{"person_id":31}""")
                    }
                    else -> error("Unexpected call: $method")
                }
            }
        })
        val profiles = ProfileState(api, this).also { it.load() }
        val item = Item(9, kind = MuxAICardKind, payload = Json.parseToJsonElement("""{"muxai":{
            "kind":"card","text":"Incoming processing did not finish","result":{"card":"incoming_batch","turn_id":"incoming_42",
            "profile_id":"global","input_count":2,"status":"failed","reason":"provider_rejected_tools","provider_status":422},
            "receipt_sources":[{"kind":"followup","profile_id":"global","local_link":"$matterLink"}]}}"""))
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(400, 640),
            coroutineContext = coroutineContext, platformContext = platform)
        try {
            Surface.makeRasterN32Premul(400, 640).use { surface ->
                var nanos = 0L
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
                fun SemanticsNode.shows(text: String) =
                    config.getOrNull(SemanticsProperties.Text).orEmpty().any { text in it.text }
                fun sees(text: String) = nodes().any { it.shows(text) }
                fun click(text: String) {
                    val action = nodes().firstNotNullOfOrNull { node ->
                        node.config.getOrNull(SemanticsActions.OnClick)?.action
                            ?.takeIf { node.nodes().any { it.shows(text) } }
                    }
                    assertTrue(assertNotNull(action).invoke())
                    frame()
                }
                scene.setContent {
                    MaterialTheme {
                        CompositionLocalProvider(
                            LocalProfiles provides profiles,
                            LocalOpenMuxAIToolSource provides { _, target, profile -> opened += target.followUpId to profile },
                        ) { MuxAICard(api, item, listOf(item), null, onSettings = {}) }
                    }
                }
                frame()
                assertTrue(sees("Incoming messages"))
                assertTrue(sees("Couldn't finish processing"))
                assertTrue(sees("The provider rejected the tool definitions for this run. (HTTP 422)"))
                assertFalse(sees("Incoming processing did not finish"))
                assertTrue(sees("Provider summary"))
                assertTrue(sees("Requested · Update a Matter"))
                assertTrue(sees("Result · Update a Matter"))
                assertTrue(sees("Background reply"))
                assertFalse(sees("Fictional message excerpt"))
                assertEquals(1, requests.count { it == "muxai.incoming.input" })
                click("Open Matter")
                assertTrue(opened.isEmpty())
                assertTrue(sees(MuxAILinkUnavailable))
                matterAvailable = true
                click("Open Matter")
                assertEquals(listOf(31L to "global"), opened)
                click("Input (2)")
                assertTrue(sees("Fixture conversation"))
                assertTrue(sees("Fictional message excerpt"))
                assertTrue(stream.tryEmit(Json.decodeFromString("""{"type":"conversation.changed","conversation":{"id":99}}""")))
                frame()
                assertTrue(sees("Fictional message excerpt"))
                assertEquals(1, requests.count { it == "muxai.incoming.input" })
                click("Hide input")
                assertFalse(sees("Fictional message excerpt"))
                assertTrue(sees("Background reply"))
                click("Input (2)")
                inputAvailable = false
                assertTrue(stream.tryEmit(Json.decodeFromString("""{"type":"conversation.removed","conversation_id":4}""")))
                frame()
                assertTrue(sees("1 of 2 original inputs are still available."))
                assertTrue(sees("Still available excerpt"))
                assertFalse(sees("Fictional message excerpt"))
                assertFalse(sees("Fixture conversation"))
                assertFalse(sees("Background reply"))
                assertFalse(sees("Provider summary"))
                assertFalse(sees("Update a Matter"))
                assertFalse(sees("Open Matter"))
                assertEquals(2, requests.count { it == "muxai.incoming.input" })
            }
        } finally {
            scene.close()
        }
    }
}
