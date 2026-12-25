package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull

private data class ArchivedTimelinePage(val rows: List<Item> = emptyList(), val hasOlder: Boolean = false)

/** The read-only timeline inside the ordinary conversation route. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ArchivedChannelContent(api: Api, conversation: Conversation, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    val active = LocalScreenActive.current
    val profileId = LocalProfiles.current?.scopeId
    var page by remember(api, conversation.id, profileId) { mutableStateOf(ArchivedTimelinePage()) }
    var loadingLatest by remember(api, conversation.id, profileId) { mutableStateOf(true) }
    var latestFailed by remember(api, conversation.id, profileId) { mutableStateOf(false) }
    var latestRetry by remember(api, conversation.id, profileId) { mutableStateOf(0) }
    var busy by remember(api, conversation.id, profileId) { mutableStateOf(false) }
    var olderFailed by remember(api, conversation.id, profileId) { mutableStateOf(false) }
    LaunchedEffect(api, conversation.id, profileId, active, latestRetry) {
        if (!active) return@LaunchedEffect
        suspend fun refresh() {
            loadingLatest = true
            try {
                val latest = api.items(conversation.id)
                val previous = page
                page = ArchivedTimelinePage(
                    rows = (previous.rows + latest).associateBy { it.id }.values.sortedBy { it.ts },
                    hasOlder = if (previous.rows.isEmpty()) latest.size >= 50 else previous.hasOlder,
                )
                latestFailed = false
            } catch (e: Exception) {
                e.rethrowCancellation()
                latestFailed = true
            } finally {
                loadingLatest = false
            }
        }
        api.client.refreshOnEvents({ it.type() == "archive.current.changed" || it.type() == "core.ready" }) { refresh() }
    }
    Scaffold(topBar = {
        TopAppBar(title = {
            Column {
                Text(conversation.title)
                Text("Imported history", style = MaterialTheme.typography.labelMedium)
            }
        }, navigationIcon = { if (LocalConversationBackVisible.current) BackIconButton(onBack) })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            if (active && loadingLatest) ChatHistoryProgress()
            if (latestFailed && !loadingLatest) {
                TextButton(onClick = { loadingLatest = true; latestRetry++ }) { Text("Could not load history. Retry") }
            }
            val displayedPage = page
            val showEmpty = displayedPage.rows.isEmpty() && !loadingLatest && !busy && !latestFailed
            LazyColumn(Modifier.weight(1f).fillMaxWidth(), reverseLayout = true) {
                items(displayedPage.rows.asReversed(), key = { it.id }) { row -> ArchivedChannelRow(api, row) }
                if (showEmpty) {
                    item { Text("No messages yet.", modifier = Modifier.padding(16.dp)) }
                }
                if (displayedPage.hasOlder) item {
                    TextButton(enabled = !busy && !loadingLatest, onClick = {
                        busy = true
                        olderFailed = false
                        scope.launch {
                            try {
                                // Imported messages often share a time: the first row's ID keeps the page from skipping any.
                                val first = page.rows.firstOrNull()
                                val older = if (first == null) api.items(conversation.id)
                                else api.olderChannelItems(conversation.id, first, limit = 50, profileId = null)
                                page = ArchivedTimelinePage(
                                    rows = (older + page.rows).distinctBy { it.id },
                                    hasOlder = older.size >= 50,
                                )
                            } catch (e: Exception) {
                                e.rethrowCancellation()
                                olderFailed = true
                            } finally {
                                busy = false
                            }
                        }
                    }) { Text(if (olderFailed) "Retry earlier messages" else "Load older messages") }
                }
            }
        }
    }
}

@Composable
private fun ArchivedChannelRow(api: Api, item: Item) {
    val scope = rememberCoroutineScope()
    var notice by remember(item.id) { mutableStateOf("") }
    val attachments = rememberAttachmentActions({ notice = "Could not save the attachment." }, { notice = it })
    val payload = item.payload as? JsonObject
    val participants = (payload?.get("archive_participants") as? JsonArray).orEmpty()
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        val sender = if (item.fromMe) "You" else item.senderName.ifBlank { "Unknown sender" }
        Text("$sender · ${exactTime(item.ts)}", style = MaterialTheme.typography.labelLarge)
        if (item.kind == "email") {
            val headers = listOf("to" to "To", "cc" to "Cc", "bcc" to "Bcc")
            for ((role, label) in headers) {
                if (role == "bcc" && !item.fromMe) continue
                val values = participants.mapNotNull { value ->
                    val participant = value as? JsonObject
                    if ((participant?.get("role") as? JsonPrimitive)?.content == role)
                        (participant?.get("label") as? JsonPrimitive)?.content else null
                }
                if (values.isNotEmpty()) Text("$label · ${values.joinToString(", ")}", style = MaterialTheme.typography.bodySmall)
            }
        }
        if (item.summary.isNotBlank()) SelectionContainer { Text(item.summary) }
        if (item.blobRef.isNotBlank()) TextButton(onClick = {
            scope.launch {
                try {
                    val path = api.mediaPath(item.blobRef)
                    if (path == null) notice = "The saved attachment is unavailable."
                    else attachments.saveToDownloads(path, "application/octet-stream", "mux-attachment-${item.id}")
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    notice = "The saved attachment is unavailable."
                }
            }
        }) { Text("Save attachment") }
        if ((payload?.get("archive_attachment_unavailable") as? JsonPrimitive)?.booleanOrNull == true) {
            Text("Attachment unavailable in backup", style = MaterialTheme.typography.bodySmall)
        }
        if (notice.isNotBlank()) Text(notice, style = MaterialTheme.typography.bodySmall)
        HorizontalDivider()
    }
}
