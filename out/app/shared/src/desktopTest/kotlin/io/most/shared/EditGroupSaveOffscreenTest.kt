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
}
