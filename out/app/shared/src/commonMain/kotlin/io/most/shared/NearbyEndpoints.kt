package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
data class NearbyEndpoint(
    val network: String,
    val accountId: String,
    val id: String,
    val label: String,
    val conversationId: Long = 0,
    val online: Boolean = false,
    val personId: Long = 0,
    val personName: String = "",
    val personAvatar: String = "",
) {
    val key: String get() = "nearby:$network:${accountId.length}:$accountId:$id"
    internal val tileKey: String get() = if (personId > 0) "nearby:person:$personId" else key
}

internal val nearbyEndpointNetworks = setOf("bitchat", "bonjour", "localsend", "kdeconnect")

private const val MuxChatEndpointNetwork = "muxchat"
private val nearbyLocalEvents = setOf(
    "bitchat.state", "localsend.state", "localsend.devices", "kdeconnect.state", "nearby.visible", "nearby.endpoints_changed",
)
private val nearbyScopeEvents = setOf(
    "profiles.changed", "devicesync.changed", "settings.changed", "core.ready", "desktop.connected",
    "people.changed", "person.avatars_changed", "account.removed",
)

internal suspend fun Api.openNearbyEndpoint(profileId: String?, endpoint: NearbyEndpoint): Conversation =
    client.request("nearby.endpoint.open", buildJsonObject {
        put("profile_id", profileId ?: EverythingProfileId)
        put("network", endpoint.network)
        put("account_id", endpoint.accountId)
        put("id", endpoint.id)
    })

@Composable
internal fun rememberNearbyEndpoints(api: Api, profileId: String?, visible: Boolean, pollLocal: Boolean): List<NearbyEndpoint> {
    var endpoints by remember(api, profileId, visible) { mutableStateOf(emptyList<NearbyEndpoint>()) }
    LaunchedEffect(api, profileId, visible, pollLocal) {
        if (!visible) return@LaunchedEffect
        val refresh = Channel<Unit>(Channel.CONFLATED)
        launch {
            api.client.events.collect { event ->
                val type = event.type()
                val muxChatChanged = type == "conversation.changed" &&
                    ((event["conversation"] as? JsonObject)?.get("network") as? JsonPrimitive)?.content == MuxChatEndpointNetwork
                if (type in nearbyScopeEvents || (pollLocal && type in nearbyLocalEvents) || muxChatChanged) {
                    refresh.trySend(Unit)
                }
            }
        }
        // Cached discovery and authenticated Mux presence can expire without an event.
        // With no such snapshot to refresh, the collector waits for state changes.
        launch {
            while (true) {
                delay(15_000)
                AppForeground.await()
                if (pollLocal || endpoints.any { it.online }) refresh.trySend(Unit)
            }
        }
        refresh.trySend(Unit)
        for (update in refresh) {
            AppForeground.await() // no core reads while the app is in the background; one refresh on return
            endpoints = try {
                api.client.request<List<NearbyEndpoint>>("nearby.endpoints", buildJsonObject {
                    put("profile_id", profileId ?: EverythingProfileId)
                })
            } catch (e: Exception) {
                e.rethrowCancellation()
                emptyList()
            }
        }
    }
    return if (IncognitoState.on) endpoints.filterNot { it.network == MuxChatEndpointNetwork } else endpoints
}

internal fun nearbyEndpointTiles(endpoints: List<NearbyEndpoint>, pins: List<Thread>): List<NearbyEndpoint> {
    val pinConversations = pins.flatMap { it.conversationIds + it.conversationId }.filter { it > 0 }.toSet()
    val pinnedPeople = pins.mapNotNull { it.personId }.toSet()
    val tiles = linkedMapOf<String, NearbyEndpoint>()
    for (endpoint in endpoints) {
        if (endpoint.personId in pinnedPeople || endpoint.conversationId in pinConversations) continue
        val old = tiles[endpoint.tileKey]
        if (old == null || !old.online && endpoint.online) tiles[endpoint.tileKey] = endpoint
    }
    return tiles.values.toList()
}

internal fun Conversation.nearbyContactChat(): Long? = threadPersonId?.takeIf {
    it > 0 && kind == "dm" && threadKind == "person" && !archiveReadOnly
}
