package io.most.shared

import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/** The pin strip (views.md "Pinning"). */
class PinStripTest {
    @Test
    fun onlineBadgesKeepActualNetworksAndLeaveRoomForTheStartDot() {
        assertEquals(emptyList(), presenceBadgeNetworks(listOf("", "unknown-fixture")))
        assertEquals(listOf("muxchat"), presenceBadgeNetworks(listOf("muxchat", "", "muxchat")))
        val known = listOf("telegram", "discord", "steam", "signal", "slack")
        val badges = presenceBadgeNetworks(known + listOf("discord", "unknown-fixture"))
        assertEquals(known, badges)

        for (count in 1..badges.size) {
            val layout = assertNotNull(avatarBadgeLayout(badges.take(count), 52))
            assertTrue(layout.slots.all { it.centerX - layout.diameter / 2 > 14 }, "badges overlap the online dot")
        }
    }

    @Test
    fun theFirstPinLinesUpWithTheHubRows() {
        // A pin is 72 dp wide with its 52 dp avatar centred, so 2 dp of padding puts the avatar 12 dp
        // in, where the hub rows' avatars sit.
        assertEquals(2.dp, PinStripPadding)
    }

    @Test
    fun theNameUnderAPinIsAFirstNameOrTheTitle() {
        assertEquals("Alice", pinName(Thread("p", kind = "person", title = "Alice Example")))
        assertEquals("Climbing crew", pinName(Thread("g", kind = "group", title = "Climbing crew")))
        assertEquals("Unknown", pinName(Thread("p", kind = "person")))
        assertEquals("Unnamed chat", pinName(Thread("s")))
    }

    @Test
    fun steamActivityFollowsPinsAndStories() {
        val friend = SteamPlayingContact(11, "Alice", "", "Fixture Game")
        assertEquals("Playing Fixture Game", friend.label)
        assertEquals("In game", friend.copy(game = "").label)
        assertEquals(listOf("person:11", "story:12", friend.key, "nearby:peer"),
            pinStripPositions(listOf("person:11"), listOf(12), listOf(friend.key, "nearby:peer")).keys.toList())
    }

    @Test
    fun onlineMuxPeerOpensItsExactChatWithoutSending() = runTest {
        val endpoint = NearbyEndpoint("muxchat", "muxchat:fixture-2", "fixture-2", "My device",
            conversationId = 18, online = true)
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                calls += method to params
                return buildJsonObject {
                    put("id", 18)
                    put("title", "My device")
                }
            }
        })
        assertEquals(18L, api.openNearbyEndpoint("work-fixture", endpoint).id)
        assertEquals(listOf("nearby.endpoint.open" to buildJsonObject {
            put("profile_id", "work-fixture")
            put("network", "muxchat")
            put("account_id", "muxchat:fixture-2")
            put("id", "fixture-2")
        }), calls)

        val sameName = endpoint.copy(accountId = "muxchat:fixture-3", id = "fixture-3", conversationId = 19)
        val pins = listOf(Thread("person:7", conversationId = 17, conversationIds = listOf(17, 18)))
        assertEquals(listOf(sameName), nearbyEndpointTiles(listOf(endpoint, sameName), pins))
    }

    @Test
    fun nearbyDestinationsFollowStoriesAndDeduplicateOnlyTheExactPinnedChat() {
        val mesh = NearbyEndpoint("bitchat", "mesh-owner", "peer-a", "Alice", conversationId = 7)
        val different = NearbyEndpoint("bitchat", "mesh-owner", "peer-b", "Alice", conversationId = 8)
        val device = NearbyEndpoint("localsend", "wifi-owner", "device-a", "Alice")
        val pins = listOf(Thread("person:11", conversationId = 2, conversationIds = listOf(2, 7)))
        val endpoints = nearbyEndpointTiles(listOf(mesh, different, different, device), pins)
        assertEquals(listOf(different, device), endpoints)
        assertEquals(listOf("person:11", "story:12", different.key, device.key),
            pinStripPositions(pins.map { it.id }, listOf(12), endpoints.map { it.key }).keys.toList())
        assertEquals(listOf(mesh, different, device), nearbyEndpointTiles(listOf(mesh, different, device), emptyList()))
    }
}
