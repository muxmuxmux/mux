package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** The pending changes on the contact Edit or Merge groups screen. */
fun editSummary(link: Int, unlink: Int, forGroups: Boolean = false): String = listOfNotNull(
    if (link > 0) "${if (forGroups) "Merge" else "Link"} $link" else null,
    if (unlink > 0) "unlink $unlink".replaceFirstChar { if (link > 0) it else it.uppercaseChar() } else null,
).joinToString(", ")

/** The shared Edit screen layout: pinned linked items, a search field, the rest, and Save with a summary. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun EditLayout(
    title: String,
    pinnedLabel: String,
    query: String,
    onQuery: (String) -> Unit,
    searchHint: String,
    link: Int,
    unlink: Int,
    canSave: Boolean,
    busy: Boolean,
    error: String?,
    onBack: () -> Unit,
    onSave: () -> Unit,
    forGroups: Boolean = false,
    pinned: androidx.compose.foundation.lazy.LazyListScope.() -> Unit,
    others: androidx.compose.foundation.lazy.LazyListScope.() -> Unit,
) {
    var confirm by remember { mutableStateOf(false) }
    val changed = link + unlink > 0
    val action = when {
        forGroups && link > 0 -> "Merge"
        forGroups && unlink > 0 -> "Unlink"
        else -> "Save"
    }
    val summary = editSummary(link, unlink, forGroups)
    Scaffold(topBar = {
        TopAppBar(
            title = { Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis) },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = {
                TextButton(enabled = changed && canSave && !busy, onClick = { confirm = true }) {
                    Text(if (busy) "Saving…" else action)
                }
            },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            if (!canSave) {
                Text("Keep at least one checked.", style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp))
            }
            LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
                item { SectionLabel(pinnedLabel) }
                pinned()
                item {
                    HorizontalDivider()
                    OutlinedTextField(value = query, onValueChange = onQuery, singleLine = true, placeholder = { Text(searchHint) },
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp))
                }
                others()
            }
            if (changed) {
                Button(enabled = canSave && !busy, onClick = { confirm = true }, modifier = Modifier.fillMaxWidth().padding(12.dp)) {
                    Text(summary)
                }
            }
        }
    }
    if (confirm) {
        AlertDialog(
            onDismissRequest = { confirm = false },
            title = {
                Text(when {
                    !forGroups -> "Save changes?"
                    link > 0 -> "Merge groups?"
                    else -> "Unlink conversations?"
                })
            },
            text = {
                Text(if (forGroups) "$summary. This changes how the conversations appear in most." else "$summary.")
            },
            confirmButton = { TextButton(onClick = { confirm = false; onSave() }) { Text(action) } },
            dismissButton = { TextButton(onClick = { confirm = false }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun CheckRow(checked: Boolean, onToggle: () -> Unit, content: @Composable RowScope.() -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onToggle).padding(horizontal = 8.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Checkbox(checked = checked, onCheckedChange = { onToggle() })
        content()
    }
}

/**
 * Edit a contact (views.md "Edit screen"): the person's identities are checked at the top; unchecking
 * splits them off. Checking another person merges them in. Save writes one merge, then one split.
 */
@Composable
fun EditPersonScreen(api: Api, personId: Long, onBack: () -> Unit, onDone: (Long) -> Unit) {
    var person by remember { mutableStateOf<PersonDetail?>(null) }
    var query by remember { mutableStateOf("") }
    var results by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    val unlinked = remember { mutableStateListOf<Int>() } // row indexes
    val added = remember { mutableStateListOf<PersonSummary>() }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(personId) {
        person = try { api.person(personId) } catch (e: Exception) { e.rethrowCancellation(); error = e.message; null }
    }
    LaunchedEffect(query) {
        if (query.isNotBlank()) delay(250)
        results = try {
            api.searchPeople(query, limit = 60, forMerge = true).filter { !it.isSelf && it.id != personId }
        } catch (e: Exception) { e.rethrowCancellation(); error = e.message; emptyList() }
    }
    val p = person
    val rows = p?.let { identityRows(it.identities) } ?: emptyList()
    EditLayout(
        title = "Edit ${p?.displayName?.ifBlank { null } ?: "contact"}",
        pinnedLabel = "In this contact",
        query = query, onQuery = { query = it }, searchHint = "Search contacts to link",
        link = added.size, unlink = unlinked.size,
        canSave = rows.isEmpty() || unlinked.size < rows.size || added.isNotEmpty(),
        busy = busy, error = error, onBack = onBack,
        onSave = {
            busy = true
            scope.launch {
                try {
                    var id = personId
                    if (added.isNotEmpty()) id = api.merge(listOf(personId) + added.map { it.id }).personId
                    val off = unlinked.flatMap { rows[it].identities.map { ii -> ii.id } }
                    if (off.isNotEmpty()) api.split(id, off)
                    onDone(id)
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = e.message
                } finally {
                    busy = false
                }
            }
        },
        pinned = {
            items(rows.size) { i ->
                val row = rows[i]
                CheckRow(i !in unlinked, onToggle = { if (i in unlinked) unlinked.remove(i) else unlinked.add(i) }) {
                    NetworkIcon(row.network, 20)
                    Spacer(Modifier.width(10.dp))
                    Column(Modifier.weight(1f)) {
                        Text(row.name, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(networkLabel(row.network) + " · " + row.handles.joinToString(", "), style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        },
        others = {
            val shown = (added + results.filter { r -> added.none { it.id == r.id } })
            items(shown, key = { "p${it.id}" }) { other ->
                val checked = added.any { it.id == other.id }
                CheckRow(checked, onToggle = { if (checked) added.removeAll { it.id == other.id } else added.add(other) }) {
                    PersonRow(other, api, onClick = { if (checked) added.removeAll { it.id == other.id } else added.add(other) })
                }
            }
        },
    )
}

/**
 * Merge groups (views.md "Edit screen"): the group's conversations are checked at the top;
 * unchecking splits one off. Checking another group thread merges it in.
 */
@Composable
fun EditGroupScreen(api: Api, conversationId: Long, onBack: () -> Unit, onDone: (Long) -> Unit) {
    var group by remember { mutableStateOf<GroupDetail?>(null) }
    var others by remember { mutableStateOf<List<Thread>>(emptyList()) }
    var query by remember { mutableStateOf("") }
    val unlinked = remember { mutableStateListOf<Long>() } // conversation IDs
    val added = remember { mutableStateListOf<Long>() } // group IDs (anchor or conversation)
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(conversationId) {
        try {
            val g = api.group(conversationId)
            group = g
            val mine = g.conversations.map { it.id }.toSet()
            others = api.threads(HubFilter(kinds = listOf("group")), limit = 400)
                .filter { it.conversationKind == "group" && it.conversationIds.none { c -> c in mine } }
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = e.message
        }
    }
    val convs = group?.conversations.orEmpty()
    EditLayout(
        title = "Merge groups",
        pinnedLabel = "In this group",
        query = query, onQuery = { query = it }, searchHint = "Search groups to merge",
        link = added.size, unlink = unlinked.size,
        canSave = convs.isEmpty() || unlinked.size < convs.size || added.isNotEmpty(),
        busy = busy, error = error, onBack = onBack,
        forGroups = true,
        onSave = {
            busy = true
            scope.launch {
                try {
                    val keep = convs.map { it.id }.filter { it !in unlinked }
                    var anchor = keep.firstOrNull() ?: conversationId
                    if (added.isNotEmpty()) anchor = api.mergeGroups(listOf(anchor) + added)
                    for (c in unlinked) api.splitGroup(c)
                    onDone(anchor)
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = e.message
                } finally {
                    busy = false
                }
            }
        },
        pinned = {
            items(convs, key = { "c${it.id}" }) { c ->
                CheckRow(c.id !in unlinked, onToggle = { if (c.id in unlinked) unlinked.remove(c.id) else unlinked.add(c.id) }) {
                    NetworkIcon(c.network, 20)
                    Spacer(Modifier.width(10.dp))
                    Column(Modifier.weight(1f)) {
                        Text(c.title.ifBlank { "Unnamed group" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(networkLabel(c.network), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        },
        others = {
            val shown = others.filter { query.isBlank() || it.title.contains(query.trim(), ignoreCase = true) }
            items(shown, key = { it.id }) { t ->
                val id = t.groupId.takeIf { it != 0L } ?: t.conversationId
                CheckRow(id in added, onToggle = { if (id in added) added.remove(id) else added.add(id) }) {
                    Avatar(t.title, t.networks.firstOrNull() ?: "", t.avatar, api, size = 36)
                    Spacer(Modifier.width(10.dp))
                    Column(Modifier.weight(1f)) {
                        Text(t.title.ifBlank { "Unnamed group" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        NetworkBadges(t.networks)
                    }
                }
            }
        },
    )
}
