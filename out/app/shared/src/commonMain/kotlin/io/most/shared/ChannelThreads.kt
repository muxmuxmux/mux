package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private const val ThreadPageSize = 50
private const val ThreadCountLimit = 100

@Serializable
private data class ChannelThreadPage(
    val parent: Item? = null,
    val replies: List<Item> = emptyList(),
    val more: Boolean = false,
    val canSend: Boolean = false,
    val sendReason: String = "",
)

internal fun Item.canStartChannelThread(features: ChatFeatures): Boolean =
    features.canReplyInThread && kind == "message" && eventType == "m.room.message" && nativeId.isNotBlank() &&
        !archiveReadOnly && !redacted && sendStatus !in setOf("pending", "failed", "uncertain")

private suspend fun Api.channelThreadCounts(conversationId: Long, profileId: String?, itemIds: List<Long>): Map<String, Int> =
    client.request("channel.thread_counts", buildJsonObject {
        put("conversation_id", conversationId)
        profileId?.let { put("profile_id", it) }
        put("item_ids", JsonArray(itemIds.map { JsonPrimitive(it) }))
    })

private suspend fun Api.channelThreadPage(conversationId: Long, profileId: String?, root: String, before: Item? = null): ChannelThreadPage =
    client.request("channel.thread_items", buildJsonObject {
        put("conversation_id", conversationId)
        profileId?.let { put("profile_id", it) }
        put("root_id", root)
        put("limit", ThreadPageSize)
        before?.let {
            put("before_ts", it.ts)
            put("before_id", it.id)
        }
    })

private suspend fun Api.sendChannelThread(conversationId: Long, profileId: String?, root: String, text: String): Item =
    client.request("channel.thread_send", buildJsonObject {
        put("conversation_id", conversationId)
        profileId?.let { put("profile_id", it) }
        put("root_id", root)
        put("text", text)
    })

@Composable
internal fun rememberChannelThreadCounts(api: Api, conversationId: Long, profileId: String?, state: LazyListState,
    enabled: Boolean, revision: () -> Int): Map<String, Int> {
    val currentRevision by rememberUpdatedState(revision)
    val counts by produceState(emptyMap(), api, conversationId, profileId, state, enabled) {
        value = emptyMap()
        if (!enabled) return@produceState
        snapshotFlow {
            val visibleIds = state.layoutInfo.visibleItemsInfo.mapNotNull { it.key as? Long }.take(ThreadCountLimit)
            // A new reply can change a visible parent's count without changing the visible IDs.
            visibleIds to currentRevision()
        }.collectLatest { (ids, _) ->
            if (ids.isEmpty()) {
                value = emptyMap()
                return@collectLatest
            }
            delay(100)
            value = try {
                api.channelThreadCounts(conversationId, profileId, ids)
            } catch (e: Exception) {
                e.rethrowCancellation()
                emptyMap()
            }
        }
    }
    return counts
}

@Composable
internal fun NativeThreadLink(item: Item, replies: Int, modifier: Modifier = Modifier, onOpen: (String) -> Unit) {
    val parent = item.channelThreadRoot
    if (parent.isBlank() && replies == 0) return
    TextButton(
        onClick = { onOpen(parent.ifBlank { item.nativeId }) },
        modifier = modifier.padding(start = if (item.fromMe) 0.dp else 40.dp),
    ) {
        val text = when {
            parent.isNotBlank() -> "View thread"
            replies == 1 -> "View thread · 1 reply"
            else -> "View thread · $replies replies"
        }
        Text(text, style = MaterialTheme.typography.labelMedium)
    }
}

private fun JsonObject.refreshesChannelThread(conversationId: Long): Boolean = when (type()) {
    "item.added", "item.changed", "conversation.deleted", "conversation.removed" -> long("conversation_id") == conversationId
    "account.changed", "profiles.changed", "core.ready" -> true
    else -> false
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ChannelThreadPanel(api: Api, channel: Conversation, root: String, profileId: String?, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    val list = rememberLazyListState()
    val reveal = rememberTimeReveal()
    val requests = remember(api, channel.id, profileId, root) { Channel<Unit>(Channel.CONFLATED) }
    var page by remember(api, channel.id, profileId, root) { mutableStateOf<ChannelThreadPage?>(null) }
    var older by remember(api, channel.id, profileId, root) { mutableStateOf<List<Item>>(emptyList()) }
    var olderMore by remember(api, channel.id, profileId, root) { mutableStateOf(true) }
    var loadingOlder by remember(api, channel.id, profileId, root) { mutableStateOf(false) }
    var historyError by remember(api, channel.id, profileId, root) { mutableStateOf<String?>(null) }
    var olderError by remember(api, channel.id, profileId, root) { mutableStateOf<String?>(null) }
    var sendError by remember(api, channel.id, profileId, root) { mutableStateOf<String?>(null) }
    var sending by remember(api, channel.id, profileId, root) { mutableStateOf(false) }
    var draft by rememberSaveable(channel.id, profileId, root) { mutableStateOf("") }
    val closeNow by rememberUpdatedState(onClose)
    val replies = remember(page, older) {
        (older + page?.replies.orEmpty()).associateBy(Item::id).values.sortedWith(compareBy(Item::ts, Item::id))
    }
    val hasMore = if (older.isEmpty()) page?.more == true else olderMore

    LaunchedEffect(requests) {
        launch {
            api.client.events.collect { event ->
                if (event.refreshesChannelThread(channel.id)) requests.trySend(Unit)
            }
        }
        requests.trySend(Unit)
        requests.receiveAsFlow().collect {
            historyError = null
            try {
                val latest = api.channelThreadPage(channel.id, profileId, root)
                val first = latest.replies.firstOrNull()
                if (older.isNotEmpty() && first != null) {
                    val boundary = compareBy(Item::ts, Item::id)
                    val previous = (older + page?.replies.orEmpty()).associateBy(Item::id).values
                    older = previous.filter { boundary.compare(it, first) < 0 }
                }
                page = latest
            } catch (e: Exception) {
                e.rethrowCancellation()
                page = null
                older = emptyList()
                historyError = e.message ?: "Couldn't load the thread."
            }
            delay(160)
        }
    }

    fun loadEarlier() {
        val before = replies.firstOrNull() ?: return
        if (!hasMore || loadingOlder) return
        scope.launch {
            loadingOlder = true
            olderError = null
            try {
                val previous = api.channelThreadPage(channel.id, profileId, root, before)
                if (page != null) {
                    older = previous.replies + older
                    olderMore = previous.more
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                olderError = e.message ?: "Couldn't load earlier replies."
            } finally {
                loadingOlder = false
            }
        }
    }

    ModalBottomSheet(onDismissRequest = { closeNow() }, sheetMaxWidth = 680.dp) {
        Column(Modifier.fillMaxWidth().fillMaxHeight(.88f)) {
            Text("Thread", modifier = Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.titleLarge)
            Text(channel.title, modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 8.dp),
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1, overflow = TextOverflow.Ellipsis)

            if (page == null && historyError == null) ChatHistoryProgress()
            historyError?.let { reason ->
                Text(reason, Modifier.padding(horizontal = 16.dp), color = MaterialTheme.colorScheme.error)
                TextButton(onClick = { requests.trySend(Unit) }) { Text("Try again") }
            }
            val current = page
            if (current != null) {
                val actions = MessageActions(
                    features = ChatFeatures(), onReply = {}, onEdit = {}, onReact = { _, _ -> }, onDelete = {},
                    onQuoteTap = {}, onSender = null,
                    retry = { item -> api.retryChatSend(item, profileId); requests.trySend(Unit) },
                )
                ChatMessageTimeline(list, reveal, Modifier.weight(1f).fillMaxWidth()) {
                    items(replies.asReversed(), key = Item::id) { item ->
                        MessageRow(api, item, channel.kind != "dm", reveal, actions, network = channel.network)
                    }
                    if (hasMore) item(key = "thread-earlier") {
                        if (loadingOlder) ChatHistoryProgress()
                        olderError?.let { Text(it, Modifier.padding(horizontal = 12.dp), color = MaterialTheme.colorScheme.error) }
                        TextButton(onClick = ::loadEarlier, enabled = !loadingOlder) { Text("Load earlier replies") }
                    }
                    item(key = "thread-parent") {
                        val parent = current.parent
                        if (parent != null) {
                            MessageRow(api, parent, channel.kind != "dm", reveal, actions, network = channel.network)
                        } else {
                            Text("Original message unavailable on this device", Modifier.padding(12.dp),
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
                sendError?.let { Text(it, Modifier.padding(horizontal = 16.dp), color = MaterialTheme.colorScheme.error) }
                if (current.canSend) {
                    ReplyComposer(channels = emptyList(), newChats = emptyList(), selected = null, sending = sending,
                        onPick = {}, draft = draft, onDraft = { draft = it }, allowMentions = false,
                        messageExpiryAvailable = false, onSend = {
                            if (!sending && draft.isNotBlank()) {
                                val text = draft
                                sending = true
                                sendError = null
                                scope.launch {
                                    try {
                                        api.sendChannelThread(channel.id, profileId, root, text)
                                        if (draft == text) draft = ""
                                        requests.trySend(Unit)
                                        list.scrollToItem(0)
                                    } catch (e: Exception) {
                                        e.rethrowCancellation()
                                        sendError = e.message ?: "Couldn't send the thread reply."
                                    } finally {
                                        sending = false
                                    }
                                }
                            }
                        })
                } else if (current.sendReason.isNotBlank()) {
                    Text(current.sendReason, Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}
