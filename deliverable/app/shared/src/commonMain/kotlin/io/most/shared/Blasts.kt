package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.InputChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Message blasts (outbound.md "Message blasts"): compose once, pick persons or labels, review every
// recipient and channel, confirm, then follow each recipient's status. Nothing is sent before the
// confirmation, and the core throttles what is sent after it.

@Serializable
data class BlastChannel(
    val conversationId: Long,
    val network: String = "",
    val accountId: String = "",
    val kind: String = "",
    val title: String = "",
    val lastActivityTs: Long = 0,
    val lastSentTs: Long = 0,
)

@Serializable
data class BlastPreviewRecipient(
    val threadId: String,
    val kind: String = "person",
    val personId: Long? = null,
    val name: String = "",
    val avatar: String = "",
    val channels: List<BlastChannel> = emptyList(),
    val conversationId: Long = 0,
    val network: String = "",
    val accountId: String = "",
    val text: String = "",
    val eligible: Boolean = false,
    val reason: String = "",
)

@Serializable
data class BlastPreview(
    val recipients: List<BlastPreviewRecipient> = emptyList(),
    val eligible: Int = 0,
    val metaCount: Int = 0,
    val warnings: List<String> = emptyList(),
    val estimatedSeconds: Int = 0,
)

@Serializable
data class BlastRecipient(
    val id: Long,
    val conversationId: Long = 0,
    val network: String = "",
    val name: String = "",
    val text: String = "",
    val status: String = "queued",
    val error: String = "",
    val sentTs: Long = 0,
    val itemStatus: String = "",
    val itemError: String = "",
)

@Serializable
data class Blast(
    val id: Long,
    val bodyTemplate: String = "",
    val createdTs: Long = 0,
    val status: String = "",
    val total: Int = 0,
    val queued: Int = 0,
    val sent: Int = 0,
    val failed: Int = 0,
    val cancelled: Int = 0,
    val recipients: List<BlastRecipient> = emptyList(),
)

suspend fun Api.blastPreview(body: String, personIds: List<Long>, labelIds: List<Long>, threadIds: List<String>, channels: Map<String, Long>): BlastPreview =
    client.request("blast.preview", buildJsonObject {
        put("body", body)
        put("person_ids", JsonArray(personIds.map { JsonPrimitive(it) }))
        put("label_ids", JsonArray(labelIds.map { JsonPrimitive(it) }))
        put("thread_ids", JsonArray(threadIds.map { JsonPrimitive(it) }))
        put("channels", JsonObject(channels.mapValues { JsonPrimitive(it.value) }))
    })

/** Creates the blast. Call only from the review's confirmation dialog (outbound.md). */
suspend fun Api.createConfirmedBlast(body: String, recipients: List<BlastPreviewRecipient>): Blast =
    client.request("blast.create", buildJsonObject {
        put("body", body)
        put("confirmed", true)
        put("recipients", JsonArray(recipients.map {
            buildJsonObject { put("thread_id", it.threadId); put("conversation_id", it.conversationId) }
        }))
    })

suspend fun Api.blasts(): List<Blast> = client.request("blast.list")
suspend fun Api.blast(id: Long): Blast = client.request("blast.get", buildJsonObject { put("blast_id", id) })
suspend fun Api.retryBlast(id: Long): Blast = client.request("blast.retry", buildJsonObject { put("blast_id", id) })
suspend fun Api.stopBlast(id: Long): Blast = client.request("blast.stop", buildJsonObject { put("blast_id", id) })

private fun blastProgress(b: Blast): String = buildString {
    append("${b.sent} of ${b.total} sent")
    if (b.failed > 0) append(" · ${b.failed} failed")
    if (b.queued > 0) append(" · ${b.queued} waiting")
    if (b.cancelled > 0) append(" · ${b.cancelled} stopped")
}

private fun duration(seconds: Int): String = when {
    seconds < 60 -> "under a minute"
    seconds < 3600 -> "about ${(seconds + 59) / 60} minutes"
    else -> "about ${(seconds + 1799) / 3600} hours"
}

/** The Blasts screen: past blasts with their progress, and New blast. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BlastsScreen(api: Api, onBack: () -> Unit, onNew: () -> Unit, onOpen: (Long) -> Unit) {
    var list by remember { mutableStateOf<List<Blast>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val refresh = remember { Channel<Unit>(CONFLATED) }
    LaunchedEffect(api) {
        launch { api.client.events.collect { if (it.type() == "blasts.changed" || it.type() == "item.changed") refresh.trySend(Unit) } }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            try { list = api.blasts(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
            delay(500)
        }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Blasts") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } })
    }, floatingActionButton = {
        FloatingActionButton(onClick = onNew) { Icon(Glyphs.Add, contentDescription = "New blast", modifier = Modifier.size(24.dp)) }
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            val l = list
            when {
                l == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                l.isEmpty() -> Text("No blasts yet. A blast sends one message to many people, each in their own chat, " +
                    "slowly and only after you review it.", modifier = Modifier.padding(16.dp))
                else -> LazyColumn(Modifier.fillMaxSize()) {
                    items(l, key = { it.id }) { b ->
                        Column(Modifier.fillMaxWidth().clickable { onOpen(b.id) }.padding(horizontal = 16.dp, vertical = 12.dp)) {
                            Text(b.bodyTemplate.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.Medium)
                            Text("${friendlyTime(b.createdTs, MinuteClock.now)} · ${blastProgress(b)}", style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                }
            }
        }
    }
}

/**
 * New blast: the text and the recipients (persons and labels), then the review with every
 * recipient's channel and text, and the confirmation that creates it.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NewBlastScreen(api: Api, onBack: () -> Unit, onCreated: (Long) -> Unit) {
    var body by remember { mutableStateOf("") }
    var persons by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    var pickedLabels by remember { mutableStateOf<Set<Long>>(emptySet()) }
    var labels by remember { mutableStateOf<List<Label>>(emptyList()) }
    var query by remember { mutableStateOf("") }
    var hits by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    var preview by remember { mutableStateOf<BlastPreview?>(null) }
    var channels by remember { mutableStateOf<Map<String, Long>>(emptyMap()) }
    var confirming by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(api) { labels = runCatching { api.labels() }.getOrDefault(emptyList()) }
    LaunchedEffect(query) {
        if (query.isBlank()) { hits = emptyList(); return@LaunchedEffect }
        delay(250)
        hits = try { api.searchPeople(query, limit = 10).filter { !it.isSelf } } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }

    suspend fun review() {
        preview = api.blastPreview(body, persons.map { it.id }, pickedLabels.toList(), emptyList(), channels)
    }

    fun act(block: suspend () -> Unit) {
        scope.launch {
            busy = true
            try { block(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message } finally { busy = false }
        }
    }

    val pv = preview
    PlatformBackHandler(enabled = pv != null) { preview = null }
    Scaffold(topBar = {
        TopAppBar(title = { Text(if (pv == null) "New blast" else "Review") },
            navigationIcon = { TextButton(onClick = { if (pv != null) preview = null else onBack() }) { Text("Back") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            if (pv == null) {
                LazyColumn(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 12.dp)) {
                    item {
                        OutlinedTextField(value = body, onValueChange = { body = it }, modifier = Modifier.fillMaxWidth(),
                            label = { Text("Message") }, minLines = 3, maxLines = 8)
                        TextButton(onClick = { body += "{first_name}" }) { Text("Insert {first_name}") }
                        SectionLabel("Recipients")
                        if (labels.isNotEmpty()) {
                            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                for (l in labels) {
                                    FilterChip(selected = l.id in pickedLabels, leadingIcon = { LabelDot(l.color) },
                                        label = { Text("${l.name} (${l.threads})") },
                                        onClick = { pickedLabels = if (l.id in pickedLabels) pickedLabels - l.id else pickedLabels + l.id })
                                }
                            }
                        }
                        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            for (p in persons) {
                                InputChip(selected = true, onClick = { persons = persons - p }, label = { Text(p.displayName.ifBlank { "Unknown" }) },
                                    trailingIcon = { Icon(Glyphs.Close, contentDescription = "Remove", modifier = Modifier.size(14.dp)) })
                            }
                        }
                        OutlinedTextField(value = query, onValueChange = { query = it }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                            placeholder = { Text("Add people") })
                    }
                    items(hits.filter { h -> persons.none { it.id == h.id } }, key = { "hit-${it.id}" }) { p ->
                        PersonRow(p, api, onClick = { persons = persons + p; query = "" })
                    }
                }
                Button(enabled = !busy && body.isNotBlank() && (persons.isNotEmpty() || pickedLabels.isNotEmpty()),
                    onClick = { act { review() } }, modifier = Modifier.fillMaxWidth().padding(12.dp)) { Text("Review") }
            } else {
                val ok = pv.recipients.filter { it.eligible }
                val skipped = pv.recipients.filter { !it.eligible }
                LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
                    item {
                        Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                            Text("${ok.size} messages, each in its own chat. Sending takes ${duration(pv.estimatedSeconds)}: " +
                                "one message every 20 to 60 seconds per network.", style = MaterialTheme.typography.bodyMedium)
                            for (w in pv.warnings) Text(w, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium,
                                modifier = Modifier.padding(top = 6.dp))
                        }
                    }
                    items(ok, key = { "ok-${it.threadId}" }) { r ->
                        ReviewRow(api, r) { conv ->
                            channels = channels + (r.threadId to conv)
                            act { review() }
                        }
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                    if (skipped.isNotEmpty()) {
                        item { SectionLabel("Not sent (${skipped.size})") }
                        items(skipped, key = { "skip-${it.threadId}" }) { r ->
                            Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
                                Text(r.name.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium)
                                Text(r.reason, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
                Button(enabled = !busy && ok.isNotEmpty(), onClick = { confirming = true },
                    modifier = Modifier.fillMaxWidth().padding(12.dp)) { Text("Send to ${ok.size}") }
                if (confirming) {
                    AlertDialog(onDismissRequest = { confirming = false },
                        title = { Text("Send ${ok.size} messages?") },
                        text = { Text("Each recipient listed gets the message in their own chat. This cannot be undone.") },
                        confirmButton = {
                            TextButton(onClick = {
                                confirming = false
                                act { onCreated(api.createConfirmedBlast(body, ok).id) }
                            }) { Text("Send") }
                        },
                        dismissButton = { TextButton(onClick = { confirming = false }) { Text("Cancel") } })
                }
            }
        }
    }
}

/** One reviewed recipient: name, the channel (changeable among their chats) and the resolved text. */
@Composable
private fun ReviewRow(api: Api, r: BlastPreviewRecipient, onChannel: (Long) -> Unit) {
    var menu by remember { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.Top) {
        Avatar(r.name, r.network, r.avatar, api, size = 36)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(r.name.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium)
            Box {
                Row(Modifier.clickable(enabled = r.channels.size > 1) { menu = true }, verticalAlignment = Alignment.CenterVertically) {
                    NetworkIcon(r.network, 13)
                    val ch = r.channels.firstOrNull { it.conversationId == r.conversationId }
                    Text(" " + channelLabel(ch, r.network) + if (r.channels.size > 1) " ▾" else "",
                        style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    for (c in r.channels) {
                        DropdownMenuItem(leadingIcon = { NetworkIcon(c.network, 16) }, text = { Text(channelLabel(c, c.network)) },
                            trailingIcon = { if (c.conversationId == r.conversationId) Text("✓") },
                            onClick = { menu = false; onChannel(c.conversationId) })
                    }
                }
            }
            Text(r.text, style = MaterialTheme.typography.bodyMedium)
        }
    }
}

private fun channelLabel(c: BlastChannel?, network: String): String {
    val base = networkLabel(network)
    if (c == null) return base
    return when {
        c.kind == "email_thread" && c.title.isNotBlank() -> "$base · ${c.title}"
        c.accountId.isNotBlank() && network in EmailNetworks -> "$base · ${c.accountId.substringAfter(':')}"
        else -> base
    }
}

private fun recipientStatus(r: BlastRecipient): Pair<String, Boolean> = when {
    r.status == "sent" && r.itemStatus == "failed" -> "Failed: ${r.itemError.ifBlank { "the network refused it" }}" to true
    r.status == "sent" && (r.itemStatus == "pending" || r.itemStatus == "retrying") -> "Sending" to false
    r.status == "sent" -> "Sent ${friendlyTime(r.sentTs, MinuteClock.now)}" to false
    r.status == "failed" -> "Failed: ${r.error}" to true
    r.status == "sending" -> "Sending" to false
    r.status == "cancelled" -> "Stopped" to false
    else -> "Waiting" to false
}

/** One blast: every recipient's status, Retry failed and Stop. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun BlastScreen(api: Api, blastId: Long, onBack: () -> Unit, onOpenConversation: (Long, String) -> Unit) {
    var blast by remember { mutableStateOf<Blast?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val refresh = remember { Channel<Unit>(CONFLATED) }
    LaunchedEffect(blastId) {
        launch { api.client.events.collect { if (it.type() == "blasts.changed" || it.type() == "item.changed") refresh.trySend(Unit) } }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            try { blast = api.blast(blastId); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
            delay(500)
        }
    }
    fun act(block: suspend () -> Blast) {
        scope.launch { try { blast = block(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    val b = blast
    Scaffold(topBar = {
        TopAppBar(title = { Text("Blast") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            if (b == null) { Text("Loading…", modifier = Modifier.padding(16.dp)); return@Column }
            Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
                Text(b.bodyTemplate)
                Text(blastProgress(b), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 4.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 8.dp)) {
                    if (b.failed > 0) Button(onClick = { act { api.retryBlast(b.id) } }) { Text("Retry failed (${b.failed})") }
                    if (b.queued > 0) OutlinedButton(onClick = { act { api.stopBlast(b.id) } }) { Text("Stop") }
                }
            }
            HorizontalDivider()
            LazyColumn(Modifier.fillMaxSize()) {
                items(b.recipients, key = { it.id }) { r ->
                    val (status, failed) = recipientStatus(r)
                    Row(Modifier.fillMaxWidth().clickable { onOpenConversation(r.conversationId, r.name) }
                        .padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                        NetworkIcon(r.network, 16)
                        Spacer(Modifier.width(10.dp))
                        Column(Modifier.weight(1f)) {
                            Text(r.name.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium)
                            Text(status, style = MaterialTheme.typography.bodySmall,
                                color = if (failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    HorizontalDivider(thickness = 0.5.dp)
                }
            }
        }
    }
}
