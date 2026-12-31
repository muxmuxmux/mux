package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse

class FinderDeviceChatOffscreenTest {
    @Test
    fun deviceStatusAndRealRouteActionsUseTheSharedChatPage() = runTest {
        val account = "applefindmy:fixture"
        val now = nowMillis()
        val receivedAt = now - 30_000
        val device = FinderDeviceSummary(account, "applefindmy", "fixture-device", "Example laptop",
            status = "online", recordedAt = receivedAt, conversationId = 7, source = "provider", canPlaySound = true,
            location = FinderLocation(45.4, -75.7, observedAt = now - 60_000, receivedAt = receivedAt),
            history = listOf(FinderStatusObservation("offline", now - 86_400_000)))
        val conversation = Conversation(7, accountId = account, network = "applefindmy", title = device.name)
        val calls = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method
                assertEquals(7L, params.long("conversation_id"))
                assertEquals("fixture-profile", params["profile_id"]?.jsonPrimitive?.content)
                return when (method) {
                    "finder.devices.thread" -> MostJson.encodeToJsonElement(device)
                    "finder.routes.list" -> MostJson.parseToJsonElement("""{"linked":{"route_id":"fixture-route",
                        "network":"muxchat","name":"Example laptop","can_open":true},"choices":[]}""")
                    "finder.routes.open" -> {
                        assertEquals("fixture-route", params["route_id"]?.jsonPrimitive?.content)
                        MostJson.parseToJsonElement("""{"conversation_id":42}""")
                    }
                    "finder.devices.play_sound" -> MostJson.parseToJsonElement("""{"accepted":true}""")
                    else -> error("Unexpected $method")
                }
            }
        })
        var opened = 0L
        var mapped = 0L
        val foreground = AppForeground.visible.value
        AppForeground.set(true)
        try {
            probePage({
                FinderDeviceChat(api, conversation, FinderProvider.Apple, "fixture-profile", onBack = {},
                    onOpenProfile = {}, onOpenAccount = {}, onOpenMap = { mapped = it }, onOpenConversation = { opened = it })
            }) {
                awaitText("Reported online")
                awaitText("Reported offline")
                awaitText("Open Mux chat")
                assertFalse(shows("Status history"))
                assertFalse(shows("Send Ping"))
                click("Show on map")
                assertEquals(7L, mapped)
                click("Open Mux chat")
                await("the bound paired chat") { opened == 42L }
                click("Play Sound")
                awaitText("Apple Find My accepted the request.")
                assertEquals(1, calls.count { it == "finder.devices.play_sound" })
            }
        } finally {
            AppForeground.set(foreground)
        }
    }
}
