package io.most.shared

import androidx.compose.material3.MaterialTheme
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
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.assertNull
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class MuxAIEndpointEditorOffscreenTest {
    @Test
    fun endpointTestRequiresCertificateApprovalAndDoesNotSaveTheDraft() = runTest {
        val methods = mutableListOf<String>()
        val updates = mutableListOf<JsonObject>()
        val tests = mutableListOf<JsonObject>()
        val origin = "https://new.example.invalid"
        val fingerprint = "ab".repeat(32)
        val challenge = Json.decodeFromString<JsonObject>("""{"origin":"$origin","sha256":"$fingerprint"}""")
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                methods += method
                return when (method) {
                    "muxai.providers" -> Json.decodeFromString(
                        """{"providers":[{"id":"muxai:fixture","kind":"endpoint","label":"Saved label","base_url":"http://example.invalid/v1","model":"fixture-model","ready":true}],"selected":{"provider_id":"muxai:fixture"}}""",
                    )
                    "muxai.update_endpoint" -> {
                        updates += params
                        Json.decodeFromString("""{"id":"muxai:fixture"}""")
                    }
                    "muxai.discover_models" -> {
                        tests += params
                        if (params["certificate"] == challenge) Json.decodeFromString(
                            """{"models":[{"id":"fixture-model"}],"base_url":"$origin/v1"}""",
                        ) else Json.decodeFromString("""{"certificate":$challenge}""")
                    }
                    else -> error("Unexpected call: $method")
                }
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
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(600, 900),
            coroutineContext = coroutineContext, platformContext = platform)
        Surface.makeRasterN32Premul(600, 900).use { surface ->
            var time = 0L
            fun frame() = repeat(30) {
                scene.render(surface.canvas.asComposeCanvas(), time * 1_000_000)
                time += 16
                runCurrent()
            }
            fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                yield(this@nodes)
                children.forEach { yieldAll(it.nodes()) }
            }
            fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
            fun click(text: String) {
                val node = assertNotNull(nodes().firstOrNull {
                    it.config.getOrNull(SemanticsProperties.Text)?.any { label -> label.text == text } == true &&
                        it.config.getOrNull(SemanticsActions.OnClick) != null
                }, "Missing $text")
                assertTrue(assertNotNull(node.config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                frame()
            }
            fun field(value: String) = nodes().firstOrNull {
                it.config.getOrNull(SemanticsProperties.EditableText)?.text == value &&
                    it.config.getOrNull(SemanticsActions.SetText)?.action != null
            }
            try {
                scene.setContent { MaterialTheme { MuxAISettingsSection(api) } }
                frame()
                assertTrue("muxai.providers" in methods)
                val initial = methods.toList()
                click("Edit")
                val label = assertNotNull(field("Saved label"))
                val change = assertNotNull(label.config.getOrNull(SemanticsActions.SetText)?.action)
                assertTrue(change(AnnotatedString("Draft label")))
                frame()
                assertNotNull(field("Draft label"))
                click("Cancel")
                assertEquals(null, field("Draft label"))
                click("Edit")
                assertNotNull(field("Saved label"))
                assertEquals(null, field("Draft label"))
                assertEquals(initial, methods)
                val url = assertNotNull(field("http://example.invalid/v1"))
                val changeUrl = assertNotNull(url.config.getOrNull(SemanticsActions.SetText)?.action)
                assertTrue(changeUrl(AnnotatedString("$origin/v1")))
                val model = assertNotNull(field("fixture-model"))
                val clearModel = assertNotNull(model.config.getOrNull(SemanticsActions.SetText)?.action)
                assertTrue(clearModel(AnnotatedString("")))
                frame()
                assertEquals(initial, methods)
                click("Test")
                click("Don't allow")
                assertEquals(1, tests.size)
                assertEquals(emptyList(), updates)
                click("Test")
                click("Allow")
                assertEquals(3, tests.size)
                assertEquals(emptyList(), updates)
                val firstTest = tests.first()
                assertEquals(JsonPrimitive("muxai:fixture"), firstTest["id"])
                assertEquals(JsonPrimitive("$origin/v1"), firstTest["base_url"])
                assertEquals(JsonPrimitive("keep"), firstTest["key_action"])
                assertNull(firstTest["key"])
                assertNull(firstTest["certificate"])
                assertEquals(challenge, tests.last()["certificate"])
                click("Save")
                val update = updates.single()
                assertEquals(JsonPrimitive("$origin/v1"), update["base_url"])
                assertEquals(JsonPrimitive(""), update["model"])
                assertEquals(JsonPrimitive("keep"), update["key_action"])
                assertEquals(challenge, update["certificate"])
                assertNull(update["key"])
                assertEquals(initial + List(3) { "muxai.discover_models" } + listOf("muxai.update_endpoint", "muxai.providers"), methods)
            } finally {
                scene.close()
            }
        }
    }
}
