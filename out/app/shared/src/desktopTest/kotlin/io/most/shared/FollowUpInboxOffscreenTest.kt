package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.graphics.toComposeImageBitmap
import androidx.compose.ui.graphics.toPixelMap
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.pointer.PointerEventType
import java.awt.Canvas
import java.awt.event.KeyEvent as AwtKeyEvent
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.IntSize
import org.jetbrains.skia.Surface
import androidx.compose.ui.unit.Density
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import java.awt.image.BufferedImage
import java.nio.file.Files
import javax.imageio.ImageIO
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue
import kotlin.test.assertFailsWith

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class)
class FollowUpInboxOffscreenTest {
    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun nativeThreadMarksDisplayedSequenceAndOpensDetailsOnBothWidths() = runTest {
        for (width in listOf(350, 1024)) {
            val requests = mutableListOf<Pair<String, JsonObject>>()
            val api = Api(object : CoreClient {
                override val events = MutableSharedFlow<JsonObject>()
                override suspend fun call(method: String, params: JsonObject): JsonElement {
                    requests += method to params
                    return Json.parseToJsonElement(when (method) {
                        "accounts.list", "followups.triggers" -> "[]"
                        "followups.get" -> if (width == 350) """{"id":17,"revision":9,"title":"Fixture","status":"open","timeline":[]}"""
                            else """{"id":17,"revision":9,"title":"Fixture","status":"open","unread":true,
                            "timeline":[{"revision":3,"sequence":41,"ts":10,"kind":"user","text":"First message"}]}"""
                        "followups.mark_read" -> "{}"
                        "followups.turn" -> """{"turn_id":"fixture-turn"}"""
                        else -> error(method)
                    })
                }
            })
            val scene = ImageComposeScene(width, 660, Density(1f), coroutineContext = coroutineContext) {
                MaterialTheme {
                    FollowUpPage(api, "fixture-profile", 17, onBack = {}, onSource = { _, _ -> })
                }
            }
            try {
                repeat(3) { scene.render().close(); runCurrent() }
                val read = requests.singleOrNull { it.first == "followups.mark_read" }?.second
                if (width == 350) assertEquals(null, read) else {
                    assertEquals(41L, read?.long("through_revision"))
                    assertEquals("fixture-profile", read?.get("profile_id")?.jsonPrimitive?.content)
                }
                assertEquals(false, requests.any { it.first == "followups.triggers" })
                val details = Offset(width / 2f, 90f)
                scene.sendPointerEvent(PointerEventType.Press, details, type = PointerType.Touch)
                scene.sendPointerEvent(PointerEventType.Release, details, type = PointerType.Touch)
                repeat(3) { scene.render().close(); runCurrent() }
                assertEquals(17L, requireNotNull(requests.singleOrNull { it.first == "followups.triggers" }) { "Details at $width: $requests" }.second.long("id"))
                assertEquals(false, requests.any { it.first == "followups.turn" })
                fun tap(x: Float, y: Float) {
                    val point = Offset(x, y)
                    scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                    scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
                }
                tap(50f, 633f)
                repeat(2) { scene.render().close(); runCurrent() }
                val keyboard = Canvas()
                "Check the fixture".forEach { character ->
                    val typed = AwtKeyEvent(keyboard, AwtKeyEvent.KEY_TYPED, 0, 0, AwtKeyEvent.VK_UNDEFINED, character)
                    assertEquals(true, scene.sendKeyEvent(
                        KeyEvent(Key.Unknown, KeyEventType.Unknown, character.code, nativeEvent = typed),
                    ))
                }
                repeat(2) { scene.render().close(); runCurrent() }
                assertEquals(false, requests.any { it.first == "followups.turn" })
                tap(width - 27f, 633f)
                repeat(3) { scene.render().close(); runCurrent() }
                assertEquals("""{"profile_id":"fixture-profile","id":17,"text":"Check the fixture"}""",
                    requireNotNull(requests.singleOrNull { it.first == "followups.turn" }) { "Send at $width: $requests" }.second.toString())
            } finally { scene.close() }
        }
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun actualChannelScreenStillSubmitsThroughItsNativeRoute() = runTest {
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            assertNativeChannelRoute()
        } finally {
            Dispatchers.resetMain()
        }
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    private fun TestScope.assertNativeChannelRoute() {
        val sends = mutableListOf<JsonObject>()
        val item = Item(51, conversationId = 17, fromMe = true, summary = "An earlier fixture")
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "conversation.get" -> MostJson.encodeToJsonElement(
                    Conversation(17, accountId = "fixture-account", network = "signal", title = "Fixture chat"),
                )
                "channel.items" -> buildJsonArray { add(MostJson.encodeToJsonElement(item)) }
                "channel.features" -> MostJson.encodeToJsonElement(ChatFeatures(send = true))
                "draft.get", "prefs.get" -> buildJsonObject {}
                "channel.send" -> { sends += params; MostJson.encodeToJsonElement(item.copy(id = 52)) }
                "accounts.list" -> buildJsonArray {}
                else -> JsonNull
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
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(360, 660),
            coroutineContext = coroutineContext, platformContext = platform)
        Surface.makeRasterN32Premul(360, 660).use { surface ->
            var frameTime = 0L
            fun frame() {
                scene.render(surface.canvas.asComposeCanvas(), frameTime * 1_000_000)
                frameTime += 16
                runCurrent()
            }
            fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
                yield(this@descendants)
                children.forEach { yieldAll(it.descendants()) }
            }
            fun awaitNode(label: String, predicate: (SemanticsNode) -> Boolean): SemanticsNode {
                repeat(60) {
                    frame()
                    owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
                        .firstOrNull(predicate)?.let { return it }
                }
                error("Missing $label in the actual Channel screen")
            }
            try {
                scene.setContent { MaterialTheme { ChannelScreen(api, 17, "Fixture chat", onBack = {}) } }
                val field = awaitNode("message composer") { it.config.getOrNull(SemanticsActions.SetText) != null }
                val setText = assertNotNull(field.config.getOrNull(SemanticsActions.SetText)?.action)
                assertTrue(setText(AnnotatedString("Normal reply")))
                val send = awaitNode("enabled Send action") {
                    it.config.getOrNull(SemanticsActions.OnClick)?.label == "Send" &&
                        !it.config.contains(SemanticsProperties.Disabled)
                }
                assertEquals(emptyList(), sends)
                assertTrue(assertNotNull(send.config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                repeat(8) { frame() }
                assertEquals(17L, sends.single().long("conversation_id"))
                assertEquals("Normal reply", sends.single()["text"]?.jsonPrimitive?.content)
            } finally { scene.close() }
        }
    }

    @Test
    fun confirmTriggerUsesDisplayedReviewAndExactSemanticRevision() = runTest {
        var calls = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls++
                assertEquals("followups.resolve_trigger", method)
                assertEquals("""{"profile_id":"fixture-profile","id":17,"sequence":41,"expected_revision":9}""",
                    params.toString())
                return Json.parseToJsonElement("""{"id":17,"revision":10,"title":"Fixture","status":"open"}""")
            }
        })
        val review = FollowUpThreadEntry(9, 41, 10, "trigger", text = "Disable the matched trigger", status = "review")
        val current = FollowUp(17, 9, "Fixture", "open", timeline = listOf(review))
        for (command in listOf("apply trigger 40", "apply trigger", "apply trigger 41 later", "apply trigger 9999999999999999999999")) {
            assertEquals(true, isTriggerReviewCommand(command))
            assertFailsWith<CoreError> { api.confirmFollowUpTrigger("fixture-profile", current, command) }
        }
        assertFailsWith<CoreError> {
            api.confirmFollowUpTrigger("fixture-profile", current.copy(revision = 10), "apply trigger 41")
        }
        assertFailsWith<CoreError> {
            api.confirmFollowUpTrigger("fixture-profile", current.copy(timeline = listOf(review.copy(text = ""))), "apply trigger 41")
        }
        assertEquals(false, isTriggerReviewCommand("Can you check trigger 41?"))
        assertEquals(0, calls)
        assertEquals(10L, api.confirmFollowUpTrigger("fixture-profile", current, "apply trigger 41").revision)
        assertEquals(1, calls)
    }

    @Test
    fun aiContextUsesNativeExactRowTapAndExcludesPast() {
        val past = FollowUp(12, 1, "Past fixture", "done", summary = "Closed")
        val current = FollowUp(17, 1, "Active fixture", "open", summary = "Compare both quotes")
        var opened: Long? = null
        val scene = ImageComposeScene(350, 220, Density(1f)) {
            MaterialTheme {
                androidx.compose.foundation.layout.Column { FollowUpAIContext(listOf(past, current)) { opened = it } }
            }
        }
        try {
            scene.render().close()
            fun tap(y: Float) {
                val point = Offset(100f, y)
                scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
            }
            tap(20f)
            scene.render().close()
            tap(80f)
            assertEquals(17L, opened)
        } finally { scene.close() }
    }

    @Test
    fun unreadPreviewShowsAuthorizedContentAndFallsBackWithoutIt() {
        val latest = FollowUpThreadEntry(1, 4, 15, "tool", text = "Opened the exact listing", reason = "Compare the price")
        val row = FollowUp(7, 1, "Buy a computer", "waiting", nextAction = "Compare offers", latestEntry = latest)
        assertEquals("Compare offers", row.rowPreview())
        assertEquals("Compare the price", row.copy(unread = true).rowPreview())
        assertEquals("Two sellers replied", row.copy(unread = true,
            latestEntry = latest.copy(kind = "assistant", text = "Two sellers\nreplied")).rowPreview())
        assertEquals("Linked listing", row.copy(unread = true,
            latestEntry = latest.copy(text = "", reason = "", title = "Linked listing")).rowPreview())
        assertEquals("Tool activity", row.copy(unread = true,
            latestEntry = latest.copy(text = "", reason = "")).rowPreview())
    }

    @Test
    fun rowDrawsBirthdayAvatarAndRejectsExternalPersonPicture() {
        val birthday = FollowUpAvatar("linked", link = FollowUpLink("event", 42),
            title = "Fixture event", eventType = "birthday", allDay = true)
        assertEquals(CalendarEventAvatarKind.Birthday, birthday.eventKind)
        val person = FollowUpAvatar("linked", link = FollowUpLink("person", 2),
            pictureUri = "https://example.com/avatar.png")
        assertEquals("", person.localPicture)
        val local = "mxc://most.local/" + "a".repeat(64)
        assertEquals(local, person.copy(pictureUri = local).localPicture)
        for (width in listOf(350, 1024)) {
            fun pixel(avatar: FollowUpAvatar): Color {
                val scene = ImageComposeScene(width, 100, Density(1f)) {
                    MaterialTheme { FollowUpRow(FollowUp(17, 2, "Fixture", "waiting", avatar = avatar)) {} }
                }
                return try {
                    scene.render().use { image -> image.toComposeImageBitmap().toPixelMap()[36, 17] }
                } finally { scene.close() }
            }
            assertEquals(Color(CalendarEventAvatarKind.Birthday.backgroundArgb), pixel(birthday))
            assertEquals(pixel(person.copy(pictureUri = "")), pixel(person))
        }
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun localContactAvatarUsesOneCachedDecodeAcrossRows() = runTest {
        val fixture = Files.createTempFile("mux-followup-avatar-fixture", ".png")
        try {
            val bitmap = BufferedImage(8, 8, BufferedImage.TYPE_INT_ARGB)
            for (y in 0 until 8) for (x in 0 until 8) bitmap.setRGB(x, y, 0xff207048.toInt())
            ImageIO.write(bitmap, "png", fixture.toFile())
            val local = "mxc://most.local/" + "b".repeat(64)
            var reads = 0
            val api = Api(object : CoreClient {
                override val events = MutableSharedFlow<JsonObject>()
                override suspend fun call(method: String, params: JsonObject): JsonElement {
                    assertEquals("media.path", method)
                    assertEquals(local, params["uri"]?.jsonPrimitive?.content)
                    reads++
                    return buildJsonObject { put("path", fixture.toString()) }
                }
            })
            val avatar = FollowUpAvatar("linked", link = FollowUpLink("person", 2), pictureUri = local)
            val row = FollowUp(17, 2, "Fixture", "waiting", avatar = avatar)
            for (width in listOf(350, 1024)) {
                val scene = ImageComposeScene(width, 100, Density(1f), coroutineContext = coroutineContext) {
                    MaterialTheme { FollowUpRow(row, api) {} }
                }
                try {
                    val expected = Color(0xff207048)
                    var actual = Color.Unspecified
                    for (attempt in 1..25) {
                        scene.render().use { actual = it.toComposeImageBitmap().toPixelMap()[36, 17] }
                        if (actual == expected) break
                        runCurrent()
                        withContext(Dispatchers.IO) { delay(10) }
                    }
                    assertEquals(expected, actual)
                } finally { scene.close() }
            }
            assertEquals(1, reads)
        } finally { Files.deleteIfExists(fixture) }
    }

    @Test
    fun followUpEvidenceRejectsDifferentNativeTarget() {
        val person = FollowUpLink("person", 2)
        assertEquals(true, person.matches(MuxAILinkDestination(personId = 2)))
        assertEquals(false, person.matches(MuxAILinkDestination(conversationId = 2)))
        val chat = FollowUpLink("chat", 7)
        assertEquals(true, chat.matches(MuxAILinkDestination(conversationId = 7)))
        assertEquals(false, chat.matches(MuxAILinkDestination(conversationId = 8)))
    }

    @Test
    fun toolReasonStaysSeparateFromArguments() {
        val item = MuxAIItem(kind = "tool_call", tool = "open_chat", reason = "Locate the exact source")
        val card = muxAICardView(item) as MuxAICardView.ToolCall
        assertEquals(item.reason, card.reason)
        assertEquals(emptyList(), card.args)
    }

    @Test
    fun singleFeedKeepsLatestRevisionAndOrdersPastByCloseTime() {
        val open = FollowUp(7, 1, "First", "open", activity = 30)
        val closed = open.copy(revision = 2, status = "done", activity = 40, closed = 40)
        val old = FollowUp(8, 1, "Older", "dismissed", activity = 70, closed = 20)
        val waiting = FollowUp(9, 1, "Waiting", "waiting", activity = 10)
        val (active, past) = followUpSections(listOf(open, waiting), listOf(old, closed))
        assertEquals(listOf(9L), active.map { it.id })
        assertEquals(listOf(7L, 8L), past.map { it.id })
        assertEquals(railViewIcon(RailView.FollowUps), Glyphs.Check)
        kotlin.test.assertNotEquals(railViewIcon(RailView.FollowUps), railViewIcon(RailView.SendLater))
    }

    @Test
    fun scopeAndPastAreExplicitAndRowsDeduplicateAndInterleave() = runTest {
        val requests = mutableListOf<JsonObject>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("followups.list", method)
                requests += params
                return buildJsonArray {
                    add(buildJsonObject {
                        put("id", 7)
                        put("revision", 2)
                        put("title", "Collect fixture")
                        put("status", "done")
                        put("activity_ts", 20)
                        put("closed_ts", 30)
                    })
                }
            }
        })
        val results = api.followUps("fixture-profile", true, "  fixture ", HubFilter(
            accountIds = listOf("account-a", "account-b"), networks = listOf("email"), unreadOnly = true,
        ))
        assertEquals(listOf(7L), results.map { it.id })
        assertEquals(listOf("account-a", "account-b"), requests.map { it["account_id"]?.jsonPrimitive?.contentOrNull })
        requests.forEach {
            assertEquals("past", it["bucket"]?.jsonPrimitive?.content)
            assertEquals("email", it["network"]?.jsonPrimitive?.content)
            assertEquals("fixture", it["query"]?.jsonPrimitive?.content)
            assertEquals("fixture-profile", it["profile_id"]?.jsonPrimitive?.content)
            assertEquals("true", it["unread_only"]?.jsonPrimitive?.content)
        }
        val feed = mergeFollowUpFeed(
            listOf(Thread("new", lastActivityTs = 25), Thread("old", lastActivityTs = 15)), results + results,
        )
        assertEquals(listOf("new", "7", "old"), feed.map { it.thread?.id ?: it.followUp?.id.toString() })
    }

    @Test
    fun nativeRowTapsUseExactIdAtPhoneAndWideWidths() {
        for (width in listOf(350, 1024)) {
            var opened: Long? = null
            val scene = ImageComposeScene(width, 100, Density(1f, 1.25f)) {
                MaterialTheme {
                    FollowUpRow(FollowUp(17, 2, "Collect fixture", "waiting", "Two replies")) { opened = 17 }
                }
            }
            try {
                scene.render().close()
                val tap = Offset(width / 2f, 20f)
                scene.sendPointerEvent(PointerEventType.Press, tap, type = PointerType.Touch)
                scene.sendPointerEvent(PointerEventType.Release, tap, type = PointerType.Touch)
                assertEquals(17L, opened)
            } finally { scene.close() }
        }
    }
}
