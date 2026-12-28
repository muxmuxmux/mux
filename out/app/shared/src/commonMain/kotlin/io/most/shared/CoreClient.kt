package io.most.shared

import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

class CoreError(message: String, val code: String? = null) : Exception(message)

/** The UI's view of the Go core: one JSON call and the event stream (core-api.md). */
interface CoreClient {
    /** Performs one request off the main thread. Throws [CoreError] when the core answers with an error. */
    suspend fun call(method: String, params: JsonObject = JsonObject(emptyMap())): JsonElement

    /** Every event the core pushes, as parsed JSON objects with a "type". */
    val events: SharedFlow<JsonObject>
}

suspend inline fun <reified T> CoreClient.request(method: String, params: JsonObject = JsonObject(emptyMap())): T =
    MostJson.decodeFromJsonElement(call(method, params))

internal suspend inline fun <reified T> CoreClient.requestTimeline(method: String, params: JsonObject): T {
    val result = call(method, params)
    return withContext(Dispatchers.Default) { MostJson.decodeFromJsonElement(result) }
}

/**
 * Runs [refresh] now and again after events that are [changed], until cancelled. It listens before
 * the first run, so a change during a read is not missed, and a burst of changes during one run
 * causes one more. [refresh] handles its own failures.
 */
internal suspend fun CoreClient.refreshOnEvents(changed: (JsonObject) -> Boolean, refresh: suspend () -> Unit): Unit = coroutineScope {
    val again = Channel<Unit>(Channel.CONFLATED)
    launch(start = CoroutineStart.UNDISPATCHED) { events.collect { if (changed(it)) again.trySend(Unit) } }
    refresh()
    for (ignored in again) {
        AppForeground.await() // no core reads while the app is in the background; one refresh on return
        again.tryReceive() // this read also covers a change that arrived during the wait
        refresh()
    }
}

fun JsonObject.type(): String = (this["type"] as? JsonPrimitive)?.content ?: ""

fun JsonObject.long(key: String): Long? = (this[key] as? JsonPrimitive)?.content?.toLongOrNull()

internal fun JsonObject.exchangedPreference(key: String): String? {
    if (type() != "prefs.changed" || long("conversation_id") != 0L ||
        this["origin"] != JsonPrimitive("settings_exchange") || this["key"] != JsonPrimitive(key)
    ) return null
    return (this["value"] as? JsonPrimitive)?.content
}

/** Typed wrappers for the core API methods the UI uses. */
class Api(val client: CoreClient) {
    internal val immediateChatSends = ImmediateChatSends()
    internal val suggestionReads = SuggestionReads()
    internal val recentEmoji by lazy { RecentEmoji(this) }
    /** Who is typing in which conversation; App runs it (views.md "Channel view"). */
    val typingStore = TypingStore()
    internal val hubThreadUpdates = HubThreadUpdates()
    internal val hubUnreadChanges = HubUnreadChanges(hubThreadUpdates::invalidate)

    suspend fun hub(limit: Int = 300): List<Conversation> =
        client.request("hub.list", buildJsonObject { put("limit", limit) })

    suspend fun conversation(id: Long): Conversation? = conversation(id, null)

    suspend fun conversation(id: Long, profileId: String?): Conversation? =
        client.request("conversation.get", buildJsonObject {
            put("conversation_id", id)
            profileId?.let { put("profile_id", it) }
        })

    suspend fun items(conversationId: Long, beforeTs: Long = 0, limit: Int = 50, profileId: String? = null): List<Item> =
        client.requestTimeline("channel.items", buildJsonObject {
            put("conversation_id", conversationId); put("before_ts", beforeTs); put("limit", limit)
            profileId?.let { put("profile_id", it) }
        })

    suspend fun send(conversationId: Long, text: String): Item =
        client.request("channel.send", buildJsonObject { put("conversation_id", conversationId); put("text", text) })

    suspend fun markRead(conversationId: Long) {
        client.call("channel.mark_read", buildJsonObject { put("conversation_id", conversationId) })
    }

    suspend fun accounts(): List<Account> = client.request("accounts.list")

    suspend fun networks(): List<NetworkInfo> = client.request("networks.list")

    suspend fun configureTelegram(apiId: Int, apiHash: String): NetworkInfo =
        client.request("telegram.configure", buildJsonObject { put("api_id", apiId); put("api_hash", apiHash) })

    suspend fun loginStart(network: String, flowId: String, accountId: String = "", profileId: String = ""): LoginStepResponse =
        client.request("login.start", buildJsonObject {
            put("network", network)
            put("flow_id", flowId)
            if (accountId.isNotBlank()) put("account_id", accountId)
            if (profileId.isNotBlank()) put("profile_id", profileId)
        })

    suspend fun loginSubmit(loginId: String, stepId: String, input: Map<String, String>): LoginStepResponse =
        client.request("login.submit", buildJsonObject {
            put("login_id", loginId); put("step_id", stepId)
            put("input", JsonObject(input.mapValues { JsonPrimitive(it.value) }))
        })

    suspend fun loginWait(loginId: String, stepId: String): LoginStepResponse =
        client.request("login.wait", buildJsonObject { put("login_id", loginId); put("step_id", stepId) })

    /** The Back of a wait step marked can_cancel: the step the network goes back to. */
    suspend fun loginCancelStep(loginId: String, stepId: String): LoginStepResponse =
        client.request("login.cancel_step", buildJsonObject { put("login_id", loginId); put("step_id", stepId) })

    suspend fun loginCancel(loginId: String) {
        client.call("login.cancel", buildJsonObject { put("login_id", loginId) })
    }

    /** Full-text search; [profileId] scopes message hits to a profile (views.md "Search and filters"). */
    suspend fun search(query: String, profileId: String? = null): List<SearchHit> =
        client.request("search", buildJsonObject { put("query", query); put("limit", 50); profileId?.let { put("profile_id", it) } })

    /**
     * The local file of a media reference, or null when the core can't give it, such as while the
     * Mac's host doesn't answer. Screens call it straight from their effects, so only a cancellation
     * is thrown.
     */
    suspend fun mediaPath(uri: String): String? = if (uri.startsWith(ArrivalUriPrefix)) {
        // A Quick Share arrival is never copied: its blob ref is the file's content URI (nearby-share.md).
        uri.removePrefix("mxc://most.local/")
    } else try {
        val res = client.call("media.path", buildJsonObject { put("uri", uri) }) as? JsonObject
        (res?.get("path") as? JsonPrimitive)?.content
    } catch (e: Exception) {
        e.rethrowCancellation()
        null
    }
}
