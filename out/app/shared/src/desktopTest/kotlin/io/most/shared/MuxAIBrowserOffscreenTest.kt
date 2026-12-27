package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.material3.Text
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
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class MuxAIBrowserOffscreenTest {
    @Test
    fun sidebarBrowserShareWaitsForCoreAndFloatingChatCanReadAndActivate() = runTest {
        val ack = CompletableDeferred<Unit>()
        val sent = mutableListOf<JsonObject>()
        val replies = mutableListOf<BrowserCommandResult>()
        val enabled = mutableListOf<Boolean>()
        var visible by mutableStateOf(true)
        val wireEvents = MutableSharedFlow<JsonObject>(extraBufferCapacity = 4)
        fun emitRequest(id: String) = wireEvents.tryEmit(buildJsonObject {
            put("type", "muxai.browser_request")
            put("profile_id", GlobalProfileId)
            put("turn_id", "turn_fixture")
            put("request_id", id)
        })
        val api = Api(object : CoreClient {
            override val events = wireEvents
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "profiles.list" -> MostJson.encodeToJsonElement(ProfileList())
                "prefs.get", "prefs.set", "channel.read" -> JsonObject(emptyMap())
                "muxai.open" -> buildJsonObject { put("conversation_id", 9) }
                "conversation.get" -> MostJson.encodeToJsonElement(Conversation(9, network = MuxAINetwork, kind = "dm", title = MuxAIName))
                "channel.features" -> buildJsonObject { put("send", true) }
                "channel.items" -> JsonArray(emptyList())
                "muxai.browser_access" -> {
                    val active = params["enabled"] == JsonPrimitive(true)
                    enabled += active
                    if (active) ack.await()
                    JsonNull
                }
                "muxai.ask_from_page" -> {
                    sent += params
                    assertTrue(emitRequest("read"))
                    buildJsonObject { put("conversation_id", 9); put("turn_id", "turn_fixture"); put("item_id", "u_fixture") }
                }
                "muxai.browser_take" -> MostJson.encodeToJsonElement(
                    if (params["request_id"] == JsonPrimitive("read")) BrowserCommand("read")
                    else BrowserCommand("click", elementRef = replies.single().targets.single().ref),
                )
                "muxai.browser_complete" -> {
                    replies += MostJson.decodeFromJsonElement(BrowserCommandResult.serializer(), assertNotNull(params["result"]))
                    JsonNull
                }
                else -> throw CoreError("Unexpected fixture method $method")
            }
        })
        val profile = ProfileState(api, this)
        profile.load()
        val engine = BrowserDisclosureFixture()
        var engines = 0
        val workspace = BrowserWorkspace { if (engines++ == 0) engine else BrowserDisclosureFixture() }
        val state = FloatingMuxAIState()
        val owners = mutableSetOf<SemanticsOwner>()
        val platform = object : PlatformContext by PlatformContext.Empty {
            override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners += semanticsOwner }
                override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners -= semanticsOwner }
                override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
            }
        }
        FloatingMuxAIPage.publish(MuxPageContext("browser", GlobalProfileId, null), GlobalProfileId, profile)
        FloatingMuxAIPage.setMuxForeground(true)
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(800, 780),
                coroutineContext = coroutineContext, platformContext = platform)
            try {
                Surface.makeRasterN32Premul(800, 780).use { surface ->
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
                            (it.config.getOrNull(SemanticsProperties.ContentDescription)?.contains(label) == true ||
                                it.config.getOrNull(SemanticsProperties.Text)?.any { text -> text.text == label } == true) &&
                                it.config.getOrNull(SemanticsActions.OnClick)?.action != null
                        }, "Missing $label")
                        assertTrue(assertNotNull(node.config.getOrNull(SemanticsActions.OnClick)?.action)())
                        frame()
                    }
                    scene.setContent {
                        MostTheme {
                            Box {
                                BindMuxAIBrowser(api, profile, workspace) { visible }
                                BrowserWorkspaceHost(workspace, visible, onOpen = {
                                    workspace.select(it)
                                    visible = true
                                }) { modifier ->
                                    Box(modifier) {
                                        if (visible) BrowserScreen(workspace, active = true, onBack = { visible = false },
                                            onShare = state::open,
                                            onTakeOverPublic = { tab ->
                                                assertTrue(workspace.takeOverPublicTab(tab, tab.page.url, workspace.publicTurn))
                                            }, pageContent = { _, _ -> })
                                        else Text("Other Mux screen")
                                    }
                                }
                                AppFloatingMuxAI(api, enabled = workspace.sharingReady, state = state)
                            }
                        }
                    }
                    frame()
                    click("Share with Mux AI")
                    assertFalse(workspace.sharingReady)
                    assertTrue(sent.isEmpty())
                    ack.complete(Unit)
                    frame()
                    assertTrue(workspace.sharingReady)
                    val field = assertNotNull(nodes().firstOrNull {
                        it.config.getOrNull(SemanticsProperties.EditableText)?.text != "https://example.com/product" &&
                            it.config.getOrNull(SemanticsActions.SetText)?.action != null
                    })
                    assertTrue(assertNotNull(field.config.getOrNull(SemanticsActions.SetText)?.action)(AnnotatedString("Tap Details")))
                    frame()
                    click("Send")
                    assertEquals(JsonPrimitive("Tap Details"), sent.single()["text"])
                    assertEquals(JsonPrimitive("browser"), (sent.single()["context"] as JsonObject)["page_id"])
                    val original = assertNotNull(workspace.selected)
                    click("Back to Mux")
                    assertFalse(visible)
                    assertEquals(listOf(true), enabled)
                    assertTrue(emitRequest("click"))
                    frame()
                    assertEquals(listOf("ok", "ok"), replies.map { it.status })
                    assertTrue(engine.expanded)
                    click("Mux AI is using Browser")
                    assertTrue(visible)
                    assertTrue(workspace.selected === original)
                    click("Reload")
                    assertEquals(1L, engine.page.value.generation)
                    click("Back to Mux")
                    click("Stop sharing")
                    assertFalse(workspace.sharing)
                    assertTrue(emitRequest("click"))
                    frame()
                    assertEquals(2, replies.size)
                    assertEquals(listOf(true, false), enabled)
                    state.collapse()
                    assertTrue(wireEvents.tryEmit(buildJsonObject {
                        put("type", "muxai.browser_public_page")
                        put("profile_id", GlobalProfileId)
                        put("turn_id", "turn_public")
                        put("page", MostJson.encodeToJsonElement(BrowserPublicPage("https://example.net", "Public source",
                            "Page text from a public snapshot", "open_web")))
                    }))
                    frame()
                    val aiTab = assertNotNull(workspace.publicTab)
                    assertEquals(original, workspace.selected)
                    click("Mux AI is using Browser")
                    assertEquals(aiTab, workspace.selected)
                    val texts = nodes().flatMap { it.config.getOrNull(SemanticsProperties.Text).orEmpty().asSequence() }
                        .map { it.text }.toSet()
                    assertTrue("Opened and read example.net" in texts)
                    assertTrue("Page text from a public snapshot" in texts)
                    click("Take over")
                    assertEquals(aiTab.id, workspace.selected?.id)
                    assertEquals(listOf(original, workspace.selected), workspace.tabs)
                    assertFalse(workspace.sharing)
                    fun emitMatterPage(text: String) = wireEvents.tryEmit(buildJsonObject {
                        put("type", "muxai.browser_public_page")
                        put("profile_id", GlobalProfileId)
                        put("turn_id", "turn_matter")
                        put("page", MostJson.encodeToJsonElement(BrowserPublicPage("https://example.net", "Public source", text, "open_web")))
                    })
                    fun emitMatterStage(profileId: String, state: String) = wireEvents.tryEmit(buildJsonObject {
                        put("type", "followups.turn.stage")
                        put("profile_id", profileId)
                        put("turn_id", "turn_matter")
                        put("state", state)
                    })
                    assertTrue(emitMatterPage("Matter source"))
                    frame()
                    val matterPage = assertNotNull(workspace.publicTab).engine as BrowserPublicSnapshot
                    assertTrue(emitMatterStage(GlobalProfileId, "working"))
                    assertTrue(emitMatterStage("other", "completed"))
                    frame()
                    assertEquals("turn_matter", workspace.publicTurn)
                    assertTrue(emitMatterStage(GlobalProfileId, "completed"))
                    frame()
                    assertEquals(null, workspace.publicTurn)
                    assertTrue(emitMatterPage("Late source"))
                    frame()
                    assertEquals("Matter source", matterPage.content.value)
                    FloatingMuxAIPage.setMuxForeground(false)
                    frame()
                    assertEquals(listOf(true, false), enabled)
                    assertFalse(workspace.sharingReady)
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

private class BrowserDisclosureFixture : BrowserEngine {
    override val page = mutableStateOf(BrowserPage(url = "https://example.com/product", title = "Synthetic product"))
    var expanded = false
        private set
    override fun load(url: String) = Unit
    override fun back() = Unit
    override fun forward() = Unit
    override fun reload() { page.value = page.value.copy(generation = page.value.generation + 1) }
    override fun scroll(direction: Int) = Unit
    override fun stop() = Unit
    override fun close() = Unit
    override suspend fun evaluate(script: String): String {
        if (script != BrowserDocumentScript) {
            assertTrue(script.contains("activate();"))
            expanded = true
            return "{\"activated\":true}"
        }
        return Json.encodeToString(BrowserDocument.serializer(), BrowserDocument(page.value.url, page.value.title,
            "Product", listOf(BrowserTarget("Details", "disclosure"))))
    }
}
