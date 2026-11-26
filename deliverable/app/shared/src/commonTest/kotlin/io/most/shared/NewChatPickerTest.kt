package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class NewChatPickerTest {
    private val alice = ChatPick(1, "Alice Example")
    private val bob = ChatPick(2, "Bob Example")
    private val group = ChatPick(3, "Cycling", group = true)

    @Test
    fun automaticModeFollowsTheAudienceWhileExplicitModesHaveTheirOwnValidity() {
        assertEquals(listOf("Conversation", "Group", "Blast"), NewChatMode.entries.map { it.label })
        assertNotNull(chatSelectionProblem(automaticChatMode(emptyList()), emptyList()))
        assertEquals(NewChatMode.Conversation, automaticChatMode(listOf(alice)))
        assertEquals(NewChatMode.Group, automaticChatMode(listOf(alice, bob)))
        assertEquals(NewChatMode.Group, automaticChatMode(listOf(group)))
        assertNotNull(chatSelectionProblem(NewChatMode.Conversation, listOf(alice, bob)))
        assertNotNull(chatSelectionProblem(NewChatMode.Conversation, listOf(group)))
        assertNotNull(chatSelectionProblem(NewChatMode.Group, listOf(alice)))
        assertNull(chatSelectionProblem(NewChatMode.Group, listOf(group)))
        assertNull(chatSelectionProblem(NewChatMode.Blast, listOf(alice)))
    }

    @Test
    fun typedEmailIsAConversationRecipientOnly() {
        val email = ChatPick(0, "Alice+News@Example.com", email = "Alice+News@Example.com")
        assertEquals(NewChatMode.Conversation, automaticChatMode(listOf(email)))
        assertNull(chatSelectionProblem(NewChatMode.Conversation, listOf(email)))
        assertNotNull(chatSelectionProblem(NewChatMode.Group, listOf(email)))
        assertNotNull(chatSelectionProblem(NewChatMode.Blast, listOf(email)))
        assertNotNull(chatSelectionProblem(NewChatMode.Conversation, listOf(alice, email)))
        assertNotNull(chatSelectionProblem(automaticChatMode(listOf(group, email)), listOf(group, email)))
        assertEquals("email:alice+news@example.com", email.threadId)
    }

    @Test
    fun onePickerListKeepsSelectedRowsThroughSearchAndDeduplicatesMatches() {
        val email = ChatPick(0, "Alice", email = "Alice+News@Example.com")
        val selections = listOf(group, email)
        assertEquals(
            listOf(group, email, bob, alice),
            visibleChatPicks(selections, listOf(bob, group, email.copy(email = email.email.lowercase()), bob, alice)),
        )
        assertEquals(selections, visibleChatPicks(selections, emptyList()))
        assertEquals(listOf(email, alice), visibleChatPicks(listOf(email), listOf(alice)))
    }

    @Test
    fun typedEmailLookupOnlyReadsTheExactRecipientAndProfileOptions() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = fakeApi(calls) {
            """{"address":"Alice+News@Example.com","contact_name":"Alice","default_account_id":"outlook:work","accounts":[{"id":"outlook:work","address":"work@example.com"}]}"""
        }
        val result = assertNotNull(api.emailComposeOptions("Alice+News@Example.com", "work"))
        assertEquals("Alice+News@Example.com", result.address)
        assertEquals("Alice", result.contactName)
        assertEquals("outlook:work", result.defaultAccountId)
        assertTrue(result.canCompose)
        assertFalse(result.copy(accounts = emptyList()).canCompose)
        assertEquals("email.compose_options", calls.single().first)
        assertEquals(JsonPrimitive("Alice+News@Example.com"), calls.single().second["address"])
        assertEquals(JsonPrimitive("work"), calls.single().second["profile_id"])
    }

    @Test
    fun nameSuggestionUsesShortReadableNamesAndFallsBackForPoorMatches() {
        assertEquals("Alice · Bob", suggestedChatName(listOf(alice, bob), NewChatMode.Group))
        assertEquals("Copy of Cycling", suggestedChatName(listOf(group), NewChatMode.Group))
        val poorName = alice.copy(title = "alice@example.com")
        assertEquals("New Blast", suggestedChatName(listOf(poorName), NewChatMode.Blast))
        val many = (1L..5L).map { alice.copy(id = it) }
        assertEquals("New group", suggestedChatName(many, NewChatMode.Group))
        assertEquals("New group", suggestedChatName(listOf(group), NewChatMode.Group, maxLength = 10))
        val wide = alice.copy(title = "Áéíóúë")
        assertEquals("New group", suggestedChatName(listOf(wide), NewChatMode.Group, maxLength = 10))
    }

    @Test
    fun preferredNetworkKeepsUsableFallbacksAndExplicitPersonOrGroupRoutes() {
        val telegram = BroadcastChannel(9, "telegram")
        val signal = BroadcastChannel(10, "signal")
        val room = BroadcastChannel(11, "whatsapp", kind = "group")
        val anotherRoom = BroadcastChannel(12, "messenger", kind = "group")
        val a = recipient(alice, listOf(telegram, signal), default = 9)
        val b = recipient(bob, listOf(telegram), default = 9)
        val g = recipient(group, listOf(anotherRoom, room), default = 11)
        val other = alice.copy(id = 5, title = "Carol")
        val c = recipient(other, listOf(telegram), default = 9)
        val audience = listOf(a, b, c, g)
        val previous = mapOf(alice.threadId to 9L, bob.threadId to 9L, other.threadId to 999L)
        val overrides = mapOf(alice.threadId to 9L, group.threadId to 11L)
        val result = preferredBlastRoutes(audience, previous, "signal")
        assertEquals(listOf("signal", "telegram"), preferredBlastNetworks(audience))
        assertEquals(10L, result[alice.threadId])
        assertEquals(9L, result[bob.threadId])
        assertNull(result[other.threadId])
        assertNull(result[group.threadId])
        assertEquals(telegram, blastPickerRoute(a, overrides, result))
        assertEquals(signal, blastPickerRoute(a, overrides - alice.threadId, result))
        assertEquals(telegram, blastPickerRoute(c, overrides, result))
        assertNull(blastPickerRoute(g, emptyMap(), result))
        assertEquals(room, blastPickerRoute(g, overrides, result))

        val automatic = preferredBlastRoutes(audience, result, null)
        assertTrue(automatic.isEmpty())
        assertEquals(telegram, blastPickerRoute(a, emptyMap(), automatic))
        assertEquals(room, blastPickerRoute(g, overrides, automatic))
    }

    @Test
    fun groupCreationUsesTheExactReviewedIdentitiesAndOriginalAudience() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = fakeApi(calls) { method ->
            when (method) {
                "chat.group_options" -> """{"candidates":[{"network":"signal","account_id":"signal:1","identity_ids":[5,7],"available":true}]}"""
                "chat.create_group" -> """{"id":10}"""
                else -> error(method)
            }
        }
        val picks = listOf(alice, group)
        val options = api.newGroupOptions(picks)
        assertEquals(listOf("chat.group_options"), calls.map { it.first })
        api.createSelectedGroup(options.candidates.single(), "Cycling", picks)
        assertEquals(listOf("chat.group_options", "chat.create_group"), calls.map { it.first })
        val request = calls.last().second
        assertEquals(JsonArray(listOf(JsonPrimitive(1))), request["person_ids"])
        assertEquals(JsonArray(listOf(JsonPrimitive(3))), request["group_ids"])
        assertEquals(JsonArray(listOf(JsonPrimitive(5), JsonPrimitive(7))), request["identity_ids"])
    }

    @Test
    fun personalizationUsesReadOnlyExampleModeAndTheThreeInlineButtons() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = fakeApi(calls) {
            """{"available_tokens":["greeting_name","network_name"],"example":{"name":"Cycling","text":"Hello everyone"}}"""
        }
        val result = api.blastPersonalization(4, "Hello {greeting_name}")
        assertEquals(BlastExample("Cycling", "Hello everyone"), result.example)
        assertEquals(listOf("greeting_name", "recipient_name", "network_name"), inlineBlastTokens.map { it.first })
        assertEquals("blast.preview", calls.single().first)
        assertEquals(JsonPrimitive(true), calls.single().second["example_only"])
    }

    private fun fakeApi(calls: MutableList<Pair<String, JsonObject>>, reply: (String) -> String): Api =
        Api(object : CoreClient {
            override val events: SharedFlow<JsonObject> = MutableSharedFlow()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                return MostJson.parseToJsonElement(reply(method))
            }
        })

    private fun recipient(pick: ChatPick, channels: List<BroadcastChannel>, default: Long): BroadcastPreviewRecipient =
        BroadcastPreviewRecipient(pick.threadId, kind = if (pick.group) "group" else "person",
            name = pick.title, channels = channels, conversationId = default, eligible = true)
}
