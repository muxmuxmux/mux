package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import org.jetbrains.skia.Surface
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalComposeUiApi::class)
class ConversationProfileOffscreenTest {
    @Test
    fun messengerUsesTheSharedOverflowAndDispatchesTheSelectedAction() {
        val merged = mutableListOf<Long>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()

            override suspend fun call(method: String, params: JsonObject) = when (method) {
                "group.get" -> {
                    assertEquals(7L, params.long("conversation_id"))
                    MostJson.encodeToJsonElement(group("messenger"))
                }
                "prefs.get" -> buildJsonObject {}
                else -> error("Unexpected fixture request: $method")
            }
        })
        val scene = ImageComposeScene(360, 360, Density(1f)) {
            MaterialTheme {
                GroupProfileScreen(api, conversationId = 7, onBack = {}, onMerge = { merged += it },
                    onOpenConversation = { _, _ -> }, onOpenPerson = {})
            }
        }
        try {
            // Let the fixture load and the popup finish its enter transition before tapping.
            for (millis in 0L..64L step 16) scene.render(millis * 1_000_000).close()
            scene.tap(Offset(336f, 32f), 72L)
            for (millis in 96L..320L step 16) scene.render(millis * 1_000_000).close()
            assertTrue(merged.isEmpty())
            scene.tap(Offset(315f, 184f), 360L)
            scene.render(400_000_000).close()
            assertEquals(listOf(7L), merged)
        } finally {
            scene.close()
        }
    }

    @Test
    fun localGroupActionsDependOnTheGroupRatherThanTheProvider() {
        val expected = listOf("Edit group name", "Choose photo", "Merge…", "Pin")
        for (network in listOf("messenger", "whatsapp", "telegram", "signal", "discord", "slack", "matrix", "imessage")) {
            assertEquals(expected, labels(group(network)), network)
        }
        val linked = group("messenger").copy(merged = true, pinned = true,
            conversations = group("messenger").conversations + PersonChannel(8, network = "telegram", kind = "group"))
        assertEquals(expected.dropLast(1) + "Unpin", labels(linked))
        assertTrue(labels(null).isEmpty())
        assertTrue(labels(group("messenger", archived = true)).isEmpty())
        assertTrue(labels(group("messenger").copy(conversations = listOf(PersonChannel(7, kind = "dm")))).isEmpty())
    }

    @OptIn(InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
    @Test
    fun aFailedRefreshKeepsTheGroupShownAndTheNextOneClearsItsError() = runTest {
        val pushed = MutableSharedFlow<JsonObject>(extraBufferCapacity = 4)
        var failing = false
        val api = Api(object : CoreClient {
            override val events = pushed
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "group.get" -> if (failing) error("The core is busy") else MostJson.encodeToJsonElement(group("messenger"))
                else -> buildJsonObject {}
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
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 640), coroutineContext = coroutineContext,
            platformContext = platform)
        try {
            Surface.makeRasterN32Premul(360, 640).use { surface ->
                fun settle() = repeat(6) {
                    scene.render(surface.canvas.asComposeCanvas(), testScheduler.currentTime * 1_000_000)
                    advanceTimeBy(16)
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                fun shown(text: String) = owners.any { owner -> owner.rootSemanticsNode.nodes().any { node ->
                    node.config.getOrNull(SemanticsProperties.Text)?.any { it.text == text } == true
                } }
                fun groupChanges() {
                    assertTrue(pushed.tryEmit(buildJsonObject { put("type", "people.changed") }))
                    settle()
                }
                scene.setContent {
                    MaterialTheme {
                        GroupProfileScreen(api, conversationId = 7, onBack = {}, onMerge = {}, onOpenConversation = { _, _ -> }, onOpenPerson = {})
                    }
                }
                settle()
                assertTrue(shown("Example group"))
                failing = true
                groupChanges()
                assertTrue(shown("Example group"), "a failed refresh replaced the group")
                assertTrue(shown("The core is busy"))
                failing = false
                groupChanges()
                assertTrue(shown("Example group"))
                assertFalse(shown("The core is busy"))
            }
        } finally {
            scene.close()
        }
    }

    private fun group(network: String, archived: Boolean = false) = GroupDetail(
        id = 7, threadId = "group:7", title = "Example group",
        conversations = listOf(PersonChannel(7, network = network, kind = "group", archiveReadOnly = archived)),
    )

    private fun labels(group: GroupDetail?) = groupProfileActions(group, {}, {}, {}, {}).map { it.label }

    private fun ImageComposeScene.tap(target: Offset, millis: Long) {
        sendPointerEvent(PointerEventType.Press, target, timeMillis = millis, type = PointerType.Mouse,
            buttons = PointerButtons(isPrimaryPressed = true))
        sendPointerEvent(PointerEventType.Release, target, timeMillis = millis + 8, type = PointerType.Mouse,
            buttons = PointerButtons())
    }
}
