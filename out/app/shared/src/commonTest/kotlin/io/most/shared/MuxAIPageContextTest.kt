package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MuxAIPageContextTest {
    @Test
    fun readerRequestContainsOnlyExplicitTextAndExactPageReferences() = runTest {
        var captured: JsonObject? = null
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("muxai.ask_from_page", method)
                captured = params
                return buildJsonObject {
                    put("conversation_id", 9)
                    put("turn_id", "turn_fixture")
                    put("item_id", "u_fixture")
                }
            }
        })
        val text = "Summarize this in two sentences"
        val ref = MuxAIPageContext(MuxAIPage.Email, conversationId = 18, itemId = 22)
        assertEquals(MuxAIPageTurn(9, "turn_fixture", "u_fixture"), api.askMuxAIFromPage("work", ref, text))
        assertEquals(buildJsonObject {
            put("profile_id", "work")
            put("text", text)
            put("context", buildJsonObject { put("page", "email"); put("conversation_id", 18); put("item_id", 22) })
        }, captured)
    }

    @Test
    fun adaptersRejectPrivateAndAssistantChatsAndKeepMapSelectionExact() {
        val supported = Conversation(8, network = "signal", kind = "group", title = "Book club")
        assertEquals(MuxAIPageContext(MuxAIPage.Chat, conversationId = 8),
            muxAIChannelPage(supported, ChatFeatures())?.context)
        assertEquals(MuxAIPageContext(MuxAIPage.Chat, conversationId = supported.id),
            muxAIChannelPage(supported, ChatFeatures.Unknown)?.context)
        assertNull(muxAIChannelPage(supported, ChatFeatures(incognito = true)))
        assertNull(muxAIChannelPage(supported.copy(network = MuxAINetwork), ChatFeatures()))
        assertEquals(MuxAIPageContext(MuxAIPage.Calendar, date = "1970-01-02", eventId = 42),
            muxAICalendarPage(1, "Book return", 42).context)
        val map = muxAIMapPage(5, "Alice", "park", MapsTarget(43.0, -79.0), "Park")
        assertEquals("Alice · Park", map.label)
        assertEquals(MuxAIPageContext(MuxAIPage.Map, personId = 5, placeId = "park", latitude = 43.0, longitude = -79.0,
            placeLabel = "Park"), map.context)
        assertEquals(MuxAIPageContext(MuxAIPage.Map),
            muxAIMapPage(placeId = "unowned", location = MapsTarget(Double.NaN, -79.0)).context)
    }

    @Test
    fun groupUsesOnlyDisplayedNativeRoutesAndCalendarKeepsExactOccurrence() {
        val routes = (50L downTo 16L).map { PersonChannel(it, network = "signal") }
        val group = GroupDetail(8, title = "Book club", conversations = listOf(
            PersonChannel(2, network = "signal", archiveReadOnly = true), PersonChannel(3, network = MuxAINetwork),
        ) + routes)
        assertEquals(MuxAIPageContext(MuxAIPage.GroupChat, groupId = 8, conversationIds = (50L downTo 27L).toList()),
            muxAIGroupPage(group, MuxAIPage.GroupChat)?.context)
        val expected = CalendarEventReference.Occurrence(
            CalendarOccurrence("native-event", "native-calendar", 42, 100, title = "Read"), "calendar-account", "UTC",
        )
        val native = muxAICalendarPage(1, "Read", occurrence = expected).context
        assertEquals(MuxAICalendarOccurrence("calendar-account", "native-calendar", "native-event", 42), native.calendarOccurrence)
        assertNull(muxAICalendarPage(1, "Read", eventId = 19, occurrence = expected).context.calendarOccurrence)
    }

    @Test fun mergedContactChatKeepsOnlyItsVisibleNativeRoutes() {
        val contact = PersonDetail(5, displayName = "Fixture")
        val channels = listOf(
            PersonChannel(8, network = "signal", kind = "dm"),
            PersonChannel(9, network = "signal", kind = "dm", archiveReadOnly = true),
            PersonChannel(10, network = MuxAINetwork, kind = "dm"),
            PersonChannel(11, network = "signal", kind = "group"),
        )
        assertEquals(MuxAIPageContext(MuxAIPage.PersonChat, personId = 5, conversationIds = listOf(8L)),
            muxAIPersonChatPage(contact, false, channels)?.context)
        assertNull(muxAIPersonChatPage(contact, true, channels))
    }

    @Test
    fun popupHistoryRequiresExactUserAnchorAndEndsAtAnotherUserMessage() {
        fun item(id: Long, muxId: String, kind: String) = Item(id, payload = buildJsonObject {
            put("muxai", JsonObject(mapOf("id" to JsonPrimitive(muxId), "kind" to JsonPrimitive(kind))))
        })
        val previous = item(1, "old", "assistant")
        val asked = item(2, "u_exact", "user")
        val reply = item(3, "reply", "assistant")
        val next = item(4, "later", "user")
        val history = listOf(previous, asked, reply, next)
        assertEquals(listOf(reply), muxAIPageTurnItems(history, "u_exact"))
        assertEquals(emptyList(), muxAIPageTurnItems(history, "missing"))
    }
}
