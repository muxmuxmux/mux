package io.most.shared

import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

internal data class SuggestionScope(val profileId: String, val activeProfileId: String, val incognito: Boolean = false)

internal fun ProfileState?.suggestionScope() =
    SuggestionScope(this?.scopeId ?: EverythingProfileId, this?.active ?: GlobalProfileId, IncognitoState.on)

private const val MaxCachedSuggestionCards = 256
private const val SuggestionSnapshotAgeMillis = 20_000L
private const val SuggestionReuseAgeMillis = 1_500L

private data class SuggestionReading<T>(val scope: SuggestionScope, val at: Long, val rows: List<T>) {
    fun forScope(key: SuggestionScope, now: Long, maxAge: Long) =
        rows.takeIf { scope == key && now - at in 0L..maxAge }
}

private data class SuggestionReadState<T>(val generation: Long = 0, val last: SuggestionReading<T>? = null)

private class SuggestionRead<T>(private val now: () -> Long) {
    private val state = MutableStateFlow(SuggestionReadState<T>())
    private val reading = Mutex()

    fun invalidate() = state.update { SuggestionReadState(generation = it.generation + 1) }

    fun peek(scope: SuggestionScope): List<T>? = state.value.last?.forScope(scope, now(), SuggestionSnapshotAgeMillis)

    suspend fun load(scope: SuggestionScope, fetch: suspend () -> List<T>): List<T>? = reading.withLock {
        repeat(2) {
            val before = state.value
            before.last?.forScope(scope, now(), SuggestionReuseAgeMillis)?.let { return@withLock it }
            val rows = fetch()
            val last = if (rows.size <= MaxCachedSuggestionCards) SuggestionReading(scope, now(), rows) else null
            // An older response cannot seed a new screen after a scope or data invalidation.
            if (state.compareAndSet(before, before.copy(last = last))) return@withLock rows
        }
        null
    }
}

/** Up to one recent result per section, scoped to this Core client and the exact active profile. */
internal class SuggestionReads(now: () -> Long = ::nowMillis) {
    private val people = SuggestionRead<ClusterView>(now)
    private val groups = SuggestionRead<GroupSuggestionView>(now)
    val accessRevision = MutableStateFlow(0L)
    val refreshRevision = MutableStateFlow(0L)

    fun invalidate(accessChanged: Boolean = false) {
        people.invalidate()
        groups.invalidate()
        if (accessChanged) accessRevision.update { it + 1 }
    }

    fun onEvent(event: JsonObject) {
        when (event.type()) {
            "profiles.changed", "account.removed", "core.ready", "archive.current.changed", "chat.incognito_changed",
            "conversation.removed", "conversation.deleted" -> invalidate(accessChanged = true)
            "account.changed" -> {
                val account = event["account"] as? JsonObject
                val state = account?.get("state") as? JsonPrimitive
                invalidate(accessChanged = state?.content == "CONTACTS_OFF")
            }
            "people.changed", "person.avatars_changed", "conversation.changed", "discovery.changed", "directory.changed" -> invalidate()
            // Generic hub events can come from item status. Let the page reuse recent reads.
            "hub.changed" -> Unit
            else -> return
        }
        refreshRevision.update { it + 1 }
    }

    fun cachedPeople(scope: SuggestionScope) = people.peek(scope)
    fun cachedGroups(scope: SuggestionScope) = groups.peek(scope)

    suspend fun people(api: Api, scope: SuggestionScope) = people.load(scope) { api.suggestionClusters(scope.profileId) }
    suspend fun groups(api: Api, scope: SuggestionScope) = groups.load(scope) { api.groupSuggestions(scope.profileId) }
}

internal suspend fun Api.observeSuggestionReads() {
    client.events.collect { suggestionReads.onEvent(it) }
}

/**
 * Badge reads supply a scoped snapshot for the page, so opening it can reuse the same cards. It fails
 * when the data kept changing during the reads: that is no count, and never 0.
 */
internal suspend fun Api.suggestionCardCount(scope: SuggestionScope): Int = coroutineScope {
    val people = async { suggestionReads.people(this@suggestionCardCount, scope) }
    val groups = async { suggestionReads.groups(this@suggestionCardCount, scope) }
    val peopleRows = people.await()
    val groupRows = groups.await()
    if (peopleRows == null || groupRows == null) throw CoreError("Suggestions changed while they were read")
    peopleRows.size + groupCards(groupRows).size
}
