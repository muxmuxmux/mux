package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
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
    fun tappingOpensAndMultiselectShowsActionsOnlyForAnEligibleAudience() = runTest {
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
        val reviews = mutableListOf<Pair<NewChatMode, List<String>>>()
        buttonScene({
            val scope = rememberCoroutineScope()
            val swipe = remember(scope) { SearchDismissSwipe(scope) }
            val audience = session.audienceFor(source)
            Column {
                HubSearchBar(session, remember { FocusRequester() }, onExit = session::exit,
                    onSelectContacts = if (audience == null) { { session.beginAudience(source) } } else null)
                audience?.let {
                    SearchAudienceBar(it, { session.toggleAudienceRecipient(source, it) }, session::cancelAudience,
                        { mode -> reviews += mode to it.picks.map(ChatPick::threadId) })
                }
                UnifiedSearchResults(api, session.query, profileId = source.profileId, railScopeRevision = 0,
                    destinations = emptyList(), dismissSwipe = swipe, onSwipeDismiss = {}, onOpenDestination = {},
                    onOpenThread = {}, onOpenPerson = {}, onOpenContactChat = { opens += it }, onOpenProfile = {},
                    savedContactMenu = { _, _, _ -> }, onOpenConversation = {}, onOpenChannel = { _, _ -> },
                    audience = audience, onSelectRecipient = { session.toggleAudienceRecipient(source, it) },
                    modifier = Modifier.weight(1f))
            }
        }) {
            assertTrue(shows("Select contacts"))
            assertFalse(shows("Group"))
            assertFalse(shows("Blast"))
            assertFalse(shows("Explain groups and Blasts"))
            press("Alice Example")
            assertEquals(listOf(3L), opens)
            assertNull(session.audienceFor(source))

            press("Select contacts")
            frame()
            assertTrue(shows("0 selected"))
            assertFalse(shows("Blast"))
            press("Alice Example")
            frame()
            assertTrue(shows("1 selected"))
            assertFalse(shows("Group"))
            assertFalse(shows("Blast"))
            press("Cancel")
            frame()
            assertTrue(shows("Select contacts"))
            assertEquals("Alice", session.query)
            assertNull(session.audienceFor(source))

            longPress("Alice Example")
            frame()
            assertTrue(shows("1 selected"))
            session.edit("Bob")
            frame()
            assertTrue(shows("Alice Example"), "The selection remains above a different query")
            press("Bob Example")
            frame()
            assertTrue(shows("2 selected"))
            press("Group")
            press("Blast")
            val picks = listOf("p:3", "p:4")
            assertEquals(listOf(NewChatMode.Group to picks, NewChatMode.Blast to picks), reviews)
            press("Remove Alice Example")
            frame()
            assertTrue(shows("1 selected"))
            assertFalse(shows("Group"))
            assertFalse(shows("Blast"))
            assertEquals(listOf(3L), opens)
            assertEquals(List(2) { "search.contacts_preview" }, calls)
        }
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test fun inboxSearchOpensPhoneAndEmailAndAddsAPhoneOnlyFromAudienceMode() = runTest {
        val scopeKey = SearchAudienceScope("work", null)
        val session = SearchSession().apply { edit("+1 613 555 0102") }
        val opens = mutableListOf<Screen>()
        val actions = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "search.contacts_preview" -> JsonArray(emptyList())
                "search.query", "search.reserve" -> JsonObject(emptyMap())
                "chat.direct_open" -> {
                    actions += method
                    assertEquals(JsonPrimitive(scopeKey.profileId), params["profile_id"])
                    assertEquals(JsonPrimitive("+16135550102"), params["phone"])
                    MostJson.encodeToJsonElement(DirectChatTarget(conversationId = 9, title = "Phone chat"))
                }
                "email.address_details" -> {
                    actions += method
                    assertEquals(JsonPrimitive(scopeKey.profileId), params["profile_id"])
                    assertEquals(JsonPrimitive("alice@example.com"), params["address"])
                    MostJson.encodeToJsonElement(EmailAddressDetails(EmailAddressOption("alice@example.com",
                        defaultAccountId = "fixture-mail", accounts = listOf(EmailAccountOption("fixture-mail")))))
                }
                "chat.add_phone_recipient" -> {
                    actions += method
                    assertEquals(JsonPrimitive(scopeKey.profileId), params["profile_id"])
                    MostJson.encodeToJsonElement(PersonSummary(12, "Bob Example"))
                }
                else -> error("Unexpected fixture call: $method")
            }
        })
        buttonScene({
            val scope = rememberCoroutineScope()
            val swipe = remember(scope) { SearchDismissSwipe(scope) }
            val audience = session.audienceFor(scopeKey)
            UnifiedSearchResults(api, session.query, profileId = scopeKey.profileId, railScopeRevision = 0,
                destinations = emptyList(), dismissSwipe = swipe, onSwipeDismiss = {}, onOpenDestination = {},
                onOpenThread = {}, onOpenPerson = {}, onOpenContactChat = {}, onOpenProfile = {},
                savedContactMenu = { _, _, _ -> }, onOpenConversation = {}, onOpenChannel = { _, _ -> },
                audience = audience, onSelectRecipient = { session.toggleAudienceRecipient(scopeKey, it) },
                searchChatScope = SearchChatScope(scopeKey.profileId, incognito = false),
                onOpenChatEntry = { pick ->
                    scope.launch {
                        if (audience == null) api.searchChatDestination(pick, scopeKey.profileId, emptyList())?.let(opens::add)
                        else session.addAudiencePhone(audience, pick, api.addPhoneRecipient(pick.phone, scopeKey.profileId).chatPick())
                    }
                })
        }) {
            assertTrue(shows("Open phone conversation"))
            assertTrue(actions.isEmpty())
            press("Open phone conversation")
            frame()
            assertEquals(listOf<Screen>(Screen.Channel(9, "Phone chat")), opens)
            session.beginAudience(scopeKey)
            frame()
            press("Add phone recipient")
            frame()
            assertEquals(listOf("p:12"), session.audienceFor(scopeKey)?.picks?.map(ChatPick::threadId))
            assertFalse(shows("Add phone recipient"))
            session.cancelAudience()
            session.edit("alice@example.com")
            frame()
            advanceTimeBy(240)
            frame()
            press("alice@example.com")
            frame()
            assertEquals(listOf(Screen.Channel(9, "Phone chat"), Screen.Person(0, typedEmail = "alice@example.com")), opens)
            assertEquals(listOf("chat.direct_open", "chat.add_phone_recipient", "email.address_details"), actions)
        }
    }

    @Test
    fun incognitoInboxKeepsTheSavedRosterWithoutRefreshingTheDirectory() = runTest {
        val session = SearchSession().apply { open() }
        val entry = checkNotNull(session.chatEntryScope("work", true, null, HubFilter()))
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val picked = mutableListOf<ChatPick>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                return when (method) {
                    "people.search" -> MostJson.encodeToJsonElement(listOf(PersonSummary(3, "Alice Example")))
                    "hub.threads" -> JsonArray(emptyList())
                    else -> error("Unexpected fixture call: $method")
                }
            }
        })
        buttonScene({
            val scope = rememberCoroutineScope()
            val swipe = remember(scope) { SearchDismissSwipe(scope) }
            val audienceScope = session.audienceScope(entry.profileId, null, entry.incognito)
            Column {
                HubSearchBar(session, remember { FocusRequester() }, onExit = session::exit,
                    onSelectContacts = audienceScope?.let { { session.beginAudience(it) } })
                UnifiedSearchResults(api, session.query, profileId = entry.profileId, railScopeRevision = 0,
                    destinations = emptyList(), dismissSwipe = swipe, onSwipeDismiss = {}, onOpenDestination = {},
                    onOpenThread = {}, onOpenPerson = {}, onOpenContactChat = {}, onOpenProfile = {},
                    savedContactMenu = { _, _, _ -> }, onOpenConversation = {}, onOpenChannel = { _, _ -> },
                    onSelectRecipient = audienceScope?.let { { pick -> session.toggleAudienceRecipient(it, pick) } },
                    searchChatScope = entry, onOpenChatEntry = { picked += it }, modifier = Modifier.weight(1f))
            }
        }) {
            press("Alice Example")
            assertEquals(listOf("p:3"), picked.map(ChatPick::threadId))
            assertFalse(shows("Select contacts"))
            assertFalse(shows("Blast"))
            assertEquals(listOf("hub.threads", "people.search"), calls.map { it.first }.sorted())
            assertTrue(calls.all { it.second["profile_id"] == JsonPrimitive("work") })
        }
    }

    @Test
    fun broadcastsShowsOnlyBlastForAnEligibleAudience() = runTest {
        val scope = SearchAudienceScope("work", null)
        val session = SearchSession().apply { open(); beginAudience(scope, blastOnly = true) }
        val reviews = mutableListOf<NewChatMode>()
        buttonScene({
            session.audienceFor(scope)?.let {
                SearchAudienceBar(it, { pick -> session.toggleAudienceRecipient(scope, pick) }, session::cancelAudience, { mode -> reviews += mode })
            }
        }) {
            assertTrue(shows("0 selected"))
            assertFalse(shows("Blast"))
            session.toggleAudienceRecipient(scope, ChatPick(7, "Example group", group = true))
            frame()
            assertTrue(shows("1 selected"))
            assertFalse(shows("Group"))
            press("Blast")
            assertEquals(listOf(NewChatMode.Blast), reviews)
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
                SearchAudienceReviewScreen(api, mode, picks, profileId = EverythingProfileId,
                    onBack = { back = true }, onOpenConversation = { _, _ -> }, onOpenBlast = {})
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
