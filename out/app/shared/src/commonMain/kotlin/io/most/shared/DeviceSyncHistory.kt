package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private const val DeviceSyncAccountPrefix = "device-sync:"

internal val Conversation.isDeviceSyncHistory: Boolean
    get() = archiveReadOnly && accountId.startsWith(DeviceSyncAccountPrefix)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun DeviceSyncHistory(api: Api, conversation: Conversation, profileId: String?, onBack: () -> Unit) {
    val history = remember(api, conversation.id, conversation.accountId, profileId) {
        DeviceSyncHistoryRead(api, conversation, profileId)
    }
    val active = LocalScreenActive.current
    LaunchedEffect(history, active) { if (active) history.observe() }
    val reveal = rememberTimeReveal()
    Scaffold(topBar = {
        TopAppBar(
            title = { Text(history.title, maxLines = 1, overflow = TextOverflow.Ellipsis) },
            navigationIcon = { if (LocalConversationBackVisible.current) BackIconButton(onBack) },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            if (active && history.busy) ChatHistoryProgress()
            LazyColumn(Modifier.weight(1f).fillMaxWidth(), reverseLayout = true) {
                items(history.rows.asReversed(), key = { it.id }) { row ->
                    RevealRow(reveal, row.ts) {
                        Column(Modifier.padding(horizontal = 12.dp, vertical = 4.dp)) {
                            if (!row.fromMe && conversation.kind == "group" && row.senderName.isNotBlank()) {
                                Text(row.senderName, style = MaterialTheme.typography.labelMedium)
                            }
                            LocalChatTextBubble(if (row.redacted) "Message deleted" else row.summary, row.fromMe)
                        }
                    }
                }
                if (history.rows.isEmpty() && !history.busy && !history.failed) {
                    item { Text("No messages yet.", modifier = Modifier.padding(16.dp)) }
                }
                if (history.hasOlder || history.failed) {
                    item {
                        TextButton(enabled = !history.busy, onClick = {
                            if (history.failed) history.retry() else history.loadOlder()
                        }) { Text(if (history.failed) "Could not load messages. Retry" else "Load older messages") }
                    }
                }
            }
        }
    }
}

internal class DeviceSyncHistoryRead(
    private val api: Api,
    private val conversation: Conversation,
    private val profileId: String?,
) {
    private val refreshes = Channel<Unit>(Channel.CONFLATED)
    private var peerId: String? = null
    private var pages = 1
    var title by mutableStateOf(conversation.title)
        private set
    var rows by mutableStateOf(emptyList<Item>())
        private set
    var hasOlder by mutableStateOf(false)
        private set
    var failed by mutableStateOf(false)
        private set
    var busy by mutableStateOf(true)
        private set

    fun loadOlder() {
        if (busy || !hasOlder) return
        busy = true
        pages++
        retry()
    }

    fun retry() {
        refreshes.trySend(Unit)
    }

    suspend fun observe() = coroutineScope {
        launch(start = CoroutineStart.UNDISPATCHED) {
            api.client.events.collect { event ->
                when (event.type()) {
                    "devicesync.history.changed" -> {
                        val changed = (event["peer_id"] as? JsonPrimitive)?.content
                        if (changed != null && changed == peerId) retry()
                    }
                    "core.ready" -> {
                        peerId = null
                        retry()
                    }
                }
            }
        }
        retry()
        for (refresh in refreshes) {
            busy = true
            try {
                refreshLoadedPages()
                failed = false
            } catch (e: Exception) {
                e.rethrowCancellation()
                rows = emptyList()
                hasOlder = false
                failed = true
            } finally {
                busy = false
            }
        }
    }

    private suspend fun refreshLoadedPages() {
        if (peerId == null) {
            peerId = api.accounts().firstOrNull { it.id == conversation.accountId && it.isPeerOnly }?.peerDeviceId
            check(peerId != null)
        }
        val current = api.conversation(conversation.id, profileId)
        currentCoroutineContext().ensureActive()
        val allowed = current?.takeIf { it.isDeviceSyncHistory && it.accountId == conversation.accountId }
        if (allowed == null) {
            rows = emptyList()
            hasOlder = false
            return
        }

        val newestFirst = mutableListOf<Item>()
        var older = false
        var before: Item? = null
        for (pageIndex in 0 until pages) {
            val page = before?.let { api.olderChannelItems(allowed.id, it, ChannelHistoryPage + 1, profileId) }
                ?: api.client.request<List<Item>>("channel.items", buildJsonObject {
                    put("conversation_id", allowed.id)
                    put("limit", ChannelHistoryPage + 1)
                    profileId?.let { put("profile_id", it) }
                })
            val slice = page.historyPage(ChannelHistoryPage)
            newestFirst.addAll(slice.asReversed())
            older = page.size > ChannelHistoryPage
            before = slice.firstOrNull()
            if (!older) break
        }
        currentCoroutineContext().ensureActive()
        title = allowed.title
        rows = newestFirst.asReversed()
        hasOlder = older
    }
}
