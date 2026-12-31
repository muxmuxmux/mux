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
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

@OptIn(ExperimentalCoroutinesApi::class)
class MergedFinderHistoryOffscreenTest {
    @Test
    fun mergedMeShowsExactFinderHistoryAndClearsItOnAProfileRestriction() = runTest {
        val account = "applefindmy:fixture"
        val now = nowMillis()
        val laptop = FinderDeviceSummary(account, "applefindmy", "fixture-laptop", "Example laptop",
            status = "online", recordedAt = now - 30_000, conversationId = 11, personId = 1, source = "provider",
            history = listOf(FinderStatusObservation("offline", now - 120_000)))
        val phone = laptop.copy(deviceId = "fixture-phone", name = "Filtered phone", conversationId = 12,
            accountId = "applefindmy:other")
        val person = PersonDetail(1, displayName = "Me", isSelf = true,
            channels = listOf(PersonChannel(11, account, "applefindmy", "dm", unreadCount = 1),
                PersonChannel(12, phone.accountId, "applefindmy", "dm")))
        val pushed = MutableSharedFlow<JsonObject>(extraBufferCapacity = 8)
        val calls = mutableListOf<String>()
        val opened = mutableListOf<Long>()
        var visible = true
        val api = Api(object : CoreClient {
            override val events = pushed
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method
                return when (method) {
                    "person.get" -> MostJson.encodeToJsonElement(person)
                    "finder.devices.list" -> {
                        assertEquals(1L, params.long("person_id"))
                        assertEquals(EverythingProfileId, params["profile_id"]?.jsonPrimitive?.content)
                        MostJson.encodeToJsonElement(if (visible) listOf(laptop, phone) else emptyList())
                    }
                    "draft.set" -> JsonNull
                    "prefs.get", "draft.get" -> buildJsonObject {}
                    else -> buildJsonArray {}
                }
            }
        })

        val foreground = AppForeground.visible.value
        Dispatchers.setMain(StandardTestDispatcher(testScheduler))
        AppForeground.set(true)
        try {
            probePage({
                PersonScreen(api, person.id, onBack = {}, onOpenConversation = { id, _ -> opened += id },
                    onOpenProfile = {}, initialAccountIds = listOf(account))
            }) {
                awaitText("Apple Find My · Reported online")
                awaitText("Apple Find My · Reported offline")
                assertFalse(shows(phone.name))
                click(laptop.name)
                assertEquals(listOf(11L), opened)
                assertFalse(calls.any { it == "channel.mark_read" || it == "finder.devices.play_sound" })
                visible = false
                assertTrue(pushed.tryEmit(buildJsonObject { put("type", "profiles.changed") }))
                await("profile recheck to remove the old device and status") { !shows(laptop.name) }
                assertFalse(shows("Apple Find My · Reported online"))
            }
        } finally {
            AppForeground.set(foreground)
            Dispatchers.resetMain()
        }
    }
}
