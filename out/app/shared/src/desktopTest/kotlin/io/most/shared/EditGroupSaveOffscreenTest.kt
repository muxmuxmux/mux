package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals

class EditGroupSaveOffscreenTest {
    @Test
    fun twoTapsOnConfirmBeforeARedrawUnlinkOnce() = runTest {
        val splits = mutableListOf<JsonElement?>()
        val done = mutableListOf<Long>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "group.get" -> MostJson.encodeToJsonElement(GroupDetail(1, title = "Hiking", merged = true, conversations = listOf(
                    PersonChannel(1, network = "whatsapp", kind = "group", title = "Hiking"),
                    PersonChannel(2, network = "signal", kind = "group", title = "Hiking photos"),
                )))
                "groups.split" -> { splits += params["conversation_id"]; JsonNull }
                else -> JsonArray(emptyList())
            }
        })
        frameScene(content = { EditGroupScreen(api, 1, onBack = {}, onDone = { done += it }) }) {
            click("Hiking photos")
            frame()
            click("Unlink")
            frame()
            assertEquals(true, shows("Unlink conversations?"))
            click("Unlink", times = 2)
            frame()
            assertEquals(listOf<JsonElement?>(JsonPrimitive(2)), splits)
            assertEquals(listOf(1L), done)
        }
    }

    @Test
    fun savingAgainAfterAFailedUnlinkSkipsTheOnesAlreadyOut() = runTest {
        val splits = mutableListOf<JsonElement?>()
        val done = mutableListOf<Long>()
        var refuses: JsonElement? = JsonPrimitive(3)
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "group.get" -> MostJson.encodeToJsonElement(GroupDetail(1, title = "Hiking", merged = true, conversations = listOf(
                    PersonChannel(1, network = "whatsapp", kind = "group", title = "Hiking"),
                    PersonChannel(2, network = "signal", kind = "group", title = "Hiking photos"),
                    PersonChannel(3, network = "telegram", kind = "group", title = "Hiking maps"),
                )))
                "groups.split" -> {
                    if (params["conversation_id"] == refuses) throw CoreError("busy")
                    splits += params["conversation_id"]
                    JsonNull
                }
                else -> JsonArray(emptyList())
            }
        })
        frameScene(content = { EditGroupScreen(api, 1, onBack = {}, onDone = { done += it }) }) {
            click("Hiking photos")
            click("Hiking maps")
            frame()
            repeat(2) {
                click("Unlink")
                frame()
                click("Unlink")
                frame()
                refuses = null
            }
            assertEquals(listOf<JsonElement?>(JsonPrimitive(2), JsonPrimitive(3)), splits)
            assertEquals(listOf(1L), done)
        }
    }

    @Test
    fun savingAgainAfterEveryOwnConversationWasUnlinkedDoesNotMergeOneBack() = runTest {
        val merges = mutableListOf<JsonElement?>()
        val splits = mutableListOf<JsonElement?>()
        val done = mutableListOf<Long>()
        var refuses: JsonElement? = JsonPrimitive(2)
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "group.get" -> MostJson.encodeToJsonElement(GroupDetail(1, title = "Hiking", merged = true, conversations = listOf(
                    PersonChannel(1, network = "whatsapp", kind = "group", title = "Hiking"),
                    PersonChannel(2, network = "signal", kind = "group", title = "Hiking photos"),
                )))
                "hub.threads" -> MostJson.encodeToJsonElement(listOf(Thread("c:9", kind = "group", conversationId = 9,
                    conversationKind = "group", conversationIds = listOf(9), title = "Climbing", networks = listOf("telegram"))))
                "groups.merge" -> {
                    merges += params["conversation_ids"]
                    MostJson.encodeToJsonElement(GroupMergeResult(conversationId = 1))
                }
                "groups.split" -> {
                    if (params["conversation_id"] == refuses) throw CoreError("busy")
                    splits += params["conversation_id"]
                    JsonNull
                }
                else -> JsonArray(emptyList())
            }
        })
        frameScene(content = { EditGroupScreen(api, 1, onBack = {}, onDone = { done += it }) }) {
            click("Hiking")
            click("Hiking photos")
            click("Climbing")
            frame()
            repeat(2) {
                click("Merge")
                frame()
                click("Merge")
                frame()
                refuses = null
            }
            assertEquals(listOf<JsonElement?>(JsonArray(listOf(JsonPrimitive(1), JsonPrimitive(9)))), merges)
            assertEquals(listOf<JsonElement?>(JsonPrimitive(1), JsonPrimitive(2)), splits)
            assertEquals(listOf(9L), done)
        }
    }

    @Test
    fun savingAContactAgainAfterAFailedSplitDoesNotMergeAgain() = runTest {
        val merges = mutableListOf<JsonElement?>()
        val splits = mutableListOf<JsonObject>()
        val done = mutableListOf<Long>()
        var refuses = true
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "person.get" -> MostJson.encodeToJsonElement(PersonDetail(5, displayName = "Alice", identities = listOf(
                    IdentityInfo(51, network = "whatsapp", displayName = "Alice"),
                    IdentityInfo(52, network = "signal", displayName = "Alice Office"),
                )))
                "people.search" -> MostJson.encodeToJsonElement(listOf(PersonSummary(3, displayName = "Alice Example")))
                "people.merge" -> {
                    merges += params["person_ids"]
                    MostJson.encodeToJsonElement(MergeResult(personId = 3)) // Person 5 is gone after it.
                }
                "people.split" -> {
                    if (refuses) throw CoreError("busy")
                    splits += params
                    MostJson.encodeToJsonElement(MergeResult(personId = 9))
                }
                else -> JsonArray(emptyList())
            }
        })
        frameScene(content = { EditPersonScreen(api, 5, onBack = {}, onDone = { done += it }) }) {
            click("Alice Office")
            click("Alice Example")
            frame()
            click("Save")
            frame()
            assertEquals(true, shows("busy"))
            refuses = false
            click("Save")
            frame()
            assertEquals(listOf<JsonElement?>(JsonArray(listOf(JsonPrimitive(5), JsonPrimitive(3)))), merges)
            assertEquals(JsonPrimitive(3), splits.single()["person_id"])
            assertEquals(listOf(3L), done)
        }
    }
}
