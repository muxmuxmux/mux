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
    private var refreshPreview by mutableStateOf<HubThreadPage?>(null)
    val visibleRows: List<Thread>? get() = (refreshPreview ?: page)?.threads
    val visiblePins: List<Thread>? get() = (refreshPreview ?: page)?.pins
    var refreshing by mutableStateOf(false)
    var loading by mutableStateOf(false)
    var failed by mutableStateOf(false)
    var refreshedAt: Long? = null

    fun needsRefresh(revision: Long): Boolean = page == null || failed || refreshedAt != revision

    suspend fun refresh(load: suspend (String?) -> HubThreadPage): HubThreadPage {
        val previous = page
        val head = load(null)
        if (previous == null || head.nextCursor == null || head.threads.size >= previous.threads.size) {
            page = head
            return head
        }
        val checked = head.threads.toMutableList()
        val checkedIds = checked.mapTo(HashSet()) { it.id }
        refreshPreview = head.copy(threads = head.threads + previous.threads.filterNot { it.id in checkedIds })
        try {
            var nextCursor: String? = head.nextCursor
            while (checked.size < previous.threads.size) {
                val cursor = nextCursor ?: break
                val older = load(cursor)
                if (older.threads.isEmpty()) break
                val before = checked.size
                older.threads.filterTo(checked) { checkedIds.add(it.id) }
                nextCursor = older.nextCursor?.takeUnless { it == cursor }
                if (checked.size == before) break
            }
            return head.copy(threads = checked, nextCursor = nextCursor).also { page = it }
        } finally {
            refreshPreview = null
        }
    }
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
    pins = pins,
)

internal fun nearHubListEnd(lastVisible: Int?, itemCount: Int) =
    lastVisible != null && itemCount > 0 && lastVisible >= itemCount - 8
