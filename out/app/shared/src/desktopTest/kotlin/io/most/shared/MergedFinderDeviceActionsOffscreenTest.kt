package io.most.shared

import androidx.compose.runtime.mutableIntStateOf
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class MergedFinderDeviceActionsOffscreenTest {
    private val personId = 10L
    private val profileId = "fixture-visible"
    private val phone = FinderDeviceSummary("apple:fixture-1", FinderProvider.Apple.network, "fixture-phone",
        "Fixture iPhone", conversationId = 11, personId = personId, source = "provider", deviceType = "iPhone",
        relationship = "owned", location = FinderLocation(45.0, -75.0))
    private val family = FinderDeviceSummary("apple:fixture-2", FinderProvider.Apple.network, "fixture-laptop",
        "Fixture MacBook", conversationId = 12, personId = personId, source = "provider", deviceType = "MacBook",
        relationship = "family_shared", locationDisabled = true)

    @Test fun offersExactDeviceActionsWithoutReadingAllDevicesOrSendingAutomatically() = runTest {
        val api = FixtureApi { if (it == 11L) phone.copy(canPlaySound = true) else family.copy(canPlaySound = true) }
        val chats = mutableListOf<Pair<Long, String>>()
        val maps = mutableListOf<Long>()
        val access = mutableIntStateOf(0)
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            buttonScene(content = {
                MergedFinderDeviceActions(api.api, listOf(phone, family), personId, profileId, access,
                    onOpenConversation = { id, title -> chats += id to title }, onOpenMap = { maps += it })
            }) {
                assertTrue(shows("Find My devices"))
                assertFalse(shows("Fixture iPhone"))
                press("Find My devices")
                frame()
                assertTrue(api.reads.isEmpty())
                assertTrue(api.soundCalls.isEmpty())
                press("Fixture iPhone")
                frame()
                assertEquals(listOf(11L), api.reads)
                assertTrue(isOn("Play Sound"))
                press("Play Sound")
                frame()
                assertEquals(listOf(11L), api.soundCalls)
                assertTrue(shows("Apple Find My accepted the request."))
                press("Show on map")
                press("Open device chat")
                assertEquals(listOf(11L), maps)
                assertEquals(listOf(11L to "Fixture iPhone"), chats)
                press("Fixture iPhone")
                frame()
                press("Fixture MacBook")
                frame()
                assertEquals(listOf(11L, 12L), api.reads)
                assertTrue(shows("Open in Apple Find My"))
                assertFalse(shows("Play Sound"))
                assertFalse(shows("Show on map"))
                press("Open device chat")
                assertEquals(12L to "Fixture MacBook", chats.last())
                assertEquals(listOf(11L), api.soundCalls)
            }
        } finally {
            Dispatchers.resetMain()
        }
    }

    @Test fun dropsMismatchedResponsesAndRejectsActionsAfterSameProfileAccessChanges() = runTest {
        var exact = phone.copy(accountId = family.accountId, canPlaySound = true)
        val api = FixtureApi { exact }
        val access = mutableIntStateOf(0)
        val opened = mutableListOf<Long>()
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        try {
            buttonScene(content = {
                MergedFinderDeviceActions(api.api, listOf(phone), personId, profileId, access,
                    onOpenConversation = { id, _ -> opened += id }, onOpenMap = { opened += it })
            }) {
                press("Find My devices")
                frame()
                assertFalse(shows("Play Sound"))
                assertFalse(shows("Open device chat"))
                assertFalse(shows("Show on map"))
                exact = phone.copy(canPlaySound = true)
                access.intValue++
                frame()
                press("Find My devices")
                frame()
                assertTrue(shows("Open device chat"))
                access.intValue++
                press("Play Sound")
                press("Show on map")
                press("Open device chat")
                frame()
                assertTrue(api.soundCalls.isEmpty())
                assertTrue(opened.isEmpty())
                assertFalse(shows("Open device chat"))
            }
        } finally {
            Dispatchers.resetMain()
        }
    }

    private inner class FixtureApi(detail: (Long) -> FinderDeviceSummary) {
        val reads = mutableListOf<Long>()
        val soundCalls = mutableListOf<Long>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()

            override suspend fun call(method: String, params: JsonObject) = when (method) {
                "finder.devices.thread" -> {
                    assertEquals(profileId, params.getValue("profile_id").jsonPrimitive.content)
                    val id = params.getValue("conversation_id").jsonPrimitive.long
                    reads += id
                    MostJson.encodeToJsonElement(detail(id))
                }
                "finder.devices.play_sound" -> {
                    assertEquals(profileId, params.getValue("profile_id").jsonPrimitive.content)
                    soundCalls += params.getValue("conversation_id").jsonPrimitive.long
                    buildJsonObject { put("accepted", true) }
                }
                else -> JsonNull
            }
        })
    }
}
