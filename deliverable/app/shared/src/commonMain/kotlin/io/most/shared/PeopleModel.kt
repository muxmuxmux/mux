package io.most.shared

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Kotlin mirrors of the core's hub-thread, person and merge types (core/store/threads.go,
// core/people), plus typed wrappers for their API methods.

/** One hub row: a person thread, a group thread or a standalone thread (views.md). */
@Serializable
data class Thread(
    val id: String,
    val kind: String = "standalone",
    val personId: Long? = null,
    val conversationId: Long = 0,
    val conversationKind: String = "",
    val conversationIds: List<Long> = emptyList(),
    val title: String = "",
    val avatar: String = "",
    val networks: List<String> = emptyList(),
    val accountIds: List<String> = emptyList(),
    val lastActivityTs: Long = 0,
    val unreadCount: Int = 0,
    val muted: Boolean = false,
    val preview: String = "",
    val previewFromMe: Boolean = false,
    val previewSender: String = "",
    val previewNetwork: String = "",
    val pinned: Boolean = false,
    val pinPosition: Int = 0,
)

@Serializable
data class ThreadInfo(val threadId: String, val kind: String = "", val personId: Long? = null, val pinned: Boolean = false)

@Serializable
data class IdentityInfo(
    val id: Long,
    val network: String = "",
    val nativeId: String = "",
    val displayName: String = "",
    val avatar: String = "",
    val phones: List<String> = emptyList(),
    val emails: List<String> = emptyList(),
    val source: String = "",
) {
    /** The handle shown under the name: a phone, an email, or the network's own ID. */
    val handle: String get() = phones.firstOrNull() ?: emails.firstOrNull() ?: nativeId
}

@Serializable
data class PersonSummary(
    val id: Long,
    val displayName: String = "",
    val avatar: String = "",
    val isSelf: Boolean = false,
    val networks: List<String> = emptyList(),
    val identities: List<IdentityInfo> = emptyList(),
    val lastActivityTs: Long = 0,
)

/** One of a person's 1:1 channels, for the reply picker. */
@Serializable
data class PersonChannel(
    val id: Long,
    val accountId: String = "",
    val network: String = "",
    val kind: String = "",
    val title: String = "",
    val lastActivityTs: Long = 0,
    val unreadCount: Int = 0,
    val lastSentTs: Long = 0,
)

@Serializable
data class PersonDetail(
    val id: Long,
    val displayName: String = "",
    val avatar: String = "",
    val isSelf: Boolean = false,
    val networks: List<String> = emptyList(),
    val identities: List<IdentityInfo> = emptyList(),
    val includeGroups: Boolean = true,
    val threadId: String = "",
    val pinned: Boolean = false,
    val channels: List<PersonChannel> = emptyList(),
    val replyConversationId: Long = 0,
)

/** A person-view row: an item of the person thread, or a group the person is in (views.md). */
@Serializable
data class TimelineEntry(
    val type: String,
    val ts: Long = 0,
    val network: String = "",
    val item: Item? = null,
    val group: Conversation? = null,
)

@Serializable
data class SuggestionView(val id: String, val persons: List<PersonSummary> = emptyList())

@Serializable
data class MergeResult(val personId: Long = 0)

/** The hub's filters; empty lists do not filter. */
data class HubFilter(
    val kinds: List<String> = emptyList(),
    val networks: List<String> = emptyList(),
    val unreadOnly: Boolean = false,
)

private fun longs(values: List<Long>) = JsonArray(values.map { JsonPrimitive(it) })
private fun strings(values: List<String>) = JsonArray(values.map { JsonPrimitive(it) })

suspend fun Api.threads(filter: HubFilter = HubFilter(), limit: Int = 400): List<Thread> =
    client.request("hub.threads", buildJsonObject {
        put("limit", limit)
        if (filter.kinds.isNotEmpty()) put("kinds", strings(filter.kinds))
        if (filter.networks.isNotEmpty()) put("networks", strings(filter.networks))
        if (filter.unreadOnly) put("unread_only", true)
    })

suspend fun Api.threadOfConversation(conversationId: Long): ThreadInfo =
    client.request("thread.get", buildJsonObject { put("conversation_id", conversationId) })

suspend fun Api.pin(threadId: String): ThreadInfo =
    client.request("hub.pin", buildJsonObject { put("thread_id", threadId) })

suspend fun Api.unpin(threadId: String): ThreadInfo =
    client.request("hub.unpin", buildJsonObject { put("thread_id", threadId) })

suspend fun Api.reorderPins(threadIds: List<String>) {
    client.call("hub.reorder_pins", buildJsonObject { put("thread_ids", strings(threadIds)) })
}

suspend fun Api.person(personId: Long): PersonDetail =
    client.request("person.get", buildJsonObject { put("person_id", personId) })

suspend fun Api.timeline(personId: Long, includeGroups: Boolean, beforeTs: Long = 0, limit: Int = 50): List<TimelineEntry> =
    client.request("person.timeline", buildJsonObject {
        put("person_id", personId); put("include_groups", includeGroups); put("before_ts", beforeTs); put("limit", limit)
    })

suspend fun Api.setIncludeGroups(personId: Long, include: Boolean) {
    client.call("person.set_include_groups", buildJsonObject { put("person_id", personId); put("include", include) })
}

suspend fun Api.searchPeople(query: String, limit: Int = 60): List<PersonSummary> =
    client.request("people.search", buildJsonObject { put("query", query); put("limit", limit) })

suspend fun Api.suggestions(): List<SuggestionView> = client.request("people.suggestions")

suspend fun Api.acceptSuggestion(id: String, personIds: List<Long> = emptyList(), identityIds: List<Long> = emptyList()): MergeResult =
    client.request("people.accept", buildJsonObject {
        put("suggestion_id", id); put("person_ids", longs(personIds)); put("identity_ids", longs(identityIds))
    })

suspend fun Api.dismissSuggestion(id: String) {
    client.call("people.dismiss", buildJsonObject { put("suggestion_id", id) })
}

suspend fun Api.merge(personIds: List<Long>, identityIds: List<Long> = emptyList()): MergeResult =
    client.request("people.merge", buildJsonObject { put("person_ids", longs(personIds)); put("identity_ids", longs(identityIds)) })

suspend fun Api.split(personId: Long, identityIds: List<Long>): MergeResult =
    client.request("people.split", buildJsonObject { put("person_id", personId); put("identity_ids", longs(identityIds)) })

suspend fun Api.rename(personId: Long, name: String) {
    client.call("people.rename", buildJsonObject { put("person_id", personId); put("name", name) })
}

/** The event types after which hub rows, persons or suggestions may have changed. */
val HubEvents = setOf("item.added", "item.changed", "conversation.changed", "core.ready", "account.changed", "hub.changed", "people.changed")

fun JsonObject.isPeopleEvent(): Boolean = type() == "hub.changed" || type() == "people.changed"
