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
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TimePicker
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
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Send later on the device (outbound.md): schedule from the composer, and manage the queue in the hub.

/**
 * Send later's starting time at [now] in [zone] (views.md "Composer"): the next 9:00, today when it
 * is before 8:00 and otherwise tomorrow, so it is never in the past. Weekends are no different.
 */
fun defaultSendLaterTime(now: Long, zone: String): Long {
    val p = zoneParts(now, zone)
    return zoneMillis(if (p.hour < 8) p.epochDay else p.epochDay + 1, 9, 0, zone)
}

/**
 * Send later's presets at [now] in [zone], resolved like the Snooze sheet's: In 1 hour (to the
 * minute), This evening (18:00, before 17:00 only), Tomorrow 9:00 and Monday 9:00 (the next Monday).
 */
fun sendLaterPresets(now: Long, zone: String): List<SnoozePreset> {
    val p = zoneParts(now, zone)
    val minute = now - now.mod(60_000L)
    return buildList {
        add(SnoozePreset("In 1 hour", minute + 3_600_000L))
        if (p.hour < 17) add(SnoozePreset("This evening", zoneMillis(p.epochDay, 18, 0, zone)))
        add(SnoozePreset("Tomorrow 9:00", zoneMillis(p.epochDay + 1, 9, 0, zone)))
        add(SnoozePreset("Monday 9:00", zoneMillis(p.epochDay + 8 - p.weekday, 9, 0, zone)))
    }
}

/** Why a picked send time is refused, or null when it is in the future. */
fun sendTimeError(due: Long, now: Long): String? = if (due <= now) "Pick a time in the future." else null

/**
 * The text send-later mode schedules (outbound.md "Send later"): with translate mode on, only a
 * ready translation, never the original; otherwise the trimmed draft. Null when there is nothing to
 * schedule yet.
 */
fun textToSchedule(draft: String, translating: Boolean, preview: TranslatePreview?): String? =
    if (translating) (preview as? TranslatePreview.Ready)?.text?.takeIf { it.isNotBlank() }
    else draft.trim().ifEmpty { null }

/** What the Send button does with the composer's modes on, and the badges its icon carries (views.md "Composer"). */
data class SendIconState(val translate: Boolean, val later: Boolean) {
    /** The translate badge ("文A") at the icon's top corner. */
    val translateBadge: Boolean get() = translate
    /** The clock badge at the icon's bottom corner. */
    val clockBadge: Boolean get() = later
    val description: String get() = when {
        translate && later -> "Schedule translation"
        later -> "Schedule"
        translate -> "Send translation"
        else -> "Send"
    }
}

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
    /** The draft a translated message was translated from; blank when not translated. */
    val original: String = "",
)

suspend fun Api.scheduleSend(conversationId: Long, text: String, dueTs: Long, original: String = ""): ScheduledSend =
    client.request("scheduled.add", buildJsonObject {
        put("conversation_id", conversationId); put("text", text); put("due_ts", dueTs)
        if (original.isNotBlank()) put("original", original)
    })

suspend fun Api.scheduledList(profileId: String?): List<ScheduledSend> =
    client.request("scheduled.list", buildJsonObject { profileId?.let { put("profile_id", it) } })

/** The pending and sending messages of [conversationIds], soonest first (views.md "Pending scheduled messages"). */
suspend fun Api.scheduledList(conversationIds: Collection<Long>): List<ScheduledSend> =
    if (conversationIds.isEmpty()) emptyList() else client.request("scheduled.list", buildJsonObject {
        put("conversation_ids", kotlinx.serialization.json.JsonArray(conversationIds.map { kotlinx.serialization.json.JsonPrimitive(it) }))
    })

suspend fun Api.scheduleUpdate(id: Long, text: String, dueTs: Long): ScheduledSend =
    client.request("scheduled.update", buildJsonObject { put("id", id); put("text", text); put("due_ts", dueTs) })

suspend fun Api.scheduleCancel(id: Long) {
    client.call("scheduled.cancel", buildJsonObject { put("id", id) })
}

suspend fun Api.scheduleSendNow(id: Long): ScheduledSend =
    client.request("scheduled.send_now", buildJsonObject { put("id", id) })

/**
 * Picks a date and then a time. [onPicked] gets the local time in milliseconds; a time in the past
 * is refused.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SendTimePicker(initialMillis: Long? = null, onDismiss: () -> Unit, onPicked: (Long) -> Unit) {
    var day by remember { mutableStateOf<Long?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val start = initialMillis ?: (nowMillis() + 60 * 60 * 1000)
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
                    val due = localDateTime(picked, timeState.hour, timeState.minute)
                    if (due <= nowMillis()) error = "Pick a time in the future." else onPicked(due)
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
    "pending" -> if (m.error.isNotBlank()) "Retrying: ${m.error}" else "Scheduled " + friendlyTime(m.dueTs, MinuteClock.now)
    "sending" -> "Sending…"
    "sent" -> "Sent " + friendlyTime(m.sentTs ?: m.dueTs, MinuteClock.now)
    "sent_late" -> "Sent late, " + friendlyTime(m.sentTs ?: m.dueTs, MinuteClock.now)
    "cancelled" -> "Cancelled"
    "failed" -> "Not sent: " + m.error
    else -> m.status
}

/** Scheduled outgoing messages in the hub (outbound.md, "Send later"). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ScheduledList(api: Api, profileId: String?, onOpenConversation: (Conversation) -> Unit) {
    var list by remember { mutableStateOf<List<ScheduledSend>?>(null) }
    var conversations by remember { mutableStateOf<Map<Long, Conversation>>(emptyMap()) }
    var loadError by remember { mutableStateOf<String?>(null) }
    var actionError by remember { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf<ScheduledSend?>(null) }
    val scope = rememberCoroutineScope()
    val refresh = remember { Channel<Unit>(Channel.CONFLATED) }
    fun act(block: suspend () -> Unit) {
        scope.launch {
            actionError = null
            try { block() } catch (e: Exception) {
                e.rethrowCancellation()
                actionError = e.message
            }
            refresh.trySend(Unit)
        }
    }
    LaunchedEffect(api, profileId) {
        launch {
            api.client.events.collect {
                if (it.type() in RequestEvents || it.type() == "scheduled.changed" || it.type() == "people.changed") {
                    refresh.trySend(Unit)
                }
            }
        }
        refresh.trySend(Unit)
        for (ignored in refresh) {
            try {
                val rows = api.scheduledList(profileId)
                conversations = rows.map { it.conversationId }.distinct().mapNotNull { id ->
                    val conversation = try { api.conversation(id, profileId) } catch (e: Exception) {
                        e.rethrowCancellation()
                        conversations[id]
                    }
                    conversation?.let { id to it }
                }.toMap()
                list = rows
                loadError = null
            } catch (e: Exception) {
                e.rethrowCancellation()
                loadError = e.message ?: "Could not load scheduled messages"
            }
        }
    }
    LazyColumn(Modifier.fillMaxSize().padding(horizontal = 12.dp)) {
        (actionError ?: loadError)?.let { error ->
            item { Text(error, color = MaterialTheme.colorScheme.error) }
        }
        val rows = list
        when {
            rows == null -> {
                if (loadError == null) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
            }
            rows.isEmpty() -> item {
                Text(
                    "Nothing scheduled. Use Send later… in a conversation's Send menu to schedule a message.",
                    modifier = Modifier.padding(vertical = 12.dp),
                )
            }
            else -> items(rows, key = { it.id }) { m ->
                val conversation = conversations[m.conversationId] ?: Conversation(m.conversationId)
                Card(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                    Column(Modifier.padding(12.dp)) {
                        TextButton(onClick = { onOpenConversation(conversation) }) {
                            Text(conversation.title.ifBlank { "Conversation" }, style = MaterialTheme.typography.titleSmall)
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
                    Text("Send " + friendlyTime(due, MinuteClock.now), modifier = Modifier.padding(top = 12.dp))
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
        icon = Glyphs.Clock,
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
