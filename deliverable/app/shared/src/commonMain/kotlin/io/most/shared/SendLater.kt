package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TimePicker
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberTimePickerState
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
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Send later on the device (outbound.md): schedule from the composer, and the Scheduled screen.

@Serializable
data class ScheduledSend(
    val id: Long,
    val conversationId: Long,
    val text: String = "",
    val replyTo: String = "",
    val dueTs: Long = 0,
    val status: String = "pending",
    val error: String = "",
    val itemId: Long? = null,
    val sentTs: Long? = null,
)

suspend fun Api.scheduleSend(conversationId: Long, text: String, dueTs: Long): ScheduledSend =
    client.request("scheduled.add", buildJsonObject { put("conversation_id", conversationId); put("text", text); put("due_ts", dueTs) })

suspend fun Api.scheduledList(): List<ScheduledSend> = client.request("scheduled.list")

suspend fun Api.scheduleUpdate(id: Long, text: String, dueTs: Long): ScheduledSend =
    client.request("scheduled.update", buildJsonObject { put("id", id); put("text", text); put("due_ts", dueTs) })

suspend fun Api.scheduleCancel(id: Long) {
    client.call("scheduled.cancel", buildJsonObject { put("id", id) })
}

suspend fun Api.scheduleSendNow(id: Long): ScheduledSend =
    client.request("scheduled.send_now", buildJsonObject { put("id", id) })

/** Milliseconds for a picked calendar day (UTC midnight, as DatePicker reports it) at a local time. */
expect fun localDateTimeMillis(utcDayMillis: Long, hour: Int, minute: Int): Long

/** The current time in milliseconds. */
expect fun sendLaterNow(): Long

/**
 * Picks a date and then a time. [onPicked] gets the local time in milliseconds; a time in the past
 * is refused.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SendTimePicker(initialMillis: Long? = null, onDismiss: () -> Unit, onPicked: (Long) -> Unit) {
    var day by remember { mutableStateOf<Long?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val start = initialMillis ?: (sendLaterNow() + 60 * 60 * 1000)
    val dateState = rememberDatePickerState(initialSelectedDateMillis = start)
    val picked = day
    if (picked == null) {
        DatePickerDialog(
            onDismissRequest = onDismiss,
            confirmButton = { TextButton(onClick = { day = dateState.selectedDateMillis ?: start }) { Text("Next") } },
            dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
        ) { DatePicker(dateState) }
    } else {
        val timeState = rememberTimePickerState(initialHour = 9, initialMinute = 0)
        AlertDialog(
            onDismissRequest = onDismiss,
            title = { Text("Send at") },
            text = {
                Column {
                    TimePicker(timeState)
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            confirmButton = {
                TextButton(onClick = {
                    val due = localDateTimeMillis(picked, timeState.hour, timeState.minute)
                    if (due <= sendLaterNow()) error = "Pick a time in the future." else onPicked(due)
                }) { Text("Schedule") }
            },
            dismissButton = { TextButton(onClick = { day = null }) { Text("Back") } },
        )
    }
}

/**
 * The "Send later…" flow for one conversation: picks a time, then schedules [draft] there.
 * [onScheduled] runs once it is queued, so the composer can clear.
 */
@Composable
fun SendLaterFlow(api: Api, conversationId: Long, draft: String, onDone: () -> Unit, onScheduled: (ScheduledSend) -> Unit, onError: (String) -> Unit) {
    val scope = rememberCoroutineScope()
    SendTimePicker(onDismiss = onDone, onPicked = { due ->
        val text = draft.trim()
        onDone()
        scope.launch {
            try {
                onScheduled(api.scheduleSend(conversationId, text, due))
            } catch (e: Exception) {
                e.rethrowCancellation()
                onError(e.message ?: "Could not schedule it")
            }
        }
    })
}

/** A small "Later" button beside a plain Send button. */
@Composable
fun SendLaterButton(api: Api, conversationId: Long, draft: String, onScheduled: () -> Unit, onError: (String) -> Unit) {
    var picking by remember { mutableStateOf(false) }
    TextButton(enabled = draft.isNotBlank(), onClick = { picking = true }) { Text("Later") }
    if (picking) SendLaterFlow(api, conversationId, draft, onDone = { picking = false }, onScheduled = { onScheduled() }, onError = onError)
}

private fun statusLabel(m: ScheduledSend): String = when (m.status) {
    "pending" -> if (m.error.isNotBlank()) "Retrying: ${m.error}" else "Scheduled for " + formatTime(m.dueTs, withTime = true)
    "sending" -> "Sending…"
    "sent" -> "Sent " + formatTime(m.sentTs ?: m.dueTs, withTime = true)
    "sent_late" -> "Sent late, " + formatTime(m.sentTs ?: m.dueTs, withTime = true)
    "cancelled" -> "Cancelled"
    "failed" -> "Not sent: " + m.error
    else -> m.status
}

/** Every scheduled message, with edit, send now and cancel (outbound.md, "Send later"). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun ScheduledScreen(api: Api, onBack: () -> Unit, onOpenConversation: (Long, String) -> Unit) {
    var list by remember { mutableStateOf<List<ScheduledSend>?>(null) }
    var titles by remember { mutableStateOf<Map<Long, String>>(emptyMap()) }
    var error by remember { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf<ScheduledSend?>(null) }
    val scope = rememberCoroutineScope()
    suspend fun load() {
        try {
            val l = api.scheduledList()
            list = l
            titles = l.map { it.conversationId }.distinct().associateWith { id ->
                titles[id] ?: runCatching { api.conversation(id)?.title.orEmpty() }.getOrDefault("")
            }
            error = null
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = e.message
        }
    }
    fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block() } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
            load()
        }
    }
    LaunchedEffect(api) {
        load()
        api.client.events.collect { if (it.type() == "scheduled.changed") load() }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Scheduled") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().padding(horizontal = 12.dp)) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            val l = list
            when {
                l == null -> Text("Loading…")
                l.isEmpty() -> Text(
                    "Nothing scheduled. Use Send later… in a conversation's Send menu to schedule a message.",
                    modifier = Modifier.padding(vertical = 12.dp),
                )
                else -> LazyColumn {
                    items(l, key = { it.id }) { m ->
                        Card(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                            Column(Modifier.padding(12.dp)) {
                                TextButton(onClick = { onOpenConversation(m.conversationId, titles[m.conversationId].orEmpty()) }) {
                                    Text(titles[m.conversationId].orEmpty().ifBlank { "Conversation" }, style = MaterialTheme.typography.titleSmall)
                                }
                                Text(m.text, maxLines = 4)
                                Text(statusLabel(m), style = MaterialTheme.typography.bodySmall,
                                    color = if (m.status == "failed") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                                FlowRow {
                                    if (m.status == "pending") {
                                        TextButton(onClick = { editing = m }) { Text("Edit") }
                                        TextButton(onClick = { act { api.scheduleCancel(m.id) } }) { Text("Cancel") }
                                    }
                                    if (m.status == "pending" || m.status == "failed") {
                                        TextButton(onClick = { act { api.scheduleSendNow(m.id) } }) { Text("Send now") }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    editing?.let { m -> EditScheduled(m, onDismiss = { editing = null }, onSave = { text, due ->
        editing = null
        act { api.scheduleUpdate(m.id, text, due) }
    }) }
}

@Composable
private fun EditScheduled(m: ScheduledSend, onDismiss: () -> Unit, onSave: (String, Long) -> Unit) {
    var text by remember { mutableStateOf(m.text) }
    var due by remember { mutableStateOf(m.dueTs) }
    var picking by remember { mutableStateOf(false) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Edit scheduled message") },
        text = {
            Column {
                OutlinedTextField(text, { text = it }, modifier = Modifier.fillMaxWidth(), maxLines = 6)
                Spacer(Modifier.height(8.dp))
                Row {
                    Text("Send " + formatTime(due, withTime = true), modifier = Modifier.padding(top = 12.dp))
                    OutlinedButton(onClick = { picking = true }, modifier = Modifier.padding(start = 8.dp)) { Text("Change") }
                }
            }
        },
        confirmButton = { TextButton(enabled = text.isNotBlank(), onClick = { onSave(text.trim(), due) }) { Text("Save") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Close") } },
    )
    if (picking) SendTimePicker(initialMillis = due, onDismiss = { picking = false }, onPicked = { due = it; picking = false })
}

/** The "Send later…" entry of a composer's Send menu, and the picker it opens. */
class SendLaterState {
    var conversationId by mutableStateOf<Long?>(null)

    /** Only an existing conversation can be scheduled to; a new chat is started by Send itself. */
    fun entry(draft: String, conversationId: Long?) = ComposerEntry(
        label = "Send later…",
        enabled = draft.isNotBlank() && conversationId != null,
        onClick = { this.conversationId = conversationId },
    )
}

@Composable
fun rememberSendLater(api: Api, draft: String, onScheduled: () -> Unit, onError: (String) -> Unit): SendLaterState {
    val state = remember { SendLaterState() }
    state.conversationId?.let { id ->
        SendLaterFlow(api, id, draft, onDone = { state.conversationId = null }, onScheduled = { onScheduled() }, onError = onError)
    }
    return state
}
