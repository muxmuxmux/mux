package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Saved pins come first. The remaining shortcuts follow the order in Pin settings (views.md "Pinning").

/** A person a connected account currently reports as online (chat-networks.md "Contact presence"). */
@Serializable
data class OnlineContact(
    @SerialName("person_id") val personId: Long,
    val name: String = "",
    val avatar: String = "",
    val networks: List<String> = emptyList(),
    val nearbyOnly: Boolean = false,
    val locationOnly: Boolean = false,
) {
    val key: String get() = "online:$personId"
}

/** One tile of the pin strip after the pins, in strip order. */
internal sealed interface StripTile {
    val key: String

    data class Story(val entry: GraphStoryPerson) : StripTile {
        override val key: String get() = "story:${entry.stripId}"
    }

    data class Status(val entry: GraphStoryPerson) : StripTile {
        override val key: String get() = "status:${entry.stripId}"
    }

    data class Playing(val friend: SteamPlayingContact) : StripTile {
        override val key: String get() = friend.key
    }

    data class Online(val contact: OnlineContact) : StripTile {
        override val key: String get() = contact.key
    }

    data class Nearby(val endpoint: NearbyEndpoint) : StripTile {
        override val key: String get() = endpoint.tileKey
    }
}

private val GraphStoryPerson.isStatus: Boolean get() = preview.status || preview.isFriendStatus

private val GraphStoryPerson.storyNetwork: String
    get() = preview.network.ifBlank { networks.firstOrNull().orEmpty() }

/**
 * Stories interleaved across networks, one tile per network in turn (views.md "Pinning"). Each
 * network's stories go newest first, and networks take turns in the order of their newest story.
 */
internal fun interleaveStories(stories: List<GraphStoryPerson>): List<GraphStoryPerson> {
    val newestFirst = compareByDescending<GraphStoryPerson> { it.preview.ts }.thenBy { it.groupId }.thenBy { it.person.id }
    val buckets = stories.groupBy { it.storyNetwork }.values
        .map { it.sortedWith(newestFirst) }
        .sortedWith(compareByDescending<List<GraphStoryPerson>> { it.first().preview.ts }.thenBy { it.first().storyNetwork })
    val out = ArrayList<GraphStoryPerson>(stories.size)
    var round = 0
    while (out.size < stories.size) {
        for (bucket in buckets) bucket.getOrNull(round)?.let(out::add)
        round++
    }
    return out
}

internal fun Thread.pinStoryScope(): Long? = personId?.takeIf { it > 0 }
    ?: groupId.takeIf { it > 0 }?.let { -it }
    ?: conversationId.takeIf { it > 0 }?.let { -it }

/** Each contact uses the first enabled category in their saved order. */
internal fun stripTiles(
    pins: List<Thread>,
    stories: List<GraphStoryPerson>,
    steamPlaying: List<SteamPlayingContact>,
    online: List<OnlineContact>,
    endpoints: List<NearbyEndpoint>,
    preferences: PinPreferences = PinPreferences(),
): List<StripTile> = buildList {
    val seen = pins.mapNotNullTo(mutableSetOf()) { it.pinStoryScope() }
    for (category in preferences.categories.distinct()) {
        if (category in preferences.hiddenCategories) continue
        when (category) {
            PinShortcutCategory.Nearby -> for (endpoint in nearbyEndpointTiles(endpoints, pins)) {
                if (endpoint.personId <= 0 || seen.add(endpoint.personId)) add(StripTile.Nearby(endpoint))
            }
            PinShortcutCategory.Online -> for (contact in online) {
                if ((!contact.nearbyOnly || contact.locationOnly) && contact.personId > 0 && seen.add(contact.personId)) {
                    add(StripTile.Online(contact))
                }
            }
            PinShortcutCategory.Stories -> {
                val (statuses, storyEntries) = unpinnedStoryPeople(stories, seen).partition { it.isStatus }
                val (unviewed, viewed) = storyEntries.partition { it.unseenTs > 0 }
                for (story in interleaveStories(unviewed)) if (seen.add(story.stripId)) add(StripTile.Story(story))
                for (status in statuses.sortedByDescending { it.preview.ts }) if (seen.add(status.stripId)) add(StripTile.Status(status))
                for (story in interleaveStories(viewed)) if (seen.add(story.stripId)) add(StripTile.Story(story))
            }
            PinShortcutCategory.Activity -> for (friend in steamPlaying) {
                if (friend.personId > 0 && seen.add(friend.personId)) add(StripTile.Playing(friend))
            }
        }
    }
}

@Composable
internal fun rememberOnlinePeople(api: Api, profileId: String?, visible: Boolean,
    sharedAccess: androidx.compose.runtime.State<Int>? = null,
): List<OnlineContact> {
    val access = sharedAccess ?: rememberMapLocationAccess(api, visible)
    val revision = access.value
    var contacts by remember(api, profileId, visible, revision) { mutableStateOf(emptyList<OnlineContact>()) }
    LaunchedEffect(api, profileId, visible, revision) {
        if (!visible) return@LaunchedEffect
        val refresh = Channel<Unit>(Channel.CONFLATED)
        launch {
            api.client.events.collect {
                if (it.isPeopleEvent() || it.type() in setOf(
                    "presence.changed", "profile.about.changed", "steam.presence.changed",
                    "account.changed", "profiles.changed", "devicesync.changed", "settings.changed",
                )) refresh.trySend(Unit)
            }
        }
        refresh.trySend(Unit)
        for (update in refresh) {
            AppForeground.await() // no core reads while the app is in the background; one refresh on return
            if (access.value != revision) break
            val next = try {
                api.client.request<List<OnlineContact>>("presence.online", buildJsonObject {
                    put("profile_id", profileId ?: EverythingProfileId)
                })
            } catch (e: Exception) {
                e.rethrowCancellation()
                emptyList()
            }
            kotlinx.coroutines.currentCoroutineContext().ensureActive()
            if (access.value != revision) break
            contacts = next
        }
    }
    return contacts
}
