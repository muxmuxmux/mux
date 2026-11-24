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
import androidx.compose.material3.TopAppBar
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
// draft hook, the thread menu, the Snooze sheet and the Archived view.

/** A thread's snooze; [firedTs] is set once it came due. */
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

/** Snoozes the thread until [dueTs]: hidden until then, with a notification at that time. */
suspend fun Api.snooze(threadId: String?, conversationId: Long, dueTs: Long): ThreadState =
    client.request("reminder.set", JsonObject(threadParams(threadId, conversationId) + buildJsonObject {
        put("due_ts", dueTs)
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

// ---- snooze ----

/** What the thread menu's dialog is choosing. */
enum class ThreadDialog { Snooze, Labels }

/**
 * The thread actions shared by hub rows and screen headers: Snooze…, Unsnooze or Clear, Labels…,
 * Archive and Unarchive. [MenuItems] go into a menu; [Dialogs] must stay composed outside it.
 */
class ThreadActions internal constructor(private val api: Api, private val scope: CoroutineScope, private val onChanged: () -> Unit) {
    internal var dialog by mutableStateOf<Pair<String?, Pair<Long, ThreadDialog>>?>(null)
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
        DropdownMenuItem(text = { Text("Snooze…") }, onClick = { dismiss(); dialog = threadId to (conversationId to ThreadDialog.Snooze) })
        if (reminder != null) {
            // Unsnooze while pending; Clear removes the mark once it has come due.
            DropdownMenuItem(text = { Text(if (reminder.firedTs > 0) "Clear" else "Unsnooze") },
                onClick = { dismiss(); act { api.clearReminder(threadId, conversationId) } })
        }
        DropdownMenuItem(text = { Text("Labels…") }, onClick = { dismiss(); dialog = threadId to (conversationId to ThreadDialog.Labels) })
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
        if (mode == ThreadDialog.Labels) {
            LabelPickerDialog(api, threadId, conversationId, onDone = { dialog = null; onChanged() })
            return
        }
        SnoozeSheet(
            onSnooze = { ts ->
                dialog = null
                act { api.snooze(threadId, conversationId, ts) }
            },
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

/** The hub row's snooze mark: "Snoozed" once due, otherwise "Snoozed until <time>". */
fun reminderLabel(r: ReminderInfo?): String? = when {
    r == null -> null
    r.firedTs > 0 -> "Snoozed"
    else -> "Snoozed until ${friendlyTime(r.dueTs, MinuteClock.now)}"
}

// ---- the Archived view ----

/** The threads the user archived, newest first, each with Unarchive (views.md "Archive"). */
@Composable
fun ArchivedScreen(api: Api, onBack: () -> Unit, onOpenThread: (Thread) -> Unit) =
    CuratedListScreen(api, "Archived", "Nothing is archived. Archive a chat from its long-press menu.", onBack, onOpenThread) { profileId ->
        api.threads(HubFilter(archivedOnly = true, profileId = profileId))
    }

/** The chats with a pending snooze, the soonest first, each with Unsnooze (views.md "Reminders and snooze"). */
@Composable
fun SnoozedScreen(api: Api, onBack: () -> Unit, onOpenThread: (Thread) -> Unit) =
    CuratedListScreen(api, "Snoozed", "Nothing is snoozed. Snooze a chat from its long-press menu.", onBack, onOpenThread) { profileId ->
        snoozedThreads(api.threads(HubFilter(includeArchived = true, profileId = profileId)))
    }

/** The number of pending snoozes and of pending scheduled messages, for the rail (views.md "Channel rail"). */
data class RailCounts(val snoozed: Int = 0, val scheduled: Int = 0,
    /** Pending requests, and whether Requests has anything at all (requests.md "In the hub and the rail"). */
    val requests: Int = 0, val requestsShown: Boolean = false)

/** Keeps [RailCounts] current: snoozes on hub changes, scheduled messages on their own changes. */
@Composable
fun rememberRailCounts(api: Api, profileId: String?): androidx.compose.runtime.State<RailCounts> {
    val counts = remember { mutableStateOf(RailCounts()) }
    LaunchedEffect(api, profileId) {
        val refresh = Channel<Unit>(CONFLATED)
        launch { api.client.events.collect { if (it.type() in HubEvents || it.type() == "scheduled.changed" || it.type() in RequestEvents) refresh.trySend(Unit) } }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            val snoozed = runCatching { api.threads(HubFilter(includeArchived = true, profileId = profileId)).count(::snoozePending) }
                .getOrElse { counts.value.snoozed }
            val scheduled = runCatching { api.scheduledList().count { it.status == "pending" } }.getOrElse { counts.value.scheduled }
            val requests = runCatching { api.requests() }.getOrNull()
            counts.value = RailCounts(snoozed, scheduled, requests = requests?.count ?: counts.value.requests,
                requestsShown = requests?.let { it.requests.isNotEmpty() || it.notInContacts.isNotEmpty() } ?: counts.value.requestsShown)
            delay(2000) // at most one count every two seconds while history is syncing
        }
    }
    return counts
}

/** A list of threads from user-curated state, each opening as from the hub and with its long-press menu. */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalFoundationApi::class)
@Composable
private fun CuratedListScreen(api: Api, title: String, emptyText: String, onBack: () -> Unit, onOpenThread: (Thread) -> Unit,
    load: suspend (profileId: String?) -> List<Thread>) {
    var threads by remember { mutableStateOf<List<Thread>?>(null) }
    val refresh = remember { Channel<Unit>(CONFLATED) }
    val actions = rememberThreadActions(api) { refresh.trySend(Unit) }
    // The active profile's threads (views.md "What a profile scopes").
    val profileId = LocalProfiles.current?.scopeId
    LaunchedEffect(api, profileId) {
        launch { api.client.events.collect { if (it.type() in HubEvents) refresh.trySend(Unit) } }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            threads = runCatching { load(profileId) }.getOrElse { threads ?: emptyList() }
            delay(400)
        }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text(title) }, navigationIcon = { BackIconButton(onBack) })
    }) { padding ->
        val list = threads
        Column(Modifier.padding(padding).fillMaxSize()) {
            actions.error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            when {
                list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                list.isEmpty() -> Text(emptyText, modifier = Modifier.padding(16.dp))
                else -> LazyColumn(Modifier.fillMaxSize()) {
                    items(list, key = { it.id }) { t ->
                        var menu by remember { mutableStateOf(false) }
                        Box {
                            Row(Modifier.fillMaxWidth().combinedClickable(onClick = { onOpenThread(t) }, onLongClick = { menu = true })
                                .padding(horizontal = 12.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                                val name = t.title.ifBlank { "Unnamed chat" }
                                avatarBadgeOf(t).let { b -> Avatar(name, b.network, t.avatar, api, channels = b.channels) }
                                Spacer(Modifier.width(12.dp))
                                Column(Modifier.weight(1f)) {
                                    Row {
                                        Text(name, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                                        FriendlyTime(t.lastActivityTs, style = MaterialTheme.typography.labelSmall)
                                    }
                                    Text(reminderLabel(t.reminder) ?: t.preview.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis,
                                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                actions.MenuItems(t.id, 0, archived = t.archived, reminder = t.reminder) { menu = false }
                            }
                        }
                    }
                }
            }
        }
    }
    actions.Dialogs()
}
