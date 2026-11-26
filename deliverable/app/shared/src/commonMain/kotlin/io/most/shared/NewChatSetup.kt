package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer

internal const val NoEmailAccount = "No connected email sending account in this profile."

@Composable
internal fun TypedEmailSetup(api: Api, address: String, profileId: String, onBack: () -> Unit) {
    var target by remember(api, address, profileId) { mutableStateOf<EmailAddressOption?>(null) }
    var error by remember(api, address, profileId) { mutableStateOf<String?>(null) }
    LaunchedEffect(api, address, profileId) {
        try {
            target = api.emailComposeOptions(address, profileId)
            error = when (target?.canCompose) {
                null -> "Enter one valid email address."
                false -> NoEmailAccount
                true -> null
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = "Couldn’t load email accounts."
        }
    }

    PlatformBackHandler(enabled = true, onBack = onBack)
    NewChatFrame("New email", onBack) {
        error?.let { PickerReason(it, error = true) }
        if (target == null && error == null) PickerReason("Loading email accounts…")
    }
    target?.takeIf { it.canCompose }?.let {
        EmailComposeDialog(
            api = api, reply = null, onDismiss = onBack, initialTo = it.address,
            accounts = it.accounts, initialAccountId = it.defaultAccountId, profileId = profileId,
        )
    }
}

@Composable
internal fun ConversationSetup(
    api: Api,
    pick: ChatPick,
    onBack: () -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
) {
    var detail by remember(pick.id) { mutableStateOf<PersonDetail?>(null) }
    var error by remember(pick.id) { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(api, pick.id) {
        try {
            detail = api.person(pick.id)
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = e.message ?: "Couldn’t load conversation choices."
        }
    }

    PlatformBackHandler(enabled = true) { if (!busy) onBack() }
    NewChatFrame(pick.title, onBack = { if (!busy) onBack() }) {
        error?.let { PickerReason(it, error = true) }
        val person = detail
        if (person == null) {
            if (error == null) PickerReason("Loading…")
            return@NewChatFrame
        }
        LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
            items(person.channels, key = { "chat:${it.id}" }) { channel ->
                NetworkChoice(
                    channel.network, networkWithAccount(LocalAccounts.current, channel.network, channel.accountId),
                    description = channel.title.takeIf { it.isNotBlank() && it != person.displayName },
                    enabled = !busy, action = "Open",
                    onClick = { onOpenConversation(channel.id, channel.title.ifBlank { pick.title }) },
                )
            }
            items(person.newChats, key = { "new:${it.accountId}:${it.network}:${it.identityId}" }) { option ->
                NetworkChoice(
                    option.network, networkWithAccount(LocalAccounts.current, option.network, option.accountId),
                    description = if (option.available) option.known.ifBlank { option.handle }.ifBlank { "No conversation yet" } else option.reason,
                    enabled = option.available && !busy, action = if (option.available) "Start chat" else null,
                    onClick = {
                        if (!busy) {
                            busy = true
                            scope.launch {
                                try {
                                    val conversation = api.startChat(option.identityId, option.accountId)
                                    onOpenConversation(conversation.id, conversation.title.ifBlank { pick.title })
                                } catch (e: Exception) {
                                    e.rethrowCancellation()
                                    error = e.message ?: "Couldn’t start the conversation."
                                } finally {
                                    busy = false
                                }
                            }
                        }
                    },
                )
            }
            if (person.channels.isEmpty() && person.newChats.none { it.available }) {
                item {
                    TextButton(onClick = { onOpenPerson(pick.id) }, enabled = !busy, modifier = Modifier.padding(horizontal = 6.dp)) {
                        Text("View contact")
                    }
                }
            }
        }
    }
}

@Composable
internal fun GroupSetup(
    api: Api,
    picks: List<ChatPick>,
    name: String,
    onName: (String) -> Unit,
    onBack: () -> Unit,
    onOpen: (Long, String) -> Unit,
    onSwitchToBlast: () -> Unit,
) {
    var options by remember(picks) { mutableStateOf<NewGroupOptions?>(null) }
    var error by remember(picks) { mutableStateOf<String?>(null) }
    var preference by rememberSaveable { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(api, picks) {
        try {
            options = api.newGroupOptions(picks)
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = e.message ?: "Couldn’t load group choices."
        }
    }

    val candidateKey: (NewGroupCandidate) -> String = { "${it.network}:${it.accountId}" }
    val available = options?.candidates.orEmpty().filter { it.available }
    val unavailable = options?.candidates.orEmpty().filterNot { it.available }
    val chosen = available.find { candidateKey(it) == preference } ?: available.singleOrNull()
    val nameSuggestion = suggestedChatName(picks, NewChatMode.Group, chosen?.groupNameMaxLen ?: 0)
    val effectiveName = name.trim().ifBlank { nameSuggestion }
    val invalidName = chosen != null && chosen.groupNameAllowed && chosen.groupNameMaxLen > 0 &&
        effectiveName.encodeToByteArray().size > chosen.groupNameMaxLen
    val canCreate = !busy && chosen != null && (options?.unresolvedMembers ?: 0) == 0 && !invalidName

    PlatformBackHandler(enabled = true) { if (!busy) onBack() }
    NewChatFrame(
        title = "New group",
        onBack = { if (!busy) onBack() },
        action = if (busy) "Creating…" else "Create group",
        actionEnabled = canCreate,
        onAction = {
            val route = chosen
            if (canCreate && route != null) {
                busy = true
                scope.launch {
                    try {
                        val result = api.createSelectedGroup(route, effectiveName, picks)
                        onOpen(result.id, result.title.ifBlank { if (route.groupNameAllowed) effectiveName else "Group" })
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        error = e.message ?: "Couldn’t create the group."
                    } finally {
                        busy = false
                    }
                }
            }
        },
    ) {
        NewChatName(name, onName, nameSuggestion, enabled = !busy && chosen?.groupNameAllowed != false)
        if (chosen?.groupNameAllowed == false) PickerReason("This network names the group after it’s created.")
        if (invalidName) PickerReason("This name is too long for the selected network.", error = true)
        error?.let { PickerReason(it, error = true) }
        options?.reason?.takeIf { it.isNotBlank() }?.let { PickerReason(it) }
        if ((options?.unresolvedMembers ?: 0) > 0 && options?.reason.isNullOrBlank()) {
            PickerReason("${options?.unresolvedMembers} group members couldn’t be resolved. Change the selection before creating the group.")
        }
        LazyColumn(
            Modifier.weight(1f).fillMaxWidth().selectableGroup(),
            contentPadding = PaddingValues(bottom = 76.dp),
        ) {
            if (options == null && error == null) {
                item { PickerReason("Checking group networks…") }
            } else {
                items(available, key = { "available:${candidateKey(it)}" }) { route ->
                    NetworkChoice(
                        route.network, networkWithAccount(LocalAccounts.current, route.network, route.accountId),
                        enabled = !busy, selected = route == chosen, onClick = { preference = candidateKey(route) },
                    )
                }
                item(key = "switch-to-blast") {
                    Row(
                        Modifier.fillMaxWidth().clickable(enabled = !busy, onClick = onSwitchToBlast).padding(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Icon(Glyphs.Megaphone, contentDescription = null, modifier = Modifier.size(22.dp), tint = MaterialTheme.colorScheme.primary)
                        Text("Create a Blast", fontWeight = FontWeight.Medium, modifier = Modifier.padding(start = 12.dp))
                    }
                    HorizontalDivider(thickness = 0.5.dp)
                }
                items(unavailable, key = { "unavailable:${candidateKey(it)}" }) { route ->
                    NetworkChoice(
                        route.network, networkWithAccount(LocalAccounts.current, route.network, route.accountId),
                        description = route.reason.ifBlank { "Unavailable for this group" },
                        enabled = false, selected = false, onClick = {},
                    )
                }
            }
        }
    }
}

@Composable
internal fun BlastSetup(
    api: Api,
    picks: List<ChatPick>,
    name: String,
    onName: (String) -> Unit,
    onBack: () -> Unit,
    onSaved: (Long) -> Unit,
) {
    var candidates by remember(picks) { mutableStateOf<BlastCandidates?>(null) }
    var overrideRoutes by rememberSaveable(stateSaver = jsonSaver(MapSerializer(String.serializer(), Long.serializer()))) {
        mutableStateOf(emptyMap<String, Long>())
    }
    var preferred by rememberSaveable { mutableStateOf<String?>(null) }
    var showPeople by rememberSaveable { mutableStateOf(false) }
    var expanded by rememberSaveable { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var busy by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(api, picks) {
        try {
            candidates = api.blastCandidates(picks)
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = e.message ?: "Couldn’t load the Blast routes."
        }
    }

    val recipients = candidates?.recipients.orEmpty()
    val people = recipients.filter { it.kind == "person" }
    val groups = recipients.filterNot { it.kind == "person" }
    val networks = people.flatMap { person -> person.channels.map { it.network } }.filter { it.isNotBlank() }.distinct()
        .sortedBy { networkLabel(it).lowercase() }
    val routes = recipients.associate { it.threadId to blastPickerRoute(it, overrideRoutes) }
    val missing = routes.values.count { it == null }
    val changedPicks = candidates != null && !routes.keys.containsAll(picks.map { it.threadId })
    val suggestion = suggestedChatName(picks, NewChatMode.Blast)
    val canSave = !busy && !changedPicks && recipients.isNotEmpty() && missing == 0

    PlatformBackHandler(enabled = true) { if (!busy) onBack() }
    NewChatFrame(
        title = "New broadcast",
        onBack = { if (!busy) onBack() },
        action = if (busy) "Creating…" else "Create Blast",
        actionEnabled = canSave,
        onAction = {
            if (canSave) {
                busy = true
                val members = recipients.map { recipient ->
                    val pin = if (recipient.kind == "person") overrideRoutes[recipient.threadId] else routes[recipient.threadId]?.conversationId
                    BlastMember(recipient.threadId, pin)
                }
                scope.launch {
                    try {
                        onSaved(api.saveBlast(null, name.trim().ifBlank { suggestion }, members).id)
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        error = e.message ?: "Couldn’t create the Blast."
                    } finally {
                        busy = false
                    }
                }
            }
        },
    ) {
        NewChatName(name, onName, suggestion, enabled = !busy)
        error?.let { PickerReason(it, error = true) }
        if (changedPicks) PickerReason("The selection changed. Go back and check the audience.", error = true)
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), contentPadding = PaddingValues(bottom = 76.dp)) {
            item(key = "preferred") {
                SectionLabel("Preferred network")
                if (candidates == null && error == null) {
                    PickerReason("Checking existing chats…")
                } else if (networks.isEmpty()) {
                    PickerReason(if (people.isEmpty() && groups.isNotEmpty()) "Choose each existing group chat below." else "No eligible 1:1 chats.")
                } else {
                    Row(
                        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        for (network in networks) {
                            FilterChip(
                                selected = preferred == network,
                                enabled = !busy,
                                label = { Text(networkLabel(network)) },
                                leadingIcon = { NetworkIcon(network, 16) },
                                onClick = {
                                    preferred = network
                                    overrideRoutes = preferredBlastRoutes(recipients, overrideRoutes, network)
                                },
                            )
                        }
                    }
                }
                if (missing > 0) PickerReason("${missing} ${if (missing == 1) "route needs" else "routes need"} a choice or an eligible chat.")
            }

            if (people.isNotEmpty()) {
                item(key = "per-person") {
                    TextButton(onClick = { showPeople = !showPeople }, modifier = Modifier.padding(horizontal = 6.dp)) {
                        Text(if (showPeople) "Hide per person (${people.size})" else "Per person (${people.size})")
                    }
                }
                if (showPeople) {
                    items(people, key = { it.threadId }) { recipient ->
                        BlastPickerRecipient(recipient, routes[recipient.threadId], expanded == recipient.threadId, !busy,
                            onToggle = { expanded = if (expanded == recipient.threadId) null else recipient.threadId },
                            onPick = { id ->
                                overrideRoutes = if (id == null) overrideRoutes - recipient.threadId else overrideRoutes + (recipient.threadId to id)
                            })
                    }
                }
            }
            if (groups.isNotEmpty()) {
                item(key = "group-routes") { SectionLabel("Existing group chats") }
                items(groups, key = { it.threadId }) { recipient ->
                    BlastPickerRecipient(recipient, routes[recipient.threadId], expanded == recipient.threadId, !busy,
                        onToggle = { expanded = if (expanded == recipient.threadId) null else recipient.threadId },
                        onPick = { id -> if (id != null) overrideRoutes += recipient.threadId to id })
                }
            }
        }
    }
}

@Composable
private fun BlastPickerRecipient(
    recipient: BroadcastPreviewRecipient,
    selected: BroadcastChannel?,
    expanded: Boolean,
    enabled: Boolean,
    onToggle: () -> Unit,
    onPick: (Long?) -> Unit,
) {
    val person = recipient.kind == "person"
    val accounts = LocalAccounts.current
    val label: (BroadcastChannel) -> String = { channel ->
        val base = networkWithAccount(accounts, channel.network, channel.accountId)
        if (!person && channel.title.isNotBlank() && channel.title != recipient.name) "$base · ${channel.title}" else base
    }
    val default = recipient.channels.find { it.conversationId == recipient.conversationId }
    Column(Modifier.fillMaxWidth()) {
        Column(
            Modifier.fillMaxWidth().clickable(enabled = enabled && recipient.channels.isNotEmpty(), onClick = onToggle)
                .padding(horizontal = 12.dp, vertical = 8.dp),
        ) {
            Text(recipient.name.ifBlank { "Unavailable recipient" }, fontWeight = FontWeight.Medium)
            Text(
                selected?.let(label) ?: recipient.reason.ifBlank { if (person) "No eligible chat" else "Choose an exact group chat" },
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (person && default != null) {
                Text("Default · ${label(default)}", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (expanded) {
            Column(Modifier.padding(start = 8.dp).selectableGroup()) {
                if (person && default != null) {
                    TextButton(onClick = { onPick(null) }, enabled = enabled) { Text("Use default") }
                }
                for (channel in recipient.channels) {
                    NetworkChoice(channel.network, label(channel), enabled = enabled, selected = channel == selected,
                        onClick = { onPick(channel.conversationId) })
                }
            }
        }
        HorizontalDivider(thickness = 0.5.dp)
    }
}

@Composable
private fun NewChatName(name: String, onName: (String) -> Unit, suggestion: String, enabled: Boolean) {
    SectionLabel("Name")
    OutlinedTextField(
        value = name,
        onValueChange = onName,
        enabled = enabled,
        singleLine = true,
        placeholder = { Text(suggestion) },
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp).semantics { contentDescription = "Name" },
    )
}

@Composable
private fun NetworkChoice(
    network: String,
    title: String,
    description: String? = null,
    enabled: Boolean,
    selected: Boolean? = null,
    action: String? = null,
    onClick: () -> Unit,
) {
    val target = if (selected == null) Modifier.clickable(enabled = enabled, onClickLabel = action, onClick = onClick)
    else Modifier.selectable(selected = selected, enabled = enabled, role = Role.RadioButton, onClick = onClick)
    Row(
        Modifier.fillMaxWidth().then(target).alpha(if (enabled) 1f else 0.48f).padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (selected != null) {
            RadioButton(selected = selected, onClick = null, enabled = enabled)
            Spacer(Modifier.width(8.dp))
        }
        NetworkIcon(network, 20)
        Column(Modifier.weight(1f).padding(start = 10.dp)) {
            Text(title, fontWeight = FontWeight.Medium)
            description?.takeIf { it.isNotBlank() }?.let {
                Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (action != null) Text(action, color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelLarge)
    }
}
