package io.most.shared

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertFailsWith
import kotlin.test.assertNull
import kotlin.test.assertSame
import kotlin.test.assertTrue
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TestTimeSource

class FloatingMuxAITest {
    @Test fun programmaticExpansionDoesNotFocusOrStartTalk() {
        val state = FloatingMuxAIState()
        state.open()
        assertTrue(state.expanded)
        assertTrue(state.chatOpen)
        assertFalse(state.wantsFocus)
        assertFalse(state.takeTalk())

        state.requestFocus()
        state.showChat()
        assertTrue(state.wantsFocus)
        assertTrue(state.chatOpen)
        state.collapse()
        assertFalse(state.expanded)
        assertFalse(state.wantsFocus)
        assertFalse(state.chatOpen)
    }

    @Test fun openingTheBubbleAndNavigationStayQuietUntilTalkIsTapped() {
        val state = FloatingMuxAIState()
        val panel = FloatingMuxAIContent(state, "work")
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(null, "work")
            state.open()
            assertFalse(state.takeTalk())
            state.collapse()
            state.openFromNavigation(42)
            assertFalse(state.takeTalk())
            FloatingMuxAIContent(state, "other").talk()
            assertFalse(state.takeTalk())
            panel.talk()
            assertTrue(state.takeTalk())
            assertFalse(state.takeTalk())
            panel.talk()
            state.collapse()
            assertFalse(state.takeTalk())
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }

    @Test fun talkExpandsTheSamePanelAndIsConsumedOnlyOnce() {
        val state = FloatingMuxAIState()
        state.open()
        state.resumeTalk()
        assertFalse(state.showingTalk)
        assertTrue(state.prepareTalk())
        state.resumeTalk()
        assertTrue(state.chatOpen)
        assertTrue(state.takeTalk())
        assertFalse(state.takeTalk())
        state.resumeTalk()
        state.collapse()
        assertFalse(state.takeTalk())
    }

    @Test fun systemVoiceUsesOnlyTheMuxChatAtItsForegroundInvocation() {
        val state = FloatingMuxAIState()
        val chat = MuxPageContext("channel", "work", MuxAIPageContext(MuxAIPage.Chat, conversationId = 1))
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(chat, "work")
            val request = SystemVoiceRequest.fromVisibleMuxChat()
            assertSame(chat, request.sourcePage)
            state.openSystemTalk("work", request)
            assertTrue(state.mayUsePageContext)
            assertTrue(state.takeTalk("work"))

            // The assistant's own Activity can briefly pause the visible chat during its launch.
            FloatingMuxAIPage.setMuxForeground(false)
            assertTrue(request.stillAllowsPage("work"))
            assertNull(SystemVoiceRequest.fromVisibleMuxChat().sourcePage)
            assertFalse(request.stillAllowsPage("other"))

            FloatingMuxAIPage.publish(MuxPageContext("channel", "work",
                MuxAIPageContext(MuxAIPage.Chat, conversationId = 2)), "work")
            assertFalse(request.stillAllowsPage("work"))
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(MuxPageContext("map", "work",
                MuxAIPageContext(MuxAIPage.Map)), "work")
            assertNull(SystemVoiceRequest.fromVisibleMuxChat().sourcePage)
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }

    @Test fun unavailableHandoffCannotResumeAndCanBeRetriedWithoutClosingThePanel() {
        val state = FloatingMuxAIState()
        state.open()
        assertTrue(state.prepareTalk())
        state.reportTalkUnavailable("Microphone permission required.")
        state.resumeTalk()
        assertTrue(state.expanded)
        assertTrue(state.chatOpen)
        assertFalse(state.showingTalk)
        assertEquals("Microphone permission required.", state.talkStatus)

        assertTrue(state.prepareTalk())
        assertNull(state.talkStatus)
        state.cancelTalkHandoff()
        state.resumeTalk()
        assertFalse(state.showingTalk)
        assertFalse(state.takeTalk())
    }

    @Test fun systemVoiceOpensTalkWithoutPageContextAndConsumesItOnce() {
        val state = FloatingMuxAIState()
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(MuxPageContext("map", "work", null), "work")
            state.openSystemTalk("work", SystemVoiceRequest())
            assertTrue(state.expanded)
            assertTrue(state.showingTalk)
            assertFalse(state.mayUsePageContext)
            assertTrue(state.takeTalk("work"))
            assertFalse(state.takeTalk("work"))
            assertFalse(state.mayUsePageContext)
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }

    @Test fun systemVoiceDoesNotStartAfterProfileChangeExpiryOrDismissal() {
        val clock = TestTimeSource()
        val state = FloatingMuxAIState()
        state.openSystemTalk("work", SystemVoiceRequest(clock.markNow()))
        assertFalse(state.takeTalk("personal"))
        assertFalse(state.showingTalk)

        state.openSystemTalk("work", SystemVoiceRequest(clock.markNow()))
        clock += 16.seconds
        assertFalse(state.takeTalk("work"))
        assertFalse(state.showingTalk)

        state.openSystemTalk("work", SystemVoiceRequest(clock.markNow()))
        state.collapse()
        assertFalse(state.takeTalk("work"))
    }

    @Test fun foregroundAndRouteChangesDropPreviousSelection() {
        val context = MuxPageContext("channel", "fixture", MuxAIPageContext(MuxAIPage.Chat, conversationId = 2))
        val generic = MuxPageContext("accounts", "other", null)
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(context, "fixture")
            assertSame(context, FloatingMuxAIPage.current.value)
            FloatingMuxAIPage.setMuxForeground(false)
            assertNull(FloatingMuxAIPage.current.value)
            FloatingMuxAIPage.publish(generic, "other")
            assertNull(FloatingMuxAIPage.current.value)
            FloatingMuxAIPage.setMuxForeground(true)
            assertSame(generic, FloatingMuxAIPage.current.value)
            assertNull(FloatingMuxAIPage.current.value?.selection)
            assertEquals(MuxAIPageContext(MuxAIPage.Generic, pageId = "accounts"), generic.reference())
            assertEquals(MuxAIPage.Chat, context.reference().page)
            assertEquals("other", FloatingMuxAIPage.profile.value)
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }
    @Test fun onlyForegroundMuxCanSendAndUsesExactTypedOrGenericContext() = runTest {
        val methods = mutableListOf<String>()
        val payloads = mutableListOf<JsonObject>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                methods += method
                payloads += params
                return if (method == "muxai.ask_from_page") buildJsonObject {
                    put("conversation_id", 42); put("turn_id", "fixture"); put("item_id", "fixture")
                } else MostJson.encodeToJsonElement(Item(1, conversationId = 42)) as JsonObject
            }
        })
        val state = FloatingMuxAIState()
        val panel = FloatingMuxAIContent(state, "fixture")
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(MuxPageContext("accounts", "fixture", null), "fixture")
            panel.send(api, 42, "Help")
            assertEquals(buildJsonObject { put("page", "generic"); put("page_id", "accounts") }, payloads.last()["context"])
            FloatingMuxAIPage.publish(
                MuxPageContext("channel", "fixture", MuxAIPageContext(MuxAIPage.Chat, conversationId = 84)), "fixture",
            )
            panel.send(api, 42, "Help")
            assertEquals(buildJsonObject { put("page", "chat"); put("conversation_id", 84) }, payloads.last()["context"])
            FloatingMuxAIPage.setMuxForeground(false)
            assertFailsWith<IllegalStateException> { panel.send(api, 42, "Outside Mux") }
            assertEquals(listOf("muxai.ask_from_page", "muxai.ask_from_page"), methods)
            assertNull(FloatingMuxAIPage.current.value)
            state.open()
            panel.talk()
            assertFalse(state.showingTalk)

            FloatingMuxAIPage.setMuxForeground(true)
            panel.talk()
            assertTrue(state.showingTalk)
            panel.send(api, 42, "New Talk started in Mux")
            assertEquals("muxai.ask_from_page", methods.last())
            assertEquals(buildJsonObject { put("page", "chat"); put("conversation_id", 84) }, payloads.last()["context"])

            FloatingMuxAIPage.setMuxForeground(false)
            assertFailsWith<IllegalStateException> { panel.send(api, 42, "Talk after leaving Mux") }
            assertEquals(3, methods.size)
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }
    @Test fun mergedChatSendUsesTheCurrentVisibleRowsWithoutReplacingItsVoicePage() = runTest {
        val payloads = mutableListOf<JsonObject>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                assertEquals("muxai.ask_from_page", method)
                payloads += params["context"] as JsonObject
                return buildJsonObject {
                    put("conversation_id", 42); put("turn_id", "fixture"); put("item_id", "fixture")
                }
            }
        })
        val reference = MuxAIPageContext(MuxAIPage.PersonChat, personId = 20, conversationIds = listOf(21, 22))
        val messages = listOf(
            Item(34, conversationId = 21), Item(33, conversationId = 23), Item(32, conversationId = 22),
            Item(31, conversationId = 21, redacted = true), Item(30, conversationId = 22),
        )
        var visibleRows = setOf<Any>("i34", "i33", "i32", "i31", "typing")
        val page = MuxPageContext("person", "work", reference, visibleMessages = {
            reference.visibleMessageIds(visibleRows, messages.asSequence()) { personRowKey(it.id) }
        })
        val state = FloatingMuxAIState().apply { open() }
        val panel = FloatingMuxAIContent(state, "work")
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(page, "work")
            val request = SystemVoiceRequest.fromVisibleMuxChat()
            assertTrue(request.stillAllowsPage("work"))
            panel.send(api, 42, "Remind me about this")
            assertEquals(JsonArray(listOf(JsonPrimitive(34), JsonPrimitive(32))), payloads.last()["recent_message_ids"])

            visibleRows = setOf("i30")
            assertSame(page, FloatingMuxAIPage.current.value)
            assertTrue(request.stillAllowsPage("work"))
            panel.send(api, 42, "What time was it?")
            assertEquals(JsonArray(listOf(JsonPrimitive(30))), payloads.last()["recent_message_ids"])

            val system = FloatingMuxAIContent(state, "work", FloatingMuxAIHost(
                MutableStateFlow(true), MutableStateFlow("work"), MutableStateFlow(null),
                MutableStateFlow(page), { false },
            ))
            system.send(api, 42, "About this chat")
            assertEquals(JsonPrimitive(20), payloads.last()["person_id"])
            assertNull(payloads.last()["recent_message_ids"])

            FloatingMuxAIPage.publish(MuxPageContext("accounts", "work", null), "work")
            assertFalse(request.stillAllowsPage("work"))
            panel.send(api, 42, "Help with this setting")
            assertNull(payloads.last()["recent_message_ids"])
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }

    @Test fun assistantUsesItsOwnForegroundAndProfileWithoutInAppPageContext() = runTest {
        val methods = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                methods += method
                assertEquals(JsonPrimitive("work"), params["profile_id"])
                assertNull(params["context"])
                return MostJson.encodeToJsonElement(Item(1, conversationId = 42)) as JsonObject
            }
        })
        val foreground = MutableStateFlow(true)
        val profile = MutableStateFlow<String?>("work")
        var incognito = false
        var permissionRequests = 0
        val state = FloatingMuxAIState().apply { open() }
        val assistant = FloatingMuxAIContent(state, "work", FloatingMuxAIHost(
            foreground, profile, MutableStateFlow(null), MutableStateFlow(null), { incognito },
            requestTalkPermission = { permissionRequests++ },
        ))
        try {
            FloatingMuxAIPage.setMuxForeground(true)
            FloatingMuxAIPage.publish(MuxPageContext("map", "work", null), "work")
            assistant.send(api, 42, "Help")
            assertEquals(listOf("channel.send"), methods)

            FloatingMuxAIPage.setMuxForeground(false)
            assistant.talk()
            assertEquals(1, permissionRequests)
            assertFalse(state.takeTalk())

            foreground.value = false
            assistant.talk()
            assertFailsWith<IllegalStateException> { assistant.send(api, 42, "Background") }
            foreground.value = true
            profile.value = "personal"
            assistant.talk()
            assertFailsWith<IllegalStateException> { assistant.send(api, 42, "Wrong profile") }
            profile.value = "work"
            incognito = true
            assistant.talk()
            assertFailsWith<IllegalStateException> { assistant.send(api, 42, "Incognito") }
            assertEquals(1, permissionRequests)
            assertEquals(1, methods.size)
        } finally {
            FloatingMuxAIPage.setMuxForeground(false)
            FloatingMuxAIPage.publish(null, null)
        }
    }

    @Test fun legacyOptInOnlyAppliesWhenTheStoredKeyIsAbsent() {
        val absent = JsonObject(emptyMap())
        assertTrue(floatingMuxAIEnabled(absent, previouslyEnabled = true) == true)
        assertEquals(false, floatingMuxAIEnabled(absent, previouslyEnabled = false))
        assertEquals(false, floatingMuxAIEnabled(JsonObject(mapOf(FloatingMuxAIPrefKey to JsonPrimitive("false"))), true))
        assertEquals(true, floatingMuxAIEnabled(JsonObject(mapOf(FloatingMuxAIPrefKey to JsonPrimitive("true"))), false))
        assertNull(floatingMuxAIEnabled(JsonObject(mapOf(FloatingMuxAIPrefKey to JsonNull)), true))
        assertNull(floatingMuxAIEnabled(JsonObject(mapOf(FloatingMuxAIPrefKey to JsonPrimitive("unknown"))), true))
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test fun failedOrMalformedReadKeepsThePanelOffUntilRetryReadsTheSavedFalse() = runTest {
        var reads = 0
        var writes = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                if (method == "prefs.set") {
                    writes++
                    return JsonObject(emptyMap())
                }
                assertEquals("prefs.get", method)
                return when (++reads) {
                    1 -> throw CoreError("Unavailable")
                    2 -> JsonObject(mapOf(FloatingMuxAIPrefKey to JsonNull))
                    else -> JsonObject(mapOf(FloatingMuxAIPrefKey to JsonPrimitive("false")))
                }
            }
        })
        val setting = FloatingMuxAIPreference(api, this, previouslyEnabled = true)
        setting.load()
        assertFalse(setting.enabled)
        assertFalse(setting.ready)
        assertTrue(setting.error != null)
        setting.updateEnabled(true)
        assertEquals(0, writes)

        setting.retry()
        runCurrent()
        assertFalse(setting.enabled)
        assertFalse(setting.ready)
        assertTrue(setting.error != null)

        setting.retry()
        runCurrent()
        assertFalse(setting.enabled)
        assertTrue(setting.ready)
        assertNull(setting.error)
        assertEquals(3, reads)
        assertEquals(0, writes)
    }

    @Test fun panelFitsBesideOrAboveTheFullyVisibleBubble() {
        val right = FloatingMuxDock(right = true, height = 1f)
        val wide = right.bubble(800, 600, 56, 56, 8)
        assertEquals(FloatingMuxFrame(736, 536, 56, 56), wide)
        assertEquals(FloatingMuxFrame(348, 72, 380, 520), right.panel(wide, 800, 600, 56, 8, 380, 520, 300))
        val narrow = right.bubble(320, 450, 56, 56, 8)
        assertEquals(FloatingMuxFrame(8, 64, 304, 314), right.panel(narrow, 320, 450, 56, 8, 380, 520, 300))
        val left = right.copy(right = false, height = 0f)
        val upper = left.bubble(320, 450, 56, 56, 8)
        assertEquals(FloatingMuxFrame(8, 128, 304, 314), left.panel(upper, 320, 450, 56, 8, 380, 520, 300))
    }
}
