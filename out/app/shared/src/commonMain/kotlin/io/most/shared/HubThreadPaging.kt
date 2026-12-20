package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject

internal const val HubChatPageSize = 40

internal class HubThreadPaging {
    var page by mutableStateOf<HubThreadPage?>(null)
    var refreshing by mutableStateOf(false)
    var loading by mutableStateOf(false)
    var failed by mutableStateOf(false)
    var refreshedAt: Long? = null

    fun needsRefresh(revision: Long): Boolean = page == null || failed || refreshedAt != revision
}

internal fun String.isHubThreadUpdate(): Boolean = this in HubEvents || this == "scheduled.changed"

/** Invalidate cached Home rows even while their readers are stopped. No observer reads Core. */
internal class HubThreadUpdates {
    private val current = MutableStateFlow(0L)
    val revisions: StateFlow<Long> get() = current

    fun invalidate() { current.update { it + 1 } }

    suspend fun observe(events: Flow<JsonObject>, foreground: StateFlow<Boolean>) = coroutineScope {
        launch {
            events.collect { event ->
                if (event.type().isHubThreadUpdate()) invalidate()
            }
        }
        foreground.drop(1).collect { visible ->
            if (visible) invalidate()
        }
    }
}

internal fun HubThreadPage.appendPage(older: HubThreadPage): HubThreadPage = HubThreadPage(
    threads = (threads + older.threads).distinctBy { it.id },
    nextCursor = older.nextCursor?.takeUnless { it == nextCursor },
)

internal fun nearHubListEnd(lastVisible: Int?, itemCount: Int) =
    lastVisible != null && itemCount > 0 && lastVisible >= itemCount - 8
