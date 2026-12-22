package io.most.shared

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MuxAIAppNavigationTest {
    private fun event(kind: String, conversation: Long = 42, profile: String = "work", turn: String = "turn_1", text: String = "") =
        buildJsonObject {
            put("type", kind)
            put("conversation_id", conversation)
            put("profile_id", profile)
            put("turn_id", turn)
            put("item_id", "reply")
            put("text", text)
        }

    @Test fun fullChatHandsTheSameRunningConversationToFloatingWithoutListening() {
        val chat = MuxAIChatState().apply { bind(42) }
        val floating = FloatingMuxAIState()
        val stack = BackStack(Screen.Hub, Screen.Channel(42, "mux"))
        chat.receive(event("muxai.delta", text = "The "), "work")
        val request = assertNotNull(MuxAIAppNavigation.from(event("muxai.navigation"), chat, "work"))
        applyMuxAIAppNavigation(request, Screen.Profile(17), stack, floating)
        assertEquals(listOf(Screen.Hub, Screen.Profile(17)), stack.screens)
        assertEquals(42L, floating.navigationConversation)
        assertTrue(floating.expanded)
        assertFalse(floating.takeTalk())

        // The floating composition binds the same conversation and continues the same response.
        chat.bind(42)
        chat.receive(event("muxai.delta", text = "profile is open."), "work")
        assertEquals("The profile is open.", chat.stream.replies.single().text)
    }

    @Test fun floatingNavigationKeepsThePanelAndRejectsMismatchedEvents() {
        val chat = MuxAIChatState().apply { bind(42) }
        chat.receive(event("muxai.delta", text = "Working…"), "work")
        assertNull(MuxAIAppNavigation.from(event("muxai.navigation", profile = "personal"), chat, "work"))
        assertNull(MuxAIAppNavigation.from(event("muxai.navigation", conversation = 99), chat, "work"))
        assertNull(MuxAIAppNavigation.from(event("muxai.navigation", turn = "old"), chat, "work"))
        assertNull(MuxAIAppDestination("external").screen())
        assertNull(MuxAIAppDestination("map", 99).screen())
        assertNull(MuxAIAppDestination("conversation").screen())

        val floating = FloatingMuxAIState().apply { open() }
        val stack = BackStack(Screen.Hub)
        val request = assertNotNull(MuxAIAppNavigation.from(event("muxai.navigation"), chat, "work"))
        applyMuxAIAppNavigation(request, Screen.GraphMap(), stack, floating)
        assertEquals(Screen.GraphMap(), stack.top.screen)
        assertTrue(floating.expanded)
        assertFalse(floating.takeTalk())
    }
}
