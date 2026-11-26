package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.InputChip
import androidx.compose.material3.RadioButton
import androidx.compose.ui.draw.clip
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

/**
 * Whether a network is a chat network a new conversation can go to. Everything but the known mail,
 * code, contacts, calendar and file-import sources counts, so a newly added chat network (Reddit, Discord) needs no change.
 */
private fun isChatNetwork(n: String): Boolean =
    n.isNotEmpty() && n !in setOf("gmail", "outlook", "imap", "email", "github", "gcal", PhoneNetwork, ArrivalsNetwork, TrackingNetwork) &&
        !n.endsWith("contacts") && !n.endsWith("calendar") && !n.endsWith("export")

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
    onBrowsePeople: () -> Unit = {},
    /** Opens the new broadcast composer; null hides the row. */
    onNewBroadcast: (() -> Unit)? = null,
) {
    var query by remember { mutableStateOf("") }
    var contacts by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    var groups by remember { mutableStateOf<List<Thread>>(emptyList()) }
    var hits by remember { mutableStateOf<List<SearchHit>>(emptyList()) }
    var caps by remember { mutableStateOf<List<NetworkChatCaps>>(emptyList()) }
    var openContact by remember { mutableStateOf<Long?>(null) }
    var detail by remember { mutableStateOf<PersonDetail?>(null) }
    var groupMode by remember { mutableStateOf(false) }
    var groupDetails by remember { mutableStateOf(false) } // step 2: network and name
    val selected = remember { mutableStateListOf<PersonSummary>() }
    var groupNetwork by remember { mutableStateOf<String?>(null) }
    var groupName by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(Unit) {
        caps = try { api.chatCapabilities() } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        // Opening New conversation may refresh stale directories (directory.md "Triggers").
        try { api.triggerDirectory("new_conversation") } catch (e: Exception) { e.rethrowCancellation() }
    }
    // Live network results under the contacts (directory.md "People search").
    val (_, live) = rememberPeopleSearch(api, if (groupMode) "" else query, "new_conversation")
    LaunchedEffect(query) {
        if (query.isNotBlank()) delay(250)
        contacts = try {
            api.searchPeople(query, limit = 80, contacts = true).filter { p -> !p.isSelf && p.identities.any { isChatNetwork(it.network) } }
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
        // A contact with no way to write (known only from Google Photos) opens their profile instead
        // of a list with nothing to start (views.md "New conversation").
        val d = detail ?: return@LaunchedEffect
        val emails = try { api.emailAddresses(d.id) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        if (personEntryScreen(d, emails) is Screen.Profile && !d.isSelf) { openContact = null; onOpenPerson(d.id) }
    }
    fun exitGroup() { groupMode = false; groupDetails = false; selected.clear(); groupNetwork = null; groupName = "" }
    PlatformBackHandler(enabled = groupMode) { if (groupDetails) groupDetails = false else exitGroup() }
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
            navigationIcon = {
                IconButton(onClick = { if (groupDetails) groupDetails = false else onBack() }) {
                    Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp))
                }
            },
            actions = {
                if (groupMode) TextButton(onClick = { exitGroup() }) { Text("Cancel") }
            },
        )
    }) { padding ->
        if (groupMode && groupDetails) {
            Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
                SelectedChips(selected) { p -> selected.removeAll { it.id == p.id }; if (selected.isEmpty()) groupDetails = false }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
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
            return@Scaffold
        }
        Column(Modifier.padding(padding).fillMaxSize().imePadding()) {
            if (groupMode) SelectedChips(selected) { p -> selected.removeAll { it.id == p.id } }
            OutlinedTextField(
                value = query, onValueChange = { query = it }, singleLine = true,
                placeholder = { Text(if (groupMode) "Search contacts" else "Search contacts, groups and messages") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
            )
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
                if (!groupMode) {
                    item(key = "new-group") {
                        Row(
                            Modifier.fillMaxWidth().clickable { groupMode = true; openContact = null }.padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Box(Modifier.size(40.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary), contentAlignment = Alignment.Center) {
                                Icon(Glyphs.Group, contentDescription = null, tint = MaterialTheme.colorScheme.onPrimary, modifier = Modifier.size(22.dp))
                            }
                            Spacer(Modifier.width(12.dp))
                            Text("New group", fontWeight = FontWeight.Medium)
                        }
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                    // A broadcast sends one message to many people, each in their own chat (outbound.md "Broadcasts").
                    if (onNewBroadcast != null) item(key = "new-broadcast") {
                        Row(
                            Modifier.fillMaxWidth().clickable(onClick = onNewBroadcast).padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Box(Modifier.size(40.dp).clip(CircleShape).background(MaterialTheme.colorScheme.primary), contentAlignment = Alignment.Center) {
                                Icon(Glyphs.Megaphone, contentDescription = null, tint = MaterialTheme.colorScheme.onPrimary, modifier = Modifier.size(22.dp))
                            }
                            Spacer(Modifier.width(12.dp))
                            Text("New broadcast", fontWeight = FontWeight.Medium)
                        }
                        HorizontalDivider(thickness = 0.5.dp)
                    }
                    item(key = "browse-people") {
                        TextButton(onClick = onBrowsePeople, modifier = Modifier.padding(horizontal = 4.dp)) { Text("Browse all people") }
                    }
                }
                if (contacts.isNotEmpty()) item { SectionLabel("Contacts") }
                items(contacts, key = { "p${it.id}" }) { p ->
                    Column {
                        fun toggle() {
                            if (selected.any { it.id == p.id }) selected.removeAll { it.id == p.id } else selected.add(p)
                            if (!groupMode) { groupMode = true; openContact = null }
                        }
                        NewGroupContactRow(p, api, checked = selected.any { it.id == p.id },
                            onClick = { if (groupMode) toggle() else openContact = if (openContact == p.id) null else p.id },
                            onSelect = { if (selected.none { it.id == p.id }) toggle() else if (groupMode) toggle() })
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
                if (!groupMode && query.isNotBlank()) {
                    liveSections(api, live, emptyList(), onOpenChannel = { id, title -> onOpenConversation(id, title) },
                        onOpenPerson = onOpenPerson, onAddTo = onOpenPerson)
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
                Button(enabled = selected.isNotEmpty(), onClick = { groupDetails = true; groupNetwork = null },
                    modifier = Modifier.fillMaxWidth().padding(12.dp)) {
                    Text(if (selected.isEmpty()) "Select people" else "Next (${selected.size})")
                }
            }
        }
    }
}

/** The selected people of a new group, as removable chips. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SelectedChips(selected: List<PersonSummary>, onRemove: (PersonSummary) -> Unit) {
    if (selected.isEmpty()) return
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        for (p in selected) {
            InputChip(selected = true, onClick = { onRemove(p) }, label = { Text(p.displayName.ifBlank { "Unknown" }, maxLines = 1) },
                trailingIcon = { Icon(Glyphs.Close, contentDescription = "Remove", modifier = Modifier.size(16.dp)) })
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun NewGroupContactRow(p: PersonSummary, api: Api, checked: Boolean, onClick: () -> Unit, onSelect: () -> Unit) {
    Row(Modifier.fillMaxWidth().combinedClickable(onClick = onClick, onLongClick = onSelect).padding(start = 12.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Avatar(p.displayName, "", p.avatar, api, size = 40)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(p.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            NetworkBadges(p.networks.filter { isChatNetwork(it) })
        }
        // Tapping the checkbox switches straight into group selection (views.md "New conversation").
        Checkbox(checked = checked, onCheckedChange = { onSelect() })
    }
}

/** The networks one contact can be reached on: Open an existing 1:1, Start chat, or why not. */
@Composable
private fun ReachOptions(d: PersonDetail, busy: Boolean, onOpen: (PersonChannel) -> Unit, onStart: (NewChatOption) -> Unit, onProfile: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(start = 64.dp, end = 12.dp, bottom = 8.dp)) {
        for (c in d.channels) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                NetworkIcon(c.network, 16)
                Text("  ${networkLabel(c.network)}", modifier = Modifier.weight(1f))
                OutlinedButton(onClick = { onOpen(c) }) { Text("Open") }
            }
        }
        for (o in d.newChats) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
                NetworkIcon(o.network, 16)
                Column(Modifier.weight(1f).padding(start = 8.dp)) {
                    Text(networkWithAccount(LocalAccounts.current, o.network, o.accountId) + if (o.available) " · no conversation yet" else "")
                    Text(if (o.available) o.known.ifBlank { o.handle } else o.reason, style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                if (o.available) Button(enabled = !busy, onClick = { onStart(o) }) { Text(if (busy) "Starting…" else "Start chat") }
            }
        }
        if (d.channels.isEmpty() && d.newChats.isEmpty()) {
            Text(noChatsLine(d.displayName), style = MaterialTheme.typography.bodySmall)
        }
        TextButton(onClick = onProfile) { Text("View contact") }
    }
}


/** Why a network can't hold this group at all, or null: missing people, no login, no support, size. */
private fun groupBlocker(c: NetworkChatCaps, selected: List<PersonSummary>): String? {
    val missing = selected.filter { p -> p.identities.none { it.network == c.network } }
    if (missing.isNotEmpty()) {
        val names = missing.joinToString(", ") { it.displayName.ifBlank { "Someone" } }
        return "$names ${if (missing.size == 1) "isn't" else "aren't"} on ${c.displayName}"
    }
    if (c.accountId.isBlank() || !c.createGroup) return c.groupReason
    if (selected.size < c.groupMinMembers) {
        return "${c.displayName} groups need at least ${c.groupMinMembers} other ${if (c.groupMinMembers == 1) "person" else "people"}"
    }
    if (c.groupMaxMembers > 0 && selected.size > c.groupMaxMembers) return "${c.displayName} groups allow at most ${c.groupMaxMembers} people"
    return null
}

/** What the name still needs on the chosen network, or null. */
private fun nameProblem(c: NetworkChatCaps, name: String): String? = when {
    c.groupNameRequired && name.isBlank() -> "${c.displayName} groups need a name"
    c.groupNameMaxLen > 0 && name.length > c.groupNameMaxLen -> "The name is too long for ${c.displayName}"
    else -> null
}

/** The second step of a new group: the network (only where everyone is reachable) and the name. */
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
    val usable = caps.filter { groupBlocker(it, selected) == null }
    val chosen = usable.firstOrNull { it.network == network } ?: usable.singleOrNull()
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(12.dp)) {
        Text("Create the group on", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary)
        for (c in caps) {
            val blocker = groupBlocker(c, selected)
            Row(
                Modifier.fillMaxWidth().clickable(enabled = blocker == null) { onNetwork(c.network) }.padding(vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RadioButton(selected = chosen?.network == c.network, enabled = blocker == null, onClick = { onNetwork(c.network) })
                NetworkIcon(c.network, 20)
                Column(Modifier.weight(1f).padding(start = 8.dp)) {
                    Text(c.displayName, color = if (blocker == null) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant)
                    if (blocker != null) Text(blocker, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
        if (usable.isEmpty()) {
            Text("No network has everyone you selected.", style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 4.dp))
        }
        if (chosen != null) {
            OutlinedTextField(value = name, onValueChange = onName, singleLine = true,
                placeholder = { Text(if (chosen.groupNameRequired) "Group name (required)" else "Group name (optional)") },
                modifier = Modifier.fillMaxWidth().padding(top = 8.dp))
            val problem = nameProblem(chosen, name)
            if (problem != null) Text(problem, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Button(enabled = problem == null && !busy, onClick = { onCreate(chosen) }, modifier = Modifier.fillMaxWidth().padding(top = 8.dp)) {
                Text(if (busy) "Creating…" else "Create group on ${chosen.displayName}")
            }
        }
    }
}
