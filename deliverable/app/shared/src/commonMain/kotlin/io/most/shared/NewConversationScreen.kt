package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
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
import androidx.compose.material3.Button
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

private val chatNetworks = setOf("whatsapp", "messenger", "telegram", "gmessages", "signal", "linkedin")

/** The identity a new chat or group on a network goes to: phone JIDs before LIDs, then with a phone. */
private fun bestIdentity(p: PersonSummary, network: String): IdentityInfo? =
    p.identities.filter { it.network == network }
        .minByOrNull { (if (it.nativeId.startsWith("lid-")) 2 else 0) + (if (it.phones.isEmpty()) 1 else 0) }

/**
 * New conversation (views.md): search contacts, groups and messages; start a 1:1 on a chosen network;
 * or create a group from selected contacts. Nothing is started until the user taps the action.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NewConversationScreen(
    api: Api,
    onBack: () -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
) {
    var query by remember { mutableStateOf("") }
    var contacts by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    var groups by remember { mutableStateOf<List<Thread>>(emptyList()) }
    var hits by remember { mutableStateOf<List<SearchHit>>(emptyList()) }
    var caps by remember { mutableStateOf<List<NetworkChatCaps>>(emptyList()) }
    var openContact by remember { mutableStateOf<Long?>(null) }
    var detail by remember { mutableStateOf<PersonDetail?>(null) }
    var groupMode by remember { mutableStateOf(false) }
    val selected = remember { mutableStateListOf<PersonSummary>() }
    var groupNetwork by remember { mutableStateOf<String?>(null) }
    var groupName by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(Unit) { caps = try { api.chatCapabilities() } catch (e: Exception) { e.rethrowCancellation(); emptyList() } }
    LaunchedEffect(query) {
        if (query.isNotBlank()) delay(250)
        contacts = try {
            api.searchPeople(query, limit = 80, contacts = true).filter { p -> !p.isSelf && p.identities.any { it.network in chatNetworks } }
        } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        groups = try {
            api.threads(HubFilter(kinds = listOf("group")), limit = 200)
                .filter { query.isBlank() || it.title.contains(query.trim(), ignoreCase = true) }
        } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        hits = if (query.isBlank()) emptyList() else try { api.search(query).filter { it.kind == "item" } } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    LaunchedEffect(openContact) {
        detail = null
        openContact?.let { id -> detail = try { api.person(id) } catch (e: Exception) { e.rethrowCancellation(); error = e.message; null } }
    }
    fun run(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try { block(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message } finally { busy = false }
        }
    }

    Scaffold(topBar = {
        TopAppBar(
            title = { Text(if (groupMode) "New group" else "New conversation") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = {
                TextButton(onClick = { groupMode = !groupMode; selected.clear(); groupNetwork = null; openContact = null }) {
                    Text(if (groupMode) "Cancel" else "New group")
                }
            },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            OutlinedTextField(
                value = query, onValueChange = { query = it }, singleLine = true,
                placeholder = { Text(if (groupMode) "Search contacts" else "Search contacts, groups and messages") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
            )
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
                if (contacts.isNotEmpty()) item { SectionLabel("Contacts") }
                items(contacts, key = { "p${it.id}" }) { p ->
                    Column {
                        ContactRow(p, api, checked = if (groupMode) selected.any { it.id == p.id } else null, onClick = {
                            if (groupMode) {
                                if (selected.any { it.id == p.id }) selected.removeAll { it.id == p.id } else selected.add(p)
                            } else {
                                openContact = if (openContact == p.id) null else p.id
                            }
                        })
                        val d = detail
                        if (!groupMode && openContact == p.id) {
                            if (d == null) Text("Loading…", modifier = Modifier.padding(start = 68.dp, bottom = 8.dp))
                            else ReachOptions(d, busy,
                                onOpen = { onOpenConversation(it.id, it.title) },
                                onStart = { o -> run { onOpenConversation(api.startChat(o.identityId, o.accountId).id, d.displayName) } },
                                onProfile = { onOpenPerson(d.id) })
                        }
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                }
                if (!groupMode) {
                    if (groups.isNotEmpty()) item { SectionLabel("Groups") }
                    items(groups, key = { "g${it.id}" }) { g ->
                        Row(
                            Modifier.fillMaxWidth().clickable { onOpenConversation(g.conversationId, g.title) }.padding(horizontal = 12.dp, vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Avatar(g.title, g.networks.firstOrNull() ?: "", g.avatar, api, size = 40)
                            Spacer(Modifier.width(12.dp))
                            Text(g.title.ifBlank { "Unnamed group" }, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                        }
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                    if (hits.isNotEmpty()) item { SectionLabel("Messages") }
                    items(hits, key = { "m${it.ref}" }) { hit ->
                        val item = hit.item
                        Column(Modifier.fillMaxWidth().clickable(enabled = item != null) {
                            item?.let { onOpenConversation(it.conversationId, "") }
                        }.padding(12.dp)) {
                            Text(item?.senderName?.ifBlank { null } ?: if (item?.fromMe == true) "You" else "", fontWeight = FontWeight.SemiBold)
                            Text(hit.snippet.ifBlank { hit.text }, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        }
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                }
                if (contacts.isEmpty() && groups.isEmpty() && hits.isEmpty()) {
                    item { Text(if (query.isBlank()) "No contacts yet." else "Nothing found.", modifier = Modifier.padding(16.dp)) }
                }
            }
            if (groupMode) {
                GroupPanel(selected, caps, groupNetwork, groupName, busy,
                    onNetwork = { groupNetwork = it }, onName = { groupName = it },
                    onCreate = { c ->
                        val ids = selected.mapNotNull { bestIdentity(it, c.network)?.id }
                        run {
                            val conv = api.createGroup(c.network, ids, groupName, c.accountId)
                            onOpenConversation(conv.id, groupName.ifBlank { conv.title })
                        }
                    })
            }
        }
    }
}

@Composable
private fun ContactRow(p: PersonSummary, api: Api, checked: Boolean?, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        if (checked != null) Checkbox(checked = checked, onCheckedChange = { onClick() })
        Avatar(p.displayName, "", p.avatar, api, size = 40)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(p.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            NetworkBadges(p.networks.filter { it in chatNetworks })
        }
    }
}

/** The networks one contact can be reached on: Open an existing 1:1, Start chat, or why not. */
@Composable
private fun ReachOptions(d: PersonDetail, busy: Boolean, onOpen: (PersonChannel) -> Unit, onStart: (NewChatOption) -> Unit, onProfile: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(start = 64.dp, end = 12.dp, bottom = 8.dp)) {
        for (c in d.channels) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                NetworkGlyph(c.network, 16)
                Text("  ${networkLabel(c.network)}", modifier = Modifier.weight(1f))
                OutlinedButton(onClick = { onOpen(c) }) { Text("Open") }
            }
        }
        for (o in d.newChats) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                NetworkGlyph(o.network, 16)
                Column(Modifier.weight(1f).padding(start = 8.dp)) {
                    Text(networkLabel(o.network))
                    Text(if (o.available) o.handle else o.reason, style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (o.available) Button(enabled = !busy, onClick = { onStart(o) }) { Text(if (busy) "Starting…" else "Start chat") }
            }
        }
        if (d.channels.isEmpty() && d.newChats.isEmpty()) {
            Text("No chat network for this contact.", style = MaterialTheme.typography.bodySmall)
        }
        TextButton(onClick = onProfile) { Text("View contact") }
    }
}

/** Why a group can't be created on a network yet, or null when it can. */
private fun groupProblem(c: NetworkChatCaps, selected: List<PersonSummary>, name: String): String? {
    if (!c.createGroup) return c.groupReason
    val missing = selected.filter { p -> p.identities.none { it.network == c.network } }
    if (missing.isNotEmpty()) return "Not on ${c.displayName}: " + missing.joinToString(", ") { it.displayName }
    if (selected.size < c.groupMinMembers) {
        return "${c.displayName} groups need at least ${c.groupMinMembers} other ${if (c.groupMinMembers == 1) "person" else "people"}"
    }
    if (c.groupMaxMembers > 0 && selected.size > c.groupMaxMembers) return "${c.displayName} groups allow at most ${c.groupMaxMembers} people"
    if (c.groupNameRequired && name.isBlank()) return "${c.displayName} groups need a name"
    if (c.groupNameMaxLen > 0 && name.length > c.groupNameMaxLen) return "The name is too long for ${c.displayName}"
    return null
}

@Composable
private fun GroupPanel(
    selected: List<PersonSummary>,
    caps: List<NetworkChatCaps>,
    network: String?,
    name: String,
    busy: Boolean,
    onNetwork: (String) -> Unit,
    onName: (String) -> Unit,
    onCreate: (NetworkChatCaps) -> Unit,
) {
    Column(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceVariant).padding(12.dp)) {
        Text(if (selected.isEmpty()) "Select contacts for the group" else selected.joinToString(", ") { it.displayName },
            style = MaterialTheme.typography.bodyMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
        // Networks with a login; a network some contact is missing on explains who, below.
        val offered = caps.filter { c -> c.accountId.isNotBlank() }
        if (offered.isEmpty()) Text("Log in to a chat network to create groups.", style = MaterialTheme.typography.bodySmall)
        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for (c in offered) {
                FilterChip(selected = network == c.network, onClick = { onNetwork(c.network) },
                    leadingIcon = { NetworkGlyph(c.network, 16) }, label = { Text(c.displayName) })
            }
        }
        val chosen = offered.firstOrNull { it.network == network }
        if (chosen != null) {
            OutlinedTextField(value = name, onValueChange = onName, singleLine = true,
                placeholder = { Text(if (chosen.groupNameRequired) "Group name (required)" else "Group name (optional)") },
                modifier = Modifier.fillMaxWidth())
            val problem = groupProblem(chosen, selected, name)
            if (problem != null) Text(problem, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Button(enabled = problem == null && !busy, onClick = { onCreate(chosen) }, modifier = Modifier.padding(top = 6.dp)) {
                Text(if (busy) "Creating…" else "Create group")
            }
        }
    }
}
