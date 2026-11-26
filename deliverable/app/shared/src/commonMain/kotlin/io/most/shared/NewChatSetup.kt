package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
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
import androidx.compose.ui.draw.rotate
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
                if (options != null && available.isEmpty()) {
                    item(key = "switch-to-blast") {
                        Row(
                            Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 8.dp),
                            horizontalArrangement = Arrangement.spacedBy(10.dp),
                            verticalAlignment = Alignment.Top,
                        ) {
                            Icon(MenuGlyphs.Warning, contentDescription = null, modifier = Modifier.size(18.dp),
                                tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            Column {
                                Text("No network can create this group.", style = MaterialTheme.typography.bodySmall)
                                TextButton(onClick = onSwitchToBlast, enabled = !busy) { Text("Create a Blast instead") }
                            }
                        }
                    }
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
    var preferredRoutes by rememberSaveable(stateSaver = jsonSaver(MapSerializer(String.serializer(), Long.serializer()))) {
        mutableStateOf(emptyMap<String, Long>())
    }
    var preferred by rememberSaveable { mutableStateOf<String?>(null) }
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
    val pickedById = picks.associateBy { it.threadId }
    val networks = preferredBlastNetworks(recipients)
    val routes = recipients.associate { it.threadId to blastPickerRoute(it, overrideRoutes, preferredRoutes) }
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
                    val id = recipient.threadId
                    val pinned = recipient.kind != "person" || id in overrideRoutes || id in preferredRoutes
                    val pin = if (pinned) routes[id]?.conversationId else null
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
                when {
                    candidates == null && error == null -> PickerReason("Checking existing chats…")
                    candidates != null && networks.isEmpty() -> PickerReason(
                        if (people.isEmpty() && groups.isNotEmpty()) "Choose each existing group chat below." else "No eligible 1:1 chats.",
                    )
                    networks.isNotEmpty() -> Column(Modifier.selectableGroup()) {
                        NetworkChoice(null, "Automatic", enabled = !busy, selected = preferred == null, onClick = {
                            preferred = null
                            preferredRoutes = emptyMap()
                        })
                        for (network in networks) {
                            NetworkChoice(network, networkLabel(network), enabled = !busy, selected = preferred == network,
                                onClick = {
                                    preferred = network
                                    preferredRoutes = preferredBlastRoutes(recipients, preferredRoutes, network)
                                })
                        }
                    }
                }
                if (missing > 0) PickerReason("${missing} ${if (missing == 1) "route needs" else "routes need"} a choice or an eligible chat.")
            }

            if (recipients.isNotEmpty()) item(key = "recipients") { SectionLabel("Recipients") }
            items(recipients, key = { it.threadId }) { recipient ->
                val id = recipient.threadId
                BlastPickerRecipient(
                    api = api, recipient = recipient, picked = pickedById[id],
                    selected = routes[id], explicit = overrideRoutes[id],
                    preferredRoute = blastPickerRoute(recipient, emptyMap(), preferredRoutes),
                    preferredNetwork = preferred, enabled = !busy,
                    onPick = { route ->
                        overrideRoutes = if (route == null) overrideRoutes - id else overrideRoutes + (id to route)
                    },
                )
            }
        }
    }
}

@Composable
private fun BlastPickerRecipient(
    api: Api,
    recipient: BroadcastPreviewRecipient,
    picked: ChatPick?,
    selected: BroadcastChannel?,
    explicit: Long?,
    preferredRoute: BroadcastChannel?,
    preferredNetwork: String?,
    enabled: Boolean,
    onPick: (Long?) -> Unit,
) {
    val person = recipient.kind == "person"
    var expanded by remember(recipient.threadId) { mutableStateOf(false) }
    val accounts = LocalAccounts.current
    val name = (if (person) recipient.name.ifBlank { picked?.title.orEmpty() } else picked?.title.orEmpty().ifBlank { recipient.name })
        .ifBlank { "Unavailable recipient" }
    val avatar = if (person) recipient.avatar.ifBlank { picked?.avatar.orEmpty() }
    else picked?.avatar.orEmpty().ifBlank { recipient.avatar }
    val label: (BroadcastChannel) -> String = { channel ->
        val base = networkWithAccount(accounts, channel.network, channel.accountId)
        if (!person && channel.title.isNotBlank() && channel.title != name) "$base · ${channel.title}" else base
    }
    val canChoose = enabled && recipient.channels.isNotEmpty()
    Box(Modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().clickable(enabled = canChoose, onClickLabel = "Choose chat route") { expanded = true }
                .padding(start = 12.dp, end = 16.dp, top = 9.dp, bottom = 9.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Avatar(name, selected?.network.orEmpty(), avatar, api, size = 40)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(name, fontWeight = FontWeight.Medium)
                Text(
                    selected?.let(label) ?: recipient.reason.ifBlank { if (person) "No eligible chat" else "Choose a group chat" },
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (canChoose) Icon(SettingsGlyphs.Chevron, contentDescription = null, modifier = Modifier.size(18.dp).rotate(90f),
                tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        DropdownMenu(expanded = expanded && canChoose, onDismissRequest = { expanded = false },
            modifier = Modifier.widthIn(max = 300.dp).heightIn(max = 320.dp)) {
            if (person && preferredRoute != null) {
                val usePreference = when {
                    preferredNetwork == null -> "Use automatic"
                    preferredRoute.network == preferredNetwork -> "Use preferred network"
                    else -> "Use available fallback"
                }
                DropdownMenuItem(
                    text = {
                        Column {
                            Text(usePreference)
                            Text(label(preferredRoute), style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    },
                    leadingIcon = { NetworkIcon(preferredRoute.network, 18) },
                    trailingIcon = menuCheck(explicit == null),
                    onClick = { expanded = false; onPick(null) },
                )
            }
            for (channel in recipient.channels) {
                DropdownMenuItem(
                    text = { Text(label(channel)) },
                    leadingIcon = { NetworkIcon(channel.network, 18) },
                    trailingIcon = menuCheck(channel == selected && (!person || explicit != null)),
                    onClick = { expanded = false; onPick(channel.conversationId) },
                )
            }
        }
    }
    HorizontalDivider(thickness = 0.5.dp)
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
    network: String?,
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
        if (network == null) Spacer(Modifier.width(20.dp)) else NetworkIcon(network, 20)
        Column(Modifier.weight(1f).padding(start = 10.dp)) {
            Text(title, fontWeight = FontWeight.Medium)
            description?.takeIf { it.isNotBlank() }?.let {
                Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (action != null) Text(action, color = MaterialTheme.colorScheme.primary, style = MaterialTheme.typography.labelLarge)
    }
}
