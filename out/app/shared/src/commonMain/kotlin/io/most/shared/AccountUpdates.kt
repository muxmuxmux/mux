package io.most.shared

import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.onSubscription
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Subscribe before the initial read, and let newer changes supersede in-flight reads. */
internal suspend fun <T> observeAccountReads(
    events: SharedFlow<JsonObject>,
    eventTypes: Set<String> = AccountListEvents,
    read: suspend () -> T,
    onValue: (T) -> Unit,
    onError: (Exception) -> Unit,
) {
    events.onSubscription { emit(buildJsonObject { put("type", "account.changed") }) }
        .filter { it.type() == "account.changed" || it.type() in eventTypes }
        .collectLatest {
            try {
                val value = read()
                currentCoroutineContext().ensureActive()
                onValue(value)
            } catch (e: Exception) {
                e.rethrowCancellation()
                onError(e)
            }
        }
}
