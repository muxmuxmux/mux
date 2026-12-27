package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.Modifier
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class SearchAudienceOffscreenTest {
    @Test
    fun tappingOpensWhileLongPressCollectsAndContinuesWithOnlySelectedRecipients() = runTest {
        val session = SearchSession().apply { edit("Alice") }
        val source = SearchAudienceScope("work", null)
        val calls = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method
                check(method == "search.contacts_preview")
                check(params["profile_id"] == JsonPrimitive("work"))
                val person = if (params["query"] == JsonPrimitive("Alice")) PeopleRow(3, "Alice Example", savedContactPreview = true)
                    else PeopleRow(4, "Bob Example", savedContactPreview = true)
                return MostJson.encodeToJsonElement(listOf(RankedResult(kind = "person", person = person)))
            }
        })
        val opens = mutableListOf<Long>()
        var continued: SearchAudienceSelection? = null
        buttonScene({
            val scope = rememberCoroutineScope()
            val swipe = remember(scope) { SearchDismissSwipe(scope) }
            val audience = session.audienceFor(source)
            Column {
                SearchAudienceBar(audience, { session.chooseAudienceMode(source, it) },
                    { session.toggleAudienceRecipient(source, it) }, session::cancelAudience,
                    { continued = session.audienceFor(source)?.takeIf { it.canContinue } })
                UnifiedSearchResults(api, session.query, profileId = source.profileId, railScopeRevision = 0,
                    destinations = emptyList(), dismissSwipe = swipe, onSwipeDismiss = {}, onOpenDestination = {},
                    onOpenThread = {}, onOpenPerson = {}, onOpenContactChat = { opens += it }, onOpenProfile = {},
                    savedContactMenu = { _, _, _ -> }, onOpenConversation = {}, onOpenChannel = { _, _ -> },
                    audience = audience, onSelectRecipient = { session.toggleAudienceRecipient(source, it) },
                    modifier = Modifier.weight(1f))
            }
        }) {
            assertTrue(shows("Group"))
            assertTrue(shows("Blast"))
            press("Alice Example")
            assertEquals(listOf(3L), opens)
            assertNull(session.audienceFor(source))
            longPress("Alice Example")
            frame()
            assertTrue(shows("1 selected"))
            assertFalse(isOn("Continue"))

            session.edit("Bob")
            frame()
            assertTrue(shows("Alice Example"), "The selection remains above a different query")
            press("Bob Example")
            frame()
            assertTrue(shows("2 selected"))
            press("Blast")
            frame()
            press("Continue")
            assertEquals(NewChatMode.Blast, continued?.mode)
            assertEquals(listOf("p:3", "p:4"), continued?.picks?.map(ChatPick::threadId))
            assertEquals(listOf(3L), opens)
            assertEquals(List(2) { "search.contacts_preview" }, calls)
        }
    }

    @Test
    fun aSeededAudienceStartsWithRouteReviewAndBackReturnsDirectlyToSearch() = runTest {
        for ((mode, request) in listOf(NewChatMode.Group to "chat.group_options", NewChatMode.Blast to "blast.candidates")) {
            val calls = mutableListOf<Pair<String, JsonObject>>()
            val api = Api(object : CoreClient {
                override val events = MutableSharedFlow<JsonObject>()
                override suspend fun call(method: String, params: JsonObject): JsonElement {
                    calls += method to params
                    check(method == request)
                    return JsonObject(emptyMap())
                }
            })
            val picks = listOf(ChatPick(3, "Alice Example"), ChatPick(4, "Bob Example"))
            var back = false
            buttonScene({
                NewConversationScreen(api, onBack = { back = true }, onOpenConversation = { _, _ -> },
                    onOpenPerson = {}, onOpenTypedEmail = {}, onOpenGroup = {}, onOpenProfile = {}, onOpenBlast = {},
                    initialMode = mode, initialAudience = picks)
            }) {
                assertTrue(shows("Select network"))
                assertEquals(listOf(request), calls.map { it.first })
                val params = calls.single().second
                assertEquals(JsonPrimitive(EverythingProfileId), params["profile_id"])
                if (mode == NewChatMode.Group) assertEquals("[3,4]", params["person_ids"].toString())
                else assertEquals("[\"p:3\",\"p:4\"]", params["thread_ids"].toString())
                press("Back")
            }
            assertTrue(back)
        }
    }
}
