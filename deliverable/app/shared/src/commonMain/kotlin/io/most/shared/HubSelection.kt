package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TriStateCheckbox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch

// Multi-select on the hub (views.md "Multi-select"): the selection state, the bulk actions that fan
// the single-row actions out over the selected rows, and the contextual bar and dialogs.

/** The selected hub rows, by thread id in the order they were selected. Empty means not selecting. */
data class HubSelection(val ids: Set<String> = emptySet()) {
    val active: Boolean get() = ids.isNotEmpty()
    val count: Int get() = ids.size
    operator fun contains(id: String): Boolean = id in ids

    /** Selects or deselects one row; deselecting the last row ends selection. */
    fun toggle(id: String): HubSelection = HubSelection(if (id in ids) ids - id else ids + id)

    /** Selects every row of the currently shown list. */
    fun selectAll(visible: List<String>): HubSelection = HubSelection(ids + visible)

    /** Keeps only the rows still shown, after a filter change or a refresh. */
    fun retain(visible: Collection<String>): HubSelection {
        val keep = visible.toSet()
        return if (ids.all { it in keep }) this else HubSelection(ids.filterTo(LinkedHashSet()) { it in keep })
    }

    /** The selected rows of [rows], in list order. */
    fun selected(rows: List<Thread>): List<Thread> = rows.filter { it.id in ids }

    companion object {
        val None = HubSelection()
    }
}

/** A thread whose every network is email: its menu has no chat actions (views.md "Long-press menu"). */
fun Thread.isEmailOnly(): Boolean = networks.isNotEmpty() && networks.all { it in EmailNetworks }

/** The conversations a row's Mute and Mark read cover: all of the thread's. */
fun Thread.allConversationIds(): List<Long> = conversationIds.ifEmpty { listOf(conversationId) }.filter { it != 0L }

/** The row's own menu offers Mark unread. */
fun Thread.canMarkUnread(): Boolean = !isEmailOnly() && unreadCount == 0 && conversationId != 0L

/** The row's own menu offers Delete chat… (a single chat conversation). */
fun Thread.canDeleteChat(): Boolean = !isEmailOnly() && conversationIds.size <= 1 && conversationId != 0L

/** How many rows an action changed and how many failed, with the first failure's message. */
data class BulkResult(val done: Int = 0, val failed: Int = 0, val error: String? = null)

/** Runs [op] on each of [items], counting failures instead of stopping at the first. */
suspend fun <T> bulkEach(items: List<T>, op: suspend (T) -> Unit): BulkResult {
    var done = 0
    var failed = 0
    var error: String? = null
    for (t in items) {
        try { op(t); done++ } catch (e: Exception) {
            e.rethrowCancellation()
            failed++
            if (error == null) error = e.message
        }
    }
    return BulkResult(done, failed, error)
}

/** "1 conversation", "5 conversations". */
fun conversationsCount(n: Int): String = if (n == 1) "1 conversation" else "$n conversations"

/** The snackbar after a bulk action: "Archived 5 conversations", plus how many failed. */
fun bulkMessage(verb: String, r: BulkResult): String = buildString {
    if (r.done > 0 || r.failed == 0) append("$verb ${conversationsCount(r.done)}")
    if (r.failed > 0) {
        if (isNotEmpty()) append(" · ")
        append("${r.failed} failed")
        r.error?.takeIf { it.isNotBlank() }?.let { append(": $it") }
    }
}

/** A label's check box for the selected rows: every row has it, some do, or none. */
fun labelChecks(rows: List<Thread>, labelIds: List<Long>): Map<Long, ToggleableState> = labelIds.associateWith { id ->
    val n = rows.count { id in it.labels }
    when {
        n == 0 -> ToggleableState.Off
        n == rows.size -> ToggleableState.On
        else -> ToggleableState.Indeterminate
    }
}

/** A row's labels after a bulk Labels…: [checked] added, [cleared] removed, the rest kept. */
fun mergeLabels(current: List<Long>, checked: Set<Long>, cleared: Set<Long>): List<Long> =
    (current.filter { it !in cleared } + checked.filter { it !in current }).distinct()

/** The single-row actions fanned out over the selected rows (views.md "Multi-select"). */
object HubBulk {
    suspend fun markRead(api: Api, rows: List<Thread>) =
        bulkEach(rows.filter { it.unreadCount > 0 }) { t -> t.allConversationIds().forEach { api.markReadNow(it) } }

    suspend fun markUnread(api: Api, rows: List<Thread>) =
        bulkEach(rows.filter { it.canMarkUnread() }) { api.markChatUnread(it.conversationId) }

    suspend fun archive(api: Api, rows: List<Thread>, archived: Boolean) =
        bulkEach(rows) { if (archived) api.archive(it.id) else api.unarchive(it.id) }

    suspend fun mute(api: Api, rows: List<Thread>, muted: Boolean) =
        bulkEach(rows.filter { !it.isEmailOnly() }) { api.muteChats(it.conversationIds.ifEmpty { listOf(it.conversationId) }, muted) }

    /** Undoes a bulk Mute or Unmute: each row's chats back to how they were in [before]. */
    suspend fun restoreMute(api: Api, before: List<Thread>) =
        bulkEach(before.filter { !it.isEmailOnly() }) { api.muteChats(it.conversationIds.ifEmpty { listOf(it.conversationId) }, it.muted) }

    /** Pins (or unpins) the rows not already so, in list order; returns the rows it changed. */
    suspend fun pin(api: Api, rows: List<Thread>, pinned: Boolean): Pair<BulkResult, List<Thread>> {
        val changed = mutableListOf<Thread>()
        val r = bulkEach(rows.filter { it.pinned != pinned }) { t ->
            if (pinned) api.pin(t.id) else api.unpin(t.id)
            changed += t
        }
        return r to changed
    }

    suspend fun setLabels(api: Api, rows: List<Thread>, checked: Set<Long>, cleared: Set<Long>) =
        bulkEach(rows) { t ->
            val next = mergeLabels(t.labels, checked, cleared)
            if (next.toSet() != t.labels.toSet()) api.setThreadLabels(t.id, 0, next)
        }

    suspend fun restoreLabels(api: Api, before: List<Thread>) =
        bulkEach(before) { api.setThreadLabels(it.id, 0, it.labels) }

    /** Snoozes each row until [dueTs], through the same call as a single row's Snooze (views.md). */
    suspend fun snooze(api: Api, rows: List<Thread>, dueTs: Long) =
        bulkEach(rows) { api.snooze(it.id, 0, dueTs) }

    suspend fun clearReminder(api: Api, rows: List<Thread>) =
        bulkEach(rows.filter { it.reminder != null }) { api.clearReminder(it.id) }

    suspend fun assignProfile(api: Api, rows: List<Thread>, profileId: String) =
        bulkEach(rows) { api.assignThread(it.id, profileId) }

    /** Deletes exactly what each row's own Delete chat… would: its single conversation. */
    suspend fun delete(api: Api, rows: List<Thread>) =
        bulkEach(rows.filter { it.canDeleteChat() }) { api.deleteChat(it.conversationId) }
}

/** A bulk action's dialog and the rows it was opened for. */
data class BulkDialog(val kind: Kind, val rows: List<Thread>) {
    enum class Kind { Snooze, Labels, Profile, Delete }
}

/** What the contextual bar can do; HubScreen runs each against the selected rows. */
class BulkBarActions(
    val onExit: () -> Unit,
    val onSelectAll: () -> Unit,
    val onMarkRead: () -> Unit,
    val onMarkUnread: () -> Unit,
    val onArchive: () -> Unit,
    val onMute: (Boolean) -> Unit,
    val onPin: (Boolean) -> Unit,
    val onClearReminder: () -> Unit,
    val onDialog: (BulkDialog.Kind) -> Unit,
)

/** The contextual top bar shown while selecting (views.md "Multi-select"). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SelectionBar(selected: List<Thread>, allSelected: Boolean, hasCustomProfile: Boolean, actions: BulkBarActions) {
    val anyUnread = selected.any { it.unreadCount > 0 }
    val anyMarkUnread = selected.any { it.canMarkUnread() }
    val chats = selected.filter { !it.isEmailOnly() }
    val allMuted = chats.isNotEmpty() && chats.all { it.muted }
    val allPinned = selected.isNotEmpty() && selected.all { it.pinned }
    val canDelete = selected.isNotEmpty() && selected.all { it.canDeleteChat() }
    TopAppBar(
        navigationIcon = {
            IconButton(onClick = actions.onExit) { Icon(Glyphs.Close, contentDescription = "End selection", modifier = Modifier.size(22.dp)) }
        },
        title = { Text("${selected.size} selected") },
        actions = {
            if (!allSelected) IconButton(onClick = actions.onSelectAll) {
                Icon(Glyphs.SelectAll, contentDescription = "Select all", modifier = Modifier.size(22.dp))
            }
            if (anyUnread) IconButton(onClick = actions.onMarkRead) {
                Icon(Glyphs.MarkRead, contentDescription = "Mark read", modifier = Modifier.size(22.dp))
            } else if (anyMarkUnread) IconButton(onClick = actions.onMarkUnread) {
                Icon(Glyphs.MarkUnread, contentDescription = "Mark unread", modifier = Modifier.size(22.dp))
            }
            IconButton(onClick = actions.onArchive) { Icon(Glyphs.Archive, contentDescription = "Archive", modifier = Modifier.size(22.dp)) }
            IconButton(onClick = { actions.onDialog(BulkDialog.Kind.Snooze) }) {
                Icon(Glyphs.Clock, contentDescription = "Snooze", modifier = Modifier.size(22.dp))
            }
            var overflow by remember { mutableStateOf(false) }
            Box {
                IconButton(onClick = { overflow = true }) { Icon(Glyphs.More, contentDescription = "More actions", modifier = Modifier.size(22.dp)) }
                DropdownMenu(expanded = overflow, onDismissRequest = { overflow = false }) {
                    val close = { overflow = false }
                    if (anyUnread && anyMarkUnread) DropdownMenuItem(leadingIcon = menuIcon(Glyphs.MarkUnread), text = { Text("Mark unread") }, onClick = { close(); actions.onMarkUnread() })
                    if (chats.isNotEmpty()) DropdownMenuItem(leadingIcon = menuIcon(if (allMuted) MenuGlyphs.Bell else Glyphs.BellOff), text = { Text(if (allMuted) "Unmute" else "Mute") }, onClick = { close(); actions.onMute(!allMuted) })
                    if (selected.any { it.reminder != null }) DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Undo), text = { Text("Unsnooze") }, onClick = { close(); actions.onClearReminder() })
                    DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Pin), text = { Text(if (allPinned) "Unpin" else "Pin to top") }, onClick = { close(); actions.onPin(!allPinned) })
                    DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Tag), text = { Text("Labels…") }, onClick = { close(); actions.onDialog(BulkDialog.Kind.Labels) })
                    if (hasCustomProfile) DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Layers), text = { Text("Profile…") }, onClick = { close(); actions.onDialog(BulkDialog.Kind.Profile) })
                    if (canDelete) DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Delete), colors = destructiveMenuColors(), 
                        text = { Text("Delete chats…", color = MaterialTheme.colorScheme.error) },
                        onClick = { overflow = false; actions.onDialog(BulkDialog.Kind.Delete) },
                    )
                }
            }
        },
    )
}

/** Labels… for several rows: tri-state check boxes, so labels only some rows have stay untouched. */
@Composable
fun BulkLabelDialog(api: Api, rows: List<Thread>, onSave: (checked: Set<Long>, cleared: Set<Long>) -> Unit, onDismiss: () -> Unit) {
    var all by remember { mutableStateOf<List<Label>?>(null) }
    var states by remember { mutableStateOf<Map<Long, ToggleableState>>(emptyMap()) }
    var creating by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(rows) {
        try {
            val ls = api.labels()
            all = ls
            states = labelChecks(rows, ls.map { it.id })
        } catch (e: Exception) { e.rethrowCancellation(); error = e.message; all = emptyList() }
    }
    if (creating) {
        LabelEditDialog(null, onDismiss = { creating = false }, onSave = { name, color ->
            scope.launch {
                try {
                    val l = api.createLabel(name, color)
                    all = (all ?: emptyList()) + l
                    states = states + (l.id to ToggleableState.On)
                } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                creating = false
            }
        })
        return
    }
    AlertDialog(onDismissRequest = onDismiss,
        title = { Text("Labels for ${conversationsCount(rows.size)}") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                val list = all
                if (list == null) Text("Loading…") else if (list.isEmpty()) Text("No labels yet.")
                for (l in list.orEmpty()) {
                    val st = states[l.id] ?: ToggleableState.Off
                    // Tapping cycles to checked, then unchecked; a half-checked label can't be restored.
                    val next = if (st == ToggleableState.On) ToggleableState.Off else ToggleableState.On
                    Row(Modifier.fillMaxWidth().clickable { states = states + (l.id to next) }, verticalAlignment = Alignment.CenterVertically) {
                        TriStateCheckbox(state = st, onClick = { states = states + (l.id to next) })
                        LabelDot(l.color, 10)
                        Text("  " + l.name)
                    }
                }
                TextButton(onClick = { creating = true }) { Text("New label…") }
            }
        },
        confirmButton = {
            TextButton(onClick = {
                onSave(states.filterValues { it == ToggleableState.On }.keys, states.filterValues { it == ToggleableState.Off }.keys)
            }) { Text("Save") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } })
}

/** Profile… for several rows: assigns them all to one profile, or back to Automatic. */
@Composable
fun BulkProfileDialog(state: ProfileState, count: Int, onPick: (profileId: String) -> Unit, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Profile for ${conversationsCount(count)}") },
        text = {
            Column {
                Row(Modifier.fillMaxWidth().clickable { onPick("") }.padding(vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(ProfileIcons.Everything, contentDescription = null, modifier = Modifier.size(20.dp))
                    Text("  Automatic")
                }
                for (p in state.profiles) {
                    Row(Modifier.fillMaxWidth().clickable { onPick(p.id) }.padding(vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
                        ProfileGlyph(p, 20)
                        Text("  " + p.name)
                    }
                }
            }
        },
        confirmButton = {},
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

/**
 * Delete chats… for several rows. It states the count, and how many go on their network and how many
 * only on this device, as each row's own confirmation would (chat-networks.md "Chat actions").
 */
@Composable
fun BulkDeleteDialog(api: Api, rows: List<Thread>, onConfirm: () -> Unit, onDismiss: () -> Unit) {
    val targets = rows.filter { it.canDeleteChat() }
    val onNetwork by produceState<Int?>(null, targets) {
        value = targets.count { t ->
            try { api.features(t.conversationId).networkDeleteChat } catch (e: Exception) { e.rethrowCancellation(); false }
        }
    }
    val n = targets.size
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(if (n == 1) "Delete 1 chat?" else "Delete $n chats?") },
        text = {
            val net = onNetwork
            if (net == null) Text("Checking the networks…") else Text(buildString {
                val local = n - net
                if (net > 0) append(if (net == n) "All $n are deleted on their network and on this device." else "$net are deleted on their network and on this device.")
                if (local > 0) {
                    if (isNotEmpty()) append(" ")
                    append(if (local == n) "They are removed from this device only and stay on their network." else "$local are removed from this device only and stay on their network.")
                }
                val groups = targets.count { it.conversationKind == "group" }
                if (net > 0 && groups > 0) append(" You may leave ${if (groups == 1) "1 group" else "$groups groups"}.")
                append(" Their history on this device is removed.")
            })
        },
        confirmButton = {
            TextButton(enabled = onNetwork != null, onClick = onConfirm) { Text("Delete $n", color = MaterialTheme.colorScheme.error) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}
