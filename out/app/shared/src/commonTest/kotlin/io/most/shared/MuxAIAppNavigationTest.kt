package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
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

    @Test fun ordinaryAndSettingsPagesUseActualSharedRoutes() {
        assertEquals(Screen.Settings, MuxAIAppDestination("settings").screen())
        for (section in SettingsSection.entries) {
            assertEquals(section.target.screen(), MuxAIAppDestination("settings", key = section.key).screen())
        }
        assertNull(MuxAIAppDestination("settings", key = "https://example.com").screen())
        assertNull(MuxAIAppDestination("calendar_date", day = 0).screen(calendarAvailable = false))
        assertEquals(Screen.CalendarDate(0), MuxAIAppDestination("calendar_date", day = 0).screen(calendarAvailable = true))
        assertEquals(Screen.HubChannel(CalendarChannel), MuxAIAppDestination("calendar").screen(calendarAvailable = true))
        assertEquals(Screen.GraphNetwork(), MuxAIAppDestination("graph").screen())
        assertEquals(Screen.HubChannel(RailFilter.FollowUps.channel), MuxAIAppDestination("matters").screen())
        assertEquals(Screen.AccountSettings("fixture-account"), MuxAIAppDestination("account", key = "fixture-account").screen())
        assertEquals(Screen.FollowUpDetail(9), MuxAIAppDestination("matter", 9).screen())
        assertEquals(Screen.GraphMap(focusPerson = 9), MuxAIAppDestination("person_map", 9).screen())
        assertNull(MuxAIAppDestination("account").screen())
        assertNull(MuxAIAppDestination("login").screen())
    }

    @Test fun futureEventRequiresOneExactVisibleOccurrenceBeforeNavigation() = runTest {
        val start = 1_800_000_000_000L
        val target = MuxAIAppCalendarEvent("fixture-account", "7", "e1", 9, start, start, start + 60_000)
        val destination = MuxAIAppDestination("calendar_event", id = 11, event = target)
        val expected = CalendarOccurrence("e1", "7", start, start + 60_000)
        val oldAccess = CalendarHook.access.value
        val oldOccurrences = CalendarHook.occurrences
        var workspace = WorkspaceCalendar("7", accountId = target.accountId, shown = true)
        var occurrences = emptyList<CalendarOccurrence>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("calendar.workspace", method)
                assertEquals(JsonPrimitive("work"), params["profile_id"])
                return MostJson.encodeToJsonElement(CalendarWorkspace(listOf(workspace)))
            }
        })
        try {
            CalendarHook.access.value = CalendarAccess.On
            CalendarHook.occurrences = { ids, _, _, _ ->
                assertEquals(setOf("7"), ids)
                occurrences
            }
            occurrences = listOf(expected.copy(providerStart = start + 1))
            assertNull(destination.verifiedScreen(api, "work", "work"))
            occurrences = listOf(expected, expected)
            assertNull(destination.verifiedScreen(api, "work", "work"))
            occurrences = listOf(expected)
            workspace = workspace.copy(shown = false)
            assertNull(destination.verifiedScreen(api, "work", "work"))
            workspace = workspace.copy(shown = true)
            assertEquals(Screen.CalendarEventDetails("work",
                CalendarEventReference.Occurrence(expected, target.accountId, localZoneId())),
                destination.verifiedScreen(api, "work", "work"))
        } finally {
            CalendarHook.access.value = oldAccess
            CalendarHook.occurrences = oldOccurrences
        }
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
