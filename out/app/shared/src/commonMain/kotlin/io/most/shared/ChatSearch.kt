package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.ui.draw.clip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject

internal class ChatSearch {
    val field = SearchSession()
    val open get() = field.searching
    var network by mutableStateOf<String?>(null)
        private set
    private var pickRevision = 0

    fun pickNetwork(network: String) {
        this.network = nextType(this.network, network)
    }

    fun claimPick(): () -> Boolean {
        val revision = ++pickRevision
        val query = field.query
        val type = field.type
        val source = network
        return { open && pickRevision == revision && field.query == query && field.type == type && network == source }
    }

    fun close() {
        pickRevision++
        network = null
        field.exit()
    }
}

@Composable
internal fun rememberChatSearch(id: Long): ChatSearch {
    val search = remember(id) { ChatSearch() }
    PlatformBackHandler(enabled = search.open, onBack = search::close)
    return search
}

@Composable
internal fun ChatSearchButton(search: ChatSearch) {
    IconButton(onClick = { if (search.open) search.close() else search.field.open() }) {
        Icon(Glyphs.Search, contentDescription = "Search in conversation", modifier = Modifier.size(22.dp))
    }
}

/** Returns true when results occupy the timeline's space. */
@Composable
internal fun ChatSearchPanel(
    api: Api,
    search: ChatSearch,
    hint: String,
    networks: List<String>,
    initialNetworks: List<String> = emptyList(),
    accountIds: List<String> = emptyList(),
    conversationIds: Set<Long>? = null,
    blastId: Long? = null,
    modifier: Modifier,
    fetch: suspend (TimelineQuery) -> List<TimelineEntry>,
    onPick: (TimelineEntry) -> Unit,
): Boolean {
    val focus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(search.field.focusRequests) {
        focus.requestFocus()
        keyboard?.show()
    }
    HubSearchBar(search.field, focus, onExit = search::close, hint = hint)
    SearchFilterRow(searchChips(emptyList()), selected = { search.field.type == it }, onPick = search.field::pick)
    val choices = networks.filter { it.isNotBlank() && (initialNetworks.isEmpty() || it in initialNetworks) }.distinct()
    val network = search.network.takeIf { choices.size > 1 && it in choices }
    if (choices.size > 1) {
        SearchFilterRow(choices.map { it to networkLabel(it) },
            selected = { it == network }, onPick = search::pickNetwork,
            icon = { NetworkIcon(it, 18) })
    }
    if (!search.field.showsResults && network == null) return false

    val query = TimelineQuery(
        networks = network?.let(::listOf) ?: initialNetworks,
        accountIds = accountIds,
        query = search.field.query,
        types = listOfNotNull(search.field.type),
        search = true,
        limit = 100,
    )
    val profile = LocalProfiles.current?.scopeId
    val incognito = IncognitoState.on
    val fetchCurrent by rememberUpdatedState(fetch)
    var results by remember(api, query, profile, incognito, conversationIds, blastId) { mutableStateOf(emptyList<TimelineEntry>()) }
    var loading by remember(api, query, profile, incognito, conversationIds, blastId) { mutableStateOf(true) }
    var error by remember(api, query, profile, incognito, conversationIds, blastId) { mutableStateOf(false) }
    LaunchedEffect(api, query, profile, incognito, conversationIds, blastId) {
        refreshTimelineSearch(api.client.events, conversationIds, blastId, onInvalidate = {
            results = emptyList()
            loading = true
            error = false
        }) { stillCurrent ->
            loading = true
            error = false
            try {
                val hits = fetchCurrent(query).filter { it.item?.redacted != true }
                if (stillCurrent()) results = hits
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (stillCurrent()) error = true
            } finally {
                if (stillCurrent()) loading = false
            }
        }
    }
    TimelineSearchResults(api, isVisualSearchType(query.types.singleOrNull()), results, loading, modifier, error) {
        keyboard?.hide()
        onPick(it)
    }
    return true
}

private enum class TimelineSearchUpdate { Ignore, Refresh, Invalidate }

private fun JsonObject.searchUpdate(conversationIds: Set<Long>?, blastId: Long?): TimelineSearchUpdate {
    val conversation = long("conversation_id") ?: (get("conversation") as? JsonObject)?.long("id")
    val inScope = conversation == null || conversationIds == null || conversation in conversationIds
    return when (type()) {
        "item.added", "conversation.changed" -> if (inScope) TimelineSearchUpdate.Refresh else TimelineSearchUpdate.Ignore
        "item.changed", "conversation.deleted", "conversation.removed" ->
            if (inScope) TimelineSearchUpdate.Invalidate else TimelineSearchUpdate.Ignore
        "blast.changed" -> if (blastId != null && long("id").let { it == null || it == blastId }) TimelineSearchUpdate.Refresh
            else TimelineSearchUpdate.Ignore
        "hub.changed", "calendar.changed" -> TimelineSearchUpdate.Refresh
        "profiles.changed", "people.marks_changed", "account.removed", "archive.current.changed", "core.ready" ->
            TimelineSearchUpdate.Invalidate
        else -> TimelineSearchUpdate.Ignore
    }
}

/** Each settled query gets one reader. Changes during a read queue at most one follow-up. */
internal suspend fun refreshTimelineSearch(
    events: Flow<JsonObject>,
    conversationIds: Set<Long>?,
    blastId: Long?,
    onInvalidate: () -> Unit,
    load: suspend (() -> Boolean) -> Unit,
) = coroutineScope {
    val refresh = Channel<Unit>(Channel.CONFLATED)
    var revision = 0
    launch {
        events.collect { event ->
            when (event.searchUpdate(conversationIds, blastId)) {
                TimelineSearchUpdate.Ignore -> Unit
                TimelineSearchUpdate.Refresh -> refresh.trySend(Unit)
                TimelineSearchUpdate.Invalidate -> {
                    revision++
                    onInvalidate()
                    refresh.trySend(Unit)
                }
            }
        }
    }
    while (true) {
        delay(200)
        refresh.tryReceive()
        val requestedRevision = revision
        load { revision == requestedRevision }
        refresh.receive()
    }
}

@Composable
internal fun searchHighlightModifier(highlighted: Boolean): Modifier =
    if (highlighted) Modifier.clip(RoundedCornerShape(16.dp))
        .background(MaterialTheme.colorScheme.primary.copy(alpha = 0.10f))
    else Modifier
