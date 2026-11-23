package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TimePicker
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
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
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// User-curated thread state (views.md "Drafts", "Archive", "Reminders and snooze"): the composer
// draft hook, the thread menu, the reminder and snooze pickers and the Archived view.

/** A thread's reminder or snooze; [firedTs] is set once it came due. */
@Serializable
data class ReminderInfo(val dueTs: Long = 0, val notify: Boolean = false, val archive: Boolean = false, val createdTs: Long = 0, val firedTs: Long = 0)

@Serializable
data class ThreadState(val threadId: String = "", val archived: Boolean = false, val reminder: ReminderInfo? = null, val labels: List<Long> = emptyList())

@Serializable
private data class DraftText(val text: String = "")

/** Names a thread, or the thread of a conversation. */
private fun threadParams(threadId: String?, conversationId: Long): JsonObject = buildJsonObject {
    if (!threadId.isNullOrEmpty()) put("thread_id", threadId) else put("conversation_id", conversationId)
}

suspend fun Api.draft(threadId: String?, conversationId: Long = 0): String =
    client.request<DraftText>("draft.get", threadParams(threadId, conversationId)).text

suspend fun Api.setDraft(threadId: String?, conversationId: Long, text: String) {
    client.call("draft.set", JsonObject(threadParams(threadId, conversationId) + ("text" to kotlinx.serialization.json.JsonPrimitive(text))))
}

suspend fun Api.threadState(threadId: String?, conversationId: Long = 0): ThreadState =
    client.request("thread.state", threadParams(threadId, conversationId))

suspend fun Api.archive(threadId: String?, conversationId: Long = 0): ThreadState =
    client.request("thread.archive", threadParams(threadId, conversationId))

suspend fun Api.unarchive(threadId: String?, conversationId: Long = 0): ThreadState =
    client.request("thread.unarchive", threadParams(threadId, conversationId))

/** A reminder ([notify]) or a snooze (hides the thread) at [dueTs]. */
suspend fun Api.setReminder(threadId: String?, conversationId: Long, dueTs: Long, notify: Boolean, archive: Boolean): ThreadState =
    client.request("reminder.set", JsonObject(threadParams(threadId, conversationId) + buildJsonObject {
        put("due_ts", dueTs); put("notify", notify); put("archive", archive)
    }))

suspend fun Api.clearReminder(threadId: String?, conversationId: Long = 0): ThreadState =
    client.request("reminder.clear", threadParams(threadId, conversationId))

// ---- drafts ----

/** Draft writes outlive the screen, so text typed just before leaving is still saved. */
private val draftScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

/** A composer's text that the core keeps as a draft (views.md "Drafts"). */
class DraftState internal constructor(private val save: (String) -> Unit) : MutableState<String> {
    internal val local = mutableStateOf("")
    internal var touched = false
    override var value: String
        get() = local.value
        set(v) {
            if (v == local.value) return
            touched = true
            local.value = v
            save(v)
        }

    override fun component1(): String = value
    override fun component2(): (String) -> Unit = { value = it }
}

/**
 * The composer text of a thread ([threadId]: the person view, a merged group) or a conversation
 * (the channel view), restored from its draft and saved as it changes. Setting it to "" (after a
 * send) deletes the draft.
 */
@Composable
fun rememberDraft(api: Api, threadId: String? = null, conversationId: Long = 0): DraftState {
    val state = remember(api, threadId, conversationId) {
        val lock = Mutex() // fair, so writes reach the core in typing order
        DraftState { text ->
            draftScope.launch(start = CoroutineStart.UNDISPATCHED) {
                lock.withLock { runCatching { api.setDraft(threadId, conversationId, text) } }
            }
        }
    }
    LaunchedEffect(state) {
        val saved = runCatching { api.draft(threadId, conversationId) }.getOrDefault("")
        if (!state.touched) state.local.value = saved
    }
    return state
}

// ---- reminders and snooze ----

/** What the thread menu's dialog is choosing. */
enum class ReminderMode { Remind, Snooze, Labels }

/** The preset times (views.md): later today (3 h, not after 21:00), tomorrow 9:00, next Monday 9:00. */
fun reminderPresets(now: Long = nowMillis()): List<Pair<String, Long>> {
    val out = mutableListOf<Pair<String, Long>>()
    if (localHourOf(now) < 21) out += "Later today" to now + 3 * 3600_000L
    out += "Tomorrow" to localTimeOf(now, 1, 9, 0)
    out += "Next week" to localTimeOf(now, 8 - localDayOfWeek(now), 9, 0)
    return out
}

/**
 * Remind me… or Snooze…: the presets, Custom…, and for a reminder the "Archive until then" option,
 * for a snooze "Until a new message".
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ReminderDialog(
    mode: ReminderMode,
    onPick: (dueTs: Long, archive: Boolean) -> Unit,
    onUntilMessage: () -> Unit,
    onDismiss: () -> Unit,
) {
    var archive by remember { mutableStateOf(false) }
    var custom by remember { mutableStateOf(0) } // 0 = presets, 1 = date, 2 = time
    val dateState = rememberDatePickerState(initialSelectedDateMillis = nowMillis())
    val timeState = rememberTimePickerState(initialHour = 9, initialMinute = 0)
    when (custom) {
        1 -> DatePickerDialog(onDismissRequest = { custom = 0 },
            confirmButton = { TextButton(enabled = dateState.selectedDateMillis != null, onClick = { custom = 2 }) { Text("Next") } },
            dismissButton = { TextButton(onClick = { custom = 0 }) { Text("Cancel") } }) { DatePicker(dateState) }
        2 -> AlertDialog(onDismissRequest = { custom = 0 },
            title = { Text("Time") },
            text = { TimePicker(timeState) },
            confirmButton = {
                TextButton(onClick = {
                    val date = dateState.selectedDateMillis ?: return@TextButton
                    onPick(localDateTime(date, timeState.hour, timeState.minute), archive)
                }) { Text("Set") }
            },
            dismissButton = { TextButton(onClick = { custom = 1 }) { Text("Back") } })
        else -> AlertDialog(onDismissRequest = onDismiss,
            title = { Text(if (mode == ReminderMode.Remind) "Remind me" else "Snooze until") },
            text = {
                Column {
                    for ((label, ts) in reminderPresets()) {
                        Row(Modifier.fillMaxWidth().combinedClick { onPick(ts, archive) }.padding(vertical = 10.dp)) {
                            Text(label, modifier = Modifier.weight(1f))
                            Text(friendlyTime(ts, MinuteClock.now), style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    Row(Modifier.fillMaxWidth().combinedClick { custom = 1 }.padding(vertical = 10.dp)) { Text("Custom…") }
                    if (mode == ReminderMode.Snooze) {
                        Row(Modifier.fillMaxWidth().combinedClick(onUntilMessage).padding(vertical = 10.dp)) { Text("Until a new message") }
                    } else {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(checked = archive, onCheckedChange = { archive = it })
                            Text("Archive until then")
                        }
                    }
                }
            },
            confirmButton = {},
            dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } })
    }
}

@OptIn(ExperimentalFoundationApi::class)
private fun Modifier.combinedClick(onClick: () -> Unit): Modifier = combinedClickable(onClick = onClick)

/**
 * The thread actions shared by hub rows and screen headers: Remind me…, Snooze…, Clear reminder,
 * Archive and Unarchive. [MenuItems] go into a menu; [Dialogs] must stay composed outside it.
 */
class ThreadActions internal constructor(private val api: Api, private val scope: CoroutineScope, private val onChanged: () -> Unit) {
    internal var dialog by mutableStateOf<Pair<String?, Pair<Long, ReminderMode>>?>(null)
    var error by mutableStateOf<String?>(null)
        internal set

    internal fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block(); error = null; onChanged() } catch (e: Exception) { error = e.message }
        }
    }

    /** Menu entries for a thread ([threadId]) or the thread of [conversationId]. */
    @Composable
    fun MenuItems(threadId: String?, conversationId: Long, archived: Boolean, reminder: ReminderInfo?, dismiss: () -> Unit) {
        DropdownMenuItem(text = { Text("Remind me…") }, onClick = { dismiss(); dialog = threadId to (conversationId to ReminderMode.Remind) })
        DropdownMenuItem(text = { Text("Snooze…") }, onClick = { dismiss(); dialog = threadId to (conversationId to ReminderMode.Snooze) })
        if (reminder != null) {
            DropdownMenuItem(text = { Text("Clear reminder") }, onClick = { dismiss(); act { api.clearReminder(threadId, conversationId) } })
        }
        DropdownMenuItem(text = { Text("Labels…") }, onClick = { dismiss(); dialog = threadId to (conversationId to ReminderMode.Labels) })
        if (archived) {
            DropdownMenuItem(text = { Text("Unarchive") }, onClick = { dismiss(); act { api.unarchive(threadId, conversationId) } })
        } else {
            DropdownMenuItem(text = { Text("Archive") }, onClick = { dismiss(); act { api.archive(threadId, conversationId) } })
        }
    }

    @Composable
    fun Dialogs() {
        val d = dialog ?: return
        val (threadId, rest) = d
        val (conversationId, mode) = rest
        if (mode == ReminderMode.Labels) {
            LabelPickerDialog(api, threadId, conversationId, onDone = { dialog = null; onChanged() })
            return
        }
        ReminderDialog(mode,
            onPick = { ts, archive ->
                dialog = null
                act { api.setReminder(threadId, conversationId, ts, notify = mode == ReminderMode.Remind, archive = archive) }
            },
            onUntilMessage = { dialog = null; act { api.archive(threadId, conversationId) } },
            onDismiss = { dialog = null })
    }
}

@Composable
fun rememberThreadActions(api: Api, onChanged: () -> Unit = {}): ThreadActions {
    val scope = rememberCoroutineScope()
    return remember(api) { ThreadActions(api, scope, onChanged) }
}

/** The "…" menu in a screen header: the thread actions for a thread or a conversation's thread. */
@Composable
fun ThreadMenuButton(api: Api, threadId: String? = null, conversationId: Long = 0, extra: @Composable ((dismiss: () -> Unit) -> Unit)? = null) {
    var state by remember { mutableStateOf<ThreadState?>(null) }
    var open by remember { mutableStateOf(false) }
    val reload = remember { Channel<Unit>(CONFLATED) }
    val actions = rememberThreadActions(api) { reload.trySend(Unit) }
    LaunchedEffect(threadId, conversationId) {
        launch { api.client.events.collect { if (it.isPeopleEvent()) reload.trySend(Unit) } }
        reload.trySend(Unit)
        reload.receiveAsFlow().collect {
            state = runCatching { api.threadState(threadId, conversationId) }.getOrNull()
            delay(200)
        }
    }
    Box {
        IconButton(onClick = { open = true }) { Icon(Glyphs.More, contentDescription = "Chat actions", modifier = Modifier.size(22.dp)) }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            val s = state
            actions.MenuItems(s?.threadId ?: threadId, conversationId, s?.archived == true, s?.reminder) { open = false }
            extra?.invoke { open = false }
        }
    }
    actions.Dialogs()
}

/** The hub row's reminder mark: "Reminder" once due, otherwise when it is set for. */
fun reminderLabel(r: ReminderInfo?): String? = when {
    r == null -> null
    r.firedTs > 0 -> "Reminder"
    r.notify -> "Reminder ${friendlyTime(r.dueTs, MinuteClock.now)}"
    else -> "Snoozed until ${friendlyTime(r.dueTs, MinuteClock.now)}"
}

// ---- the Archived view ----

/** The threads the user archived, newest first, each with Unarchive (views.md "Archive"). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalFoundationApi::class)
@Composable
fun ArchivedScreen(api: Api, onBack: () -> Unit, onOpenThread: (Thread) -> Unit) {
    var threads by remember { mutableStateOf<List<Thread>?>(null) }
    val refresh = remember { Channel<Unit>(CONFLATED) }
    val actions = rememberThreadActions(api) { refresh.trySend(Unit) }
    // The active profile's archived threads (views.md "What a profile scopes").
    val profileId = LocalProfiles.current?.scopeId
    LaunchedEffect(api, profileId) {
        launch { api.client.events.collect { if (it.type() in HubEvents) refresh.trySend(Unit) } }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            threads = runCatching { api.threads(HubFilter(archivedOnly = true, profileId = profileId)) }.getOrElse { threads ?: emptyList() }
            delay(400)
        }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Archived") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } })
    }) { padding ->
        val list = threads
        Column(Modifier.padding(padding).fillMaxSize()) {
            actions.error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            when {
                list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                list.isEmpty() -> Text("Nothing is archived. Archive a chat from its long-press menu.", modifier = Modifier.padding(16.dp))
                else -> LazyColumn(Modifier.fillMaxSize()) {
                    items(list, key = { it.id }) { t ->
                        var menu by remember { mutableStateOf(false) }
                        Box {
                            Row(Modifier.fillMaxWidth().combinedClickable(onClick = { onOpenThread(t) }, onLongClick = { menu = true })
                                .padding(horizontal = 12.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                                val title = t.title.ifBlank { "Unnamed chat" }
                                Avatar(title, t.previewNetwork.ifBlank { t.networks.firstOrNull() ?: "" }, t.avatar, api)
                                Spacer(Modifier.width(12.dp))
                                Column(Modifier.weight(1f)) {
                                    Row {
                                        Text(title, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                                        FriendlyTime(t.lastActivityTs, style = MaterialTheme.typography.labelSmall)
                                    }
                                    Text(reminderLabel(t.reminder) ?: t.preview.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis,
                                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                actions.MenuItems(t.id, 0, archived = true, reminder = t.reminder) { menu = false }
                            }
                        }
                        ListDivider()
                    }
                }
            }
        }
    }
    actions.Dialogs()
}
