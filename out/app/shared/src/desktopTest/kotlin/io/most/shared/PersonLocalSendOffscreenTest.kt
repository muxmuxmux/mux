package io.most.shared

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue
import kotlin.test.fail

@OptIn(ExperimentalCoroutinesApi::class)
class PersonLocalSendOffscreenTest {
    @Test
    fun aMergedChatShowsAndAcceptsAnOfferOnItsExactLocalSendRoute() = runTest {
        val deviceChat = 9L
        val otherDeviceChat = 8L
        val preview = "Fictional message from a nearby phone"
        val offer = LocalSendOffer(
            id = "offer-1",
            conversation_id = deviceChat,
            device = LocalSendDevice(alias = "Fixture phone"),
            verified = true,
            text = true,
            files = listOf(LocalSendOfferFile(preview = preview)),
        )
        val person = PersonDetail(
            id = 1,
            displayName = "Alice",
            channels = listOf(
                PersonChannel(deviceChat, "local", "localsend", "dm"),
                PersonChannel(otherDeviceChat, "local", "localsend", "dm"),
                PersonChannel(10, "filtered", "localsend", "dm"),
                PersonChannel(11, "local", "localsend", "dm", archiveReadOnly = true),
                PersonChannel(12, "telegram", "telegram", "dm"),
            ),
            defaultChannel = DefaultChannel(conversationId = 12, accountId = "telegram"),
        )
        val pushed = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val reads = mutableListOf<Long>()
        val responses = mutableListOf<JsonObject>()
        var waiting = false
        val api = Api(object : CoreClient {
            override val events = pushed

            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "person.get" -> MostJson.encodeToJsonElement(person)
                "prefs.get", "draft.get" -> buildJsonObject {}
                "draft.set" -> JsonNull
                "localsend.chat_state" -> {
                    val id = params.getValue("conversation_id").jsonPrimitive.long
                    reads += id
                    assertEquals(EverythingProfileId, params.getValue("profile_id").jsonPrimitive.content)
                    MostJson.encodeToJsonElement(LocalSendChatState(offer = offer.takeIf { waiting && id == deviceChat }))
                }
                "localsend.respond" -> {
                    responses += params
                    waiting = false
                    assertTrue(pushed.tryEmit(buildJsonObject {
                        put("type", "localsend.offer_answered")
                        put("offer_id", offer.id)
                    }))
                    JsonNull
                }
                else -> buildJsonArray {}
            }
        })

        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            buttonScene(content = {
                PersonScreen(api, person.id, onBack = {}, onOpenConversation = { _, _ -> fail("Opened a separate chat") },
                    onOpenProfile = {}, initialAccountIds = listOf("local", "telegram"))
            }) {
                assertEquals(setOf(deviceChat, otherDeviceChat), reads.toSet())
                assertFalse(shows(preview))
                waiting = true
                assertTrue(pushed.tryEmit(buildJsonObject {
                    put("type", "localsend.offer")
                    put("offer", MostJson.encodeToJsonElement(offer))
                }))
                frame()
                assertTrue(shows(preview))
                press("Accept")
                frame()
                assertEquals(listOf(buildJsonObject {
                    put("conversation_id", deviceChat)
                    put("profile_id", EverythingProfileId)
                    put("offer_id", offer.id)
                    put("accept", true)
                }), responses)
                assertFalse(shows(preview))
            }
        } finally {
            Dispatchers.resetMain()
        }
    }
}
