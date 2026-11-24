package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The People directory and each account's contact settings (views.md "People directory",
// "Contact settings").

/** One account's directory: its mode, size, schedule and today's budget use. */
@Serializable
data class DirectoryStatus(
    val accountId: String,
    val network: String = "",
    val name: String = "",
    val mode: String = "",
    val canList: Boolean = false,
    val canSearch: Boolean = false,
    val count: Int = 0,
    val lastFull: Long = 0,
    val nextTs: Long = 0,
    val passOpen: Boolean = false,
    val backoffUntil: Long = 0,
    val directoryToday: Int = 0,
    val directoryBudget: Int = 0,
    val searchesToday: Int = 0,
    val searchBudget: Int = 0,
    val lookupsToday: Int = 0,
    val lastError: String = "",
    val notice: String = "",
)

@Serializable
private data class LiveSwitch(val on: Boolean = true)

suspend fun Api.directoryStatus(): List<DirectoryStatus> = client.request("directory.status")

suspend fun Api.setDirectoryMode(accountId: String, mode: String) {
    client.call("directory.set_mode", buildJsonObject { put("account_id", accountId); put("mode", mode) })
}

suspend fun Api.removeDirectory(accountId: String) {
    client.call("directory.remove", buildJsonObject { put("account_id", accountId) })
}

suspend fun Api.liveSearchOn(): Boolean = client.request<LiveSwitch>("directory.live").on

suspend fun Api.setLiveSearch(on: Boolean) {
    client.call("directory.set_live", buildJsonObject { put("on", on) })
}

/** Imports an export file the user picked: "linkedin_csv" or "facebook_json". */
suspend fun Api.importContacts(kind: String, path: String) {
    client.call("directory.import", buildJsonObject { put("kind", kind); put("path", path) })
}

suspend fun Api.peopleDirectory(
    query: String = "",
    networks: List<String> = emptyList(),
    origins: List<String> = emptyList(),
    everyone: Boolean = false,
    offset: Int = 0,
    limit: Int = 100,
): List<PeopleRow> = client.request("people.directory", buildJsonObject {
    put("query", query); put("everyone", everyone); put("offset", offset); put("limit", limit)
    put("networks", JsonArray(networks.map { JsonPrimitive(it) }))
    put("origins", JsonArray(origins.map { JsonPrimitive(it) }))
})

/** The directory's "how they are known" chips (views.md "People directory"). */
private val originChips = listOf(
    "chat" to "Chats", "card" to "Address book", "connections" to "Friends and connections",
    "workspace" to "Workspace", "email" to "Email", "search" to "Search results",
)

/** Everyone `most` knows across networks, chat or no chat (views.md "People directory"). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PeopleDirectoryScreen(
    api: Api,
    onBack: () -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenChannel: (Long, String) -> Unit,
    onAccounts: () -> Unit,
    onAddTo: (Long) -> Unit,
    onMerged: (Long) -> Unit,
    /** Above the search field: the merge suggestions line (views.md "People directory"). */
    header: @Composable () -> Unit = {},
) {
    var query by remember { mutableStateOf("") }
    var everyone by remember { mutableStateOf(false) }
    val networks = remember { mutableStateListOf<String>() }
    val origins = remember { mutableStateListOf<String>() }
    var rows by remember { mutableStateOf<List<PeopleRow>>(emptyList()) }
    var statuses by remember { mutableStateOf<List<DirectoryStatus>>(emptyList()) }
    var reloadKey by remember { mutableStateOf(0) }
    var endReached by remember { mutableStateOf(false) }
    val selected = remember { mutableStateListOf<Long>() }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val (_, live) = rememberPeopleSearch(api, query, "directory")

    LaunchedEffect(Unit) {
        try { api.triggerDirectory("directory") } catch (e: Exception) { e.rethrowCancellation() }
        api.client.events.collect { evt -> if (evt.isPeopleEvent() || evt.type() == "directory.changed") reloadKey++ }
    }
    LaunchedEffect(query, everyone, networks.toList(), origins.toList(), reloadKey) {
        if (query.isNotBlank()) delay(250)
        try {
            rows = api.peopleDirectory(query, networks.toList(), origins.toList(), everyone || query.isNotBlank(), 0, 100)
            endReached = rows.size < 100
            statuses = api.directoryStatus()
            error = null
        } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
    }
    val listState = rememberLazyListState()
    val nearEnd by remember { derivedStateOf { listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 } }
    LaunchedEffect(nearEnd) {
        if (!endReached && rows.isNotEmpty() && nearEnd >= rows.size - 10) {
            try {
                val more = api.peopleDirectory(query, networks.toList(), origins.toList(), everyone || query.isNotBlank(), rows.size, 100)
                endReached = more.size < 100
                rows = rows + more.filter { m -> rows.none { it.id == m.id } }
            } catch (e: Exception) { e.rethrowCancellation() }
        }
    }

    Scaffold(topBar = {
        TopAppBar(
            title = { Text(if (selected.isEmpty()) "People" else "${selected.size} selected") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = {
                if (selected.size >= 2) TextButton(onClick = {
                    scope.launch {
                        try { onMerged(api.merge(selected.toList()).personId); selected.clear() }
                        catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                    }
                }) { Text("Merge") }
                if (selected.isNotEmpty()) TextButton(onClick = { selected.clear() }) { Text("Cancel") }
            },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            header()
            OutlinedTextField(value = query, onValueChange = { query = it }, singleLine = true,
                placeholder = { Text("Search everyone") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp))
            Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                FilterChip(selected = !everyone, onClick = { everyone = false }, label = { Text("People you talk to") })
                FilterChip(selected = everyone, onClick = { everyone = true }, label = { Text("Everyone") })
                for ((id, label) in originChips) {
                    FilterChip(selected = id in origins, onClick = { if (id in origins) origins.remove(id) else origins.add(id) }, label = { Text(label) })
                }
                for (n in statuses.map { it.network }.distinct()) {
                    FilterChip(selected = n in networks, onClick = { if (n in networks) networks.remove(n) else networks.add(n) },
                        label = { Text(networkLabel(n)) }, leadingIcon = { NetworkIcon(n, 14) })
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = listState) {
                if (query.isBlank()) items(statuses.filter { it.canList || it.count > 0 }, key = { "status-${it.accountId}" }) { s ->
                    Text(directoryLine(s), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.fillMaxWidth().clickable(onClick = onAccounts).padding(horizontal = 12.dp, vertical = 4.dp))
                }
                items(rows, key = { "dir-${it.id}" }) { p ->
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) { PeopleResultRow(api, p, onOpenPerson, onOpenChannel) }
                        Checkbox(checked = p.id in selected, onCheckedChange = { if (it) selected.add(p.id) else selected.remove(p.id) })
                    }
                    HorizontalDivider(thickness = 0.5.dp)
                }
                if (query.isNotBlank()) liveSections(api, live, rows, onOpenChannel, onOpenPerson, onAddTo)
                if (rows.isEmpty()) item {
                    Text(if (everyone || query.isNotBlank()) "Nobody found." else "No one yet. Turn on Everyone to see people you have not talked to.",
                        modifier = Modifier.padding(16.dp))
                }
            }
        }
    }
}

/** "LinkedIn · 1,240 people · updated 3 days ago" (views.md "People directory"). */
fun directoryLine(s: DirectoryStatus): String {
    val parts = mutableListOf(s.name.ifBlank { networkLabel(s.network) }, "${s.count} people")
    when {
        s.mode == "off" -> parts.add("sync off")
        s.passOpen -> parts.add("syncing")
        s.lastFull > 0 -> parts.add("updated " + friendlyTime(s.lastFull, MinuteClock.now))
        !s.canList -> parts.add("search only")
        else -> parts.add("not synced yet")
    }
    return parts.joinToString(" · ")
}

private val modes = listOf("off" to "Off", "on_demand" to "On demand", "weekly" to "Weekly")

/**
 * Settings → Contacts (views.md "Contact settings"): the global "Search networks while typing"
 * switch and one status line per chat account's directory. Each account's mode, imports and Remove
 * synced contacts are on its own settings page ([AccountDirectorySection]).
 */
@Composable
fun ContactDirectoriesCard(api: Api) {
    var statuses by remember { mutableStateOf<List<DirectoryStatus>>(emptyList()) }
    var liveOn by remember { mutableStateOf(true) }
    var error by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableStateOf(0) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(reload) {
        try { statuses = api.directoryStatus(); liveOn = api.liveSearchOn() } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
    }
    LaunchedEffect(Unit) {
        api.client.events.collect { if (it.type() == "directory.changed" || it.type() == "account.changed") reload++ }
    }
    Card(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
        Column(Modifier.padding(12.dp)) {
            Text("Contacts", style = MaterialTheme.typography.titleMedium)
            Text("Each account's own contact list, so you can find and message people you have not chatted with. " +
                "most reads it slowly and stops if a network objects.", style = MaterialTheme.typography.bodySmall)
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(top = 8.dp)) {
                Column(Modifier.weight(1f)) {
                    Text("Search networks while typing")
                    Text("Searches also ask your networks, within their limits.", style = MaterialTheme.typography.bodySmall)
                }
                Switch(checked = liveOn, onCheckedChange = { on ->
                    scope.launch { try { api.setLiveSearch(on); reload++ } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
                })
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
            for (s in statuses) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 6.dp)) {
                    NetworkIcon(s.network, 14)
                    Text("  " + directoryLine(s), style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
}

/**
 * One chat account's contact directory on its settings page: Sync contacts (Off / On demand /
 * Weekly, through the account's contacts-sync setting), its status and budget use, Remove synced
 * contacts, and the LinkedIn and Facebook file imports.
 */
@Composable
fun AccountDirectorySection(api: Api, accountId: String, network: String, mode: String, onMode: (String) -> Unit) {
    var status by remember { mutableStateOf<DirectoryStatus?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var reload by remember { mutableStateOf(0) }
    var importKind by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(reload, mode) {
        status = try { api.directoryStatus().firstOrNull { it.accountId == accountId } } catch (e: Exception) { e.rethrowCancellation(); null }
    }
    LaunchedEffect(Unit) { api.client.events.collect { if (it.type() == "directory.changed") reload++ } }
    fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; reload++ } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    val pick = rememberPicker(onPicked = { _, file ->
        val kind = importKind
        importKind = null
        if (file != null && kind != null) act { api.importContacts(kind, file.path) }
    }, onError = { error = it })
    val s = status
    Column {
        if (s?.canList == true) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                for ((id, label) in modes) FilterChip(selected = mode == id, onClick = { onMode(id) }, label = { Text(label) })
            }
        } else if (network == "linkedin" || network == "messenger") {
            Text("most only searches ${networkLabel(network)} while you type; it never pages through your " +
                if (network == "linkedin") "connections." else "friends.", style = MaterialTheme.typography.bodySmall)
        } else if (s == null) {
            Text("Shown once the account is connected.", style = MaterialTheme.typography.bodySmall)
        }
        if (s != null) {
            Text(statusLine(s), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (s.notice.isNotBlank()) Text(s.notice, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
            if (s.lastError.isNotBlank()) Text(s.lastError, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error, maxLines = 2)
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            TextButton(onClick = { act { api.removeDirectory(accountId) } }) { Text("Remove synced contacts") }
            if (network == "linkedin") OutlinedButton(onClick = { importKind = "linkedin_csv"; pick(PickSource.File) }) { Text("Import connections") }
            if (network == "messenger") OutlinedButton(onClick = { importKind = "facebook_json"; pick(PickSource.File) }) { Text("Import friends") }
        }
        if (network == "linkedin") Text("LinkedIn → Settings → Data privacy → Get a copy of your data → Connections. Pick Connections.csv from the download.",
            style = MaterialTheme.typography.bodySmall)
        if (network == "messenger") Text("Facebook → Settings → Download your information → Friends (JSON). Pick your_friends.json from the download.",
            style = MaterialTheme.typography.bodySmall)
    }
}

private fun statusLine(s: DirectoryStatus): String {
    val parts = mutableListOf<String>()
    if (s.canList) parts.add("${s.count} people")
    if (s.lastFull > 0) parts.add("last synced " + friendlyTime(s.lastFull, MinuteClock.now))
    if (s.backoffUntil > MinuteClock.now) parts.add("paused until " + friendlyTime(s.backoffUntil, MinuteClock.now))
    else if (s.nextTs > MinuteClock.now) parts.add("next step " + friendlyTime(s.nextTs, MinuteClock.now))
    if (s.directoryBudget > 0) parts.add("${s.directoryToday} of ${s.directoryBudget} requests today")
    if (s.searchBudget > 0) parts.add("${s.searchesToday} of ${s.searchBudget} searches today")
    return parts.joinToString(" · ")
}
