package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.remember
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

@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class)
class FollowUpInboxOffscreenTest {
    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun nativeThreadMarksDisplayedSequenceAndOpensDetailsOnBothWidths() = runTest {
        for (width in listOf(350, 1024)) {
            val requests = mutableListOf<Pair<String, JsonObject>>()
            var blockedActionRecorded = false
            var resolutionState: String? = null
            var directUpdateSaved = false
            var showCreation = false
            var sourceAvailable = true
            val opened = mutableListOf<Long>()
            val originalLink = "mux-local://v1/fixture." + "x".repeat(43)
            val eventStream = MutableSharedFlow<JsonObject>()
            val api = Api(object : CoreClient {
                override val events = eventStream
                override suspend fun call(method: String, params: JsonObject): JsonElement {
                    requests += method to params
                    return Json.parseToJsonElement(when (method) {
                        "accounts.list" -> "[]"
                        "followups.get" -> if (showCreation) """{"id":17,"revision":13,"title":"Fixture","status":"open",
                            "links":[{"kind":"chat","id":322,"title":"Later-only source"}],
                            "timeline":[{"revision":1,"sequence":40,"ts":9,"kind":"update","text":"Created Matter","status":"matter_created",
                            "creation":{"content":"Original Matter notes","next_action":"Original next action"},
                            "links":[{"kind":"chat","id":321,"conversation_id":321,"title":"Original source","link":"$originalLink"}]}]}"""
                            else if (directUpdateSaved) """{"id":17,"revision":12,"title":"Fixture","status":"open",
                            "next_action":"Check the new estimate",
                            "timeline":[{"revision":11,"sequence":45,"ts":13,"kind":"outcome","text":"Approval requested","status":"pending","approval_id":"prior-review"},
                            {"revision":11,"sequence":46,"ts":14,"kind":"outcome","text":"mux.update_matter: cancelled","status":"cancelled","approval_id":"prior-review"},
                            {"revision":12,"sequence":47,"ts":15,"kind":"update","text":"Updated Matter"}]}"""
                            else if (resolutionState != null) """{"id":17,"revision":${if (resolutionState == "done") 10 else 11},
                            "title":"Fixture","status":"$resolutionState",
                            "timeline":[{"revision":10,"sequence":44,"ts":12,"kind":"update","text":"Updated follow-up","status":"matter_resolved"}]}"""
                            else if (blockedActionRecorded) """{"id":17,"revision":9,"title":"Fixture","status":"open",
                            "timeline":[{"revision":9,"sequence":43,"ts":11,"kind":"outcome","status":"review_outside_matter",
                            "text":"This action needs approval. Open Mux AI or use the relevant editor to review it."}]}"""
                            else if (width == 350) """{"id":17,"revision":9,"title":"Fixture","status":"open","content":"Fixture matter notes","timeline":[]}"""
                            else """{"id":17,"revision":9,"title":"Fixture","status":"open","content":"Fixture matter notes","unread":true,
                            "timeline":[{"revision":3,"sequence":41,"ts":10,"kind":"user","text":"First message"}]}"""
                        "followups.mark_read" -> "{}"
                        "muxai.resolve_link" -> {
                            assertEquals(originalLink, params["link"]?.jsonPrimitive?.content)
                            assertEquals("fixture-profile", params["profile_id"]?.jsonPrimitive?.content)
                            if (!sourceAvailable) throw CoreError("Source unavailable")
                            """{"conversation_id":321}"""
                        }
                        "followups.turn" -> {
                            val local = blockedActionRecorded
                            val turn = if (local) "direct-update" else "blocked-action"
                            if (local) directUpdateSaved = true else blockedActionRecorded = true
                            eventStream.emit(buildJsonObject {
                                put("type", FollowUpsChanged)
                                put("profile_id", "fixture-profile")
                                put("id", 17)
                                put("revision", if (local) 12 else 9)
                            })
                            eventStream.emit(buildJsonObject {
                                put("type", "followups.turn.stage")
                                put("profile_id", "fixture-profile")
                                put("id", 17)
                                put("turn_id", turn)
                                put("state", "completed")
                            })
                            """{"turn_id":"$turn"}"""
                        }
                        else -> error(method)
                    })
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
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(width, 660),
                coroutineContext = coroutineContext, platformContext = platform)
            Surface.makeRasterN32Premul(width, 660).use { surface ->
                var nanos = 0L
                fun frame() {
                    scene.render(surface.canvas.asComposeCanvas(), nanos)
                    nanos += 16_000_000
                    runCurrent()
                }
                fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
                    yield(this@descendants)
                    children.forEach { yieldAll(it.descendants()) }
                }
                fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
                fun sees(text: String): Boolean = nodes().any {
                    it.config.getOrNull(SemanticsProperties.Text).orEmpty().any { label -> label.text == text }
                }
                fun awaitText(text: String) {
                    repeat(36) {
                        if (sees(text)) return
                        frame()
                    }
                    assertTrue(sees(text), "Expected '$text' in the Matter timeline at $width")
                }
                try {
                    scene.setContent {
                        MaterialTheme { FollowUpPage(api, "fixture-profile", 17, onBack = {}, onSource = { _, target ->
                            opened.add(target.conversationId)
                        }) }
                    }
                    repeat(3) { frame() }
                    val read = requests.singleOrNull { it.first == "followups.mark_read" }?.second
                    if (width == 350) assertEquals(null, read) else {
                        assertEquals(41L, read?.long("through_revision"))
                        assertEquals("fixture-profile", read?.get("profile_id")?.jsonPrimitive?.content)
                    }
                    assertTrue(sees("Matter details"), "Collapsed Details at $width")
                    val detailsBounds = assertNotNull(nodes().firstOrNull {
                        it.config.getOrNull(SemanticsActions.OnClick)?.label == "Show Matter details"
                    }).boundsInRoot
                    assertTrue(detailsBounds.left >= 16f && detailsBounds.right <= width - 16f)
                    assertEquals(false, sees("Fixture matter notes"))
                    assertEquals(false, requests.any { it.first == "followups.triggers" })
                    val details = Offset(width / 2f, 90f)
                    scene.sendPointerEvent(PointerEventType.Press, details, type = PointerType.Touch)
                    scene.sendPointerEvent(PointerEventType.Release, details, type = PointerType.Touch)
                    repeat(3) { frame() }
                    assertTrue(nodes().any { it.config.getOrNull(SemanticsActions.OnClick)?.label == "Hide Matter details" })
                    assertTrue(sees("Fixture matter notes"), "Rendered Matter notes at $width")
                    assertEquals(false, requests.any { it.first == "followups.triggers" })
                    assertEquals(false, requests.any { it.first == "followups.turn" })
                    fun tap(x: Float, y: Float) {
                        val point = Offset(x, y)
                        scene.sendPointerEvent(PointerEventType.Press, point, type = PointerType.Touch)
                        scene.sendPointerEvent(PointerEventType.Release, point, type = PointerType.Touch)
                    }
                    val keyboard = Canvas()
                    fun typeMatterReply(reply: String) {
                        tap(50f, 633f)
                        repeat(2) { frame() }
                        reply.forEach { character ->
                            val typed = AwtKeyEvent(keyboard, AwtKeyEvent.KEY_TYPED, 0, 0, AwtKeyEvent.VK_UNDEFINED, character)
                            assertEquals(true, scene.sendKeyEvent(
                                KeyEvent(Key.Unknown, KeyEventType.Unknown, character.code, nativeEvent = typed),
                            ))
                        }
                        repeat(2) { frame() }
                    }
                    typeMatterReply("Create a calendar event")
                    assertEquals(false, requests.any { it.first == "followups.turn" })
                    tap(width - 27f, 633f)
                    repeat(3) { frame() }
                    assertEquals("""{"profile_id":"fixture-profile","id":17,"text":"Create a calendar event"}""",
                        requireNotNull(requests.singleOrNull { it.first == "followups.turn" }) { "Send at $width: $requests" }.second.toString())
                    assertEquals(false, requests.any { it.first == "followups.triggers" })
                    awaitText("Action not run")
                    awaitText("This action needs approval. Open Mux AI or use the relevant editor to review it.")
                    assertEquals(false, sees("Allow once"))
                    assertEquals(false, sees("Matter updated"))
                    fun hasResolutionBadge() = nodes().any {
                        it.config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().contains("Matter resolved")
                    }
                    for ((status, revision) in listOf("done" to 10, "open" to 11)) {
                        resolutionState = status
                        eventStream.emit(buildJsonObject {
                            put("type", FollowUpsChanged)
                            put("profile_id", "fixture-profile")
                            put("id", 17)
                            put("revision", revision)
                        })
                        repeat(5) { frame() }
                        assertTrue(sees("Matter resolved"), "Resolution history at $width after $status")
                        assertEquals(status == "done", hasResolutionBadge(), "Current resolution badge at $width after $status")
                    }
                    val directReply = "Update the next action to check the new estimate"
                    val replaceText = assertNotNull(nodes().firstNotNullOfOrNull {
                        it.config.getOrNull(SemanticsActions.SetText)?.action
                    }, "Editable Matter composer after a blocked action at $width")
                    assertTrue(replaceText(AnnotatedString(directReply)))
                    repeat(6) { frame() }
                    assertEquals(1, requests.count { it.first == "followups.turn" })
                    val sendReply = assertNotNull(nodes().firstOrNull {
                        it.config.getOrNull(SemanticsActions.OnClick)?.label == "Send" &&
                            !it.config.contains(SemanticsProperties.Disabled)
                    }, "Enabled Matter reply action after a blocked action at $width")
                    assertTrue(assertNotNull(sendReply.config.getOrNull(SemanticsActions.OnClick)?.action).invoke())
                    repeat(6) { frame() }
                    assertEquals(2, requests.count { it.first == "followups.turn" })
                    assertEquals(directReply, requests.last { it.first == "followups.turn" }.second["text"]?.jsonPrimitive?.content)
                    assertEquals(false, requests.any { it.first == "followups.pending_review" || it.first == "muxai.decide" })
                    awaitText("Matter updated")
                    assertEquals(false, sees("Allow once"))
                    if (!sees("Review requested · Cancelled")) {
                        val scrollToEntry = assertNotNull(nodes().firstNotNullOfOrNull {
                            it.config.getOrNull(SemanticsActions.ScrollToIndex)?.action
                        }, "Matter timeline scroll action at $width")
                        // The reverse-layout timeline puts the prior review two rows above the saved update.
                        assertTrue(scrollToEntry(2))
                    }
                    awaitText("Review requested · Cancelled")
                    val collapseDetails = assertNotNull(nodes().firstNotNullOfOrNull {
                        it.config.getOrNull(SemanticsActions.OnClick)?.takeIf { action -> action.label == "Hide Matter details" }?.action
                    })
                    assertTrue(collapseDetails())
                    showCreation = true
                    eventStream.emit(buildJsonObject {
                        put("type", FollowUpsChanged)
                        put("profile_id", "fixture-profile")
                        put("id", 17)
                        put("revision", 13)
                    })
                    awaitText("Matter created")
                    awaitText("Original Matter notes")
                    awaitText("Original next action")
                    assertEquals(false, sees("Created Matter"))
                    assertEquals(false, sees("Later-only source"))
                    val openOriginal = assertNotNull(nodes().firstNotNullOfOrNull { node ->
                        node.config.getOrNull(SemanticsActions.OnClick)?.action?.takeIf {
                            node.descendants().any { child ->
                                child.config.getOrNull(SemanticsProperties.Text).orEmpty().any { it.text == "Original source" }
                            }
                        }
                    })
                    assertTrue(openOriginal())
                    repeat(6) { frame() }
                    assertEquals(listOf(321L), opened)
                    sourceAvailable = false
                    assertTrue(openOriginal())
                    awaitText("Source unavailable")
                    assertEquals(listOf(321L), opened)
                } finally { scene.close() }
            }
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

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun conversationMatterOpensExactChatAndCanUndoTheLastCardDismissal() = runTest {
        val opened = mutableListOf<Long>()
        val revisions = mutableListOf<Long>()
        val eventStream = MutableSharedFlow<JsonObject>(extraBufferCapacity = 1)
        var dismissed = false
        var revision = 2L
        val api = Api(object : CoreClient {
            override val events = eventStream
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("fixture-profile", params["profile_id"]?.jsonPrimitive?.content)
                fun changed() {
                    revision++
                    eventStream.tryEmit(buildJsonObject {
                        put("type", FollowUpsChanged)
                        put("profile_id", "fixture-profile")
                    })
                }
                return Json.parseToJsonElement(when (method) {
                    "followups.linked" -> if (dismissed) "[]" else
                        """[{"id":17,"revision":$revision,"title":"Fixture","conversation_ids":[31]}]"""
                    "followups.dismiss", "followups.command" -> {
                        assertEquals(17L, params.long("id"))
                        revisions.add(assertNotNull(params.long("revision")))
                        dismissed = method == "followups.dismiss"
                        if (!dismissed) assertEquals("undo", params["text"]?.jsonPrimitive?.content)
                        changed()
                        if (dismissed) """{"id":17,"revision":$revision,"title":"Fixture","status":"dismissed"}""" else "{}"
                    }
                    else -> error(method)
                })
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
        val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(350, 470),
            coroutineContext = coroutineContext, platformContext = platform)
        Surface.makeRasterN32Premul(350, 470).use { surface ->
            var nanos = 0L
            fun click(matches: (SemanticsNode) -> Boolean) {
                fun SemanticsNode.descendants(): Sequence<SemanticsNode> = sequence {
                    yield(this@descendants)
                    children.forEach { yieldAll(it.descendants()) }
                }
                repeat(40) {
                    scene.render(surface.canvas.asComposeCanvas(), nanos)
                    nanos += 16_000_000
                    runCurrent()
                    val action = owners.asSequence().flatMap { it.rootSemanticsNode.descendants() }
                        .firstNotNullOfOrNull { it.config.getOrNull(SemanticsActions.OnClick)?.action?.takeIf { _ -> matches(it) } }
                    if (action != null) {
                        assertTrue(action())
                        runCurrent()
                        return
                    }
                }
                error("Matter action was not available")
            }
            try {
                scene.setContent {
                    val matters = rememberConversationMatters(api, "fixture-profile", ready = true)
                    val snackbar = remember { SnackbarHostState() }
                    MaterialTheme {
                        CompositionLocalProvider(LocalConversationMatters provides matters,
                            LocalOpenConversationMatter provides { opened.add(it); Unit }) {
                            Scaffold(topBar = { ConversationMatterBar(listOf(31), snackbar) },
                                snackbarHost = { SnackbarHost(snackbar) }) {}
                        }
                    }
                }
                click { it.config.getOrNull(SemanticsActions.OnClick)?.label == "Open Matter with Mux AI" }
                assertEquals(listOf(17L), opened)
                click { it.config.getOrNull(SemanticsProperties.ContentDescription).orEmpty().any { label ->
                    label == "Dismiss Matter \"Fixture\""
                } }
                assertTrue(dismissed)
                click { it.config.getOrNull(SemanticsProperties.Text).orEmpty().any { label -> label.text == "Undo" } }
                assertEquals(false, dismissed)
                assertEquals(listOf(2L, 3L), revisions)
            } finally { scene.close() }
        }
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
