package io.most.shared

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.InputChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.serialization.builtins.ListSerializer

/** The audience is picked once. The chosen mode determines which setup opens after Next. */
@Composable
internal fun NewConversationScreen(
    api: Api,
    onBack: () -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenBlast: (Long) -> Unit,
    initialMode: NewChatMode? = null,
) {
    var picks by rememberSaveable(stateSaver = jsonSaver(ListSerializer(ChatPick.serializer()))) {
        mutableStateOf(emptyList<ChatPick>())
    }
    var explicitMode by rememberSaveable { mutableStateOf(initialMode?.name) }
    var setup by rememberSaveable { mutableStateOf(false) }
    var query by rememberSaveable { mutableStateOf("") }
    var groupName by rememberSaveable { mutableStateOf("") }
    var blastName by rememberSaveable { mutableStateOf("") }
    var showInfo by remember { mutableStateOf(false) }
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    val mode = explicitMode?.let { NewChatMode.valueOf(it) } ?: automaticChatMode(picks)
    val problem = chatSelectionProblem(mode, picks)

    if (setup && problem == null) {
        val back = { setup = false }
        when (mode) {
            NewChatMode.Conversation -> {
                val pick = picks.single()
                if (pick.email.isNotBlank()) TypedEmailSetup(api, pick.email, profileId, back)
                else ConversationSetup(api, pick, back, onOpenConversation, onOpenPerson)
            }
            NewChatMode.Group -> GroupSetup(api, picks, groupName, { groupName = it }, back, onOpenConversation, onSwitchToBlast = {
                explicitMode = NewChatMode.Blast.name
            })
            NewChatMode.Blast -> BlastSetup(api, picks, blastName, { blastName = it }, back, onOpenBlast)
        }
        return
    }

    ChatPicker(
        api = api,
        picks = picks,
        mode = mode,
        query = query,
        profileId = profileId,
        problem = problem,
        onBack = onBack,
        onQuery = { query = it },
        onMode = { explicitMode = it.name },
        onToggle = { pick -> picks = if (picks.any { it.threadId == pick.threadId }) picks.filterNot { it.threadId == pick.threadId } else picks + pick },
        onNext = { if (problem == null) setup = true },
        onInfo = { showInfo = true },
    )
    if (showInfo) {
        AlertDialog(
            onDismissRequest = { showInfo = false },
            title = { Text("Group or Blast?") },
            text = { Text("A group creates a chat where members can see and reply to each other. " +
                "A Blast sends each person a private message in their existing chat. A selected group receives one message in that group.") },
            confirmButton = { TextButton(onClick = { showInfo = false }) { Text("Done") } },
        )
    }
}

@Composable
private fun ChatPicker(
    api: Api,
    picks: List<ChatPick>,
    mode: NewChatMode,
    query: String,
    profileId: String,
    problem: String?,
    onBack: () -> Unit,
    onQuery: (String) -> Unit,
    onMode: (NewChatMode) -> Unit,
    onToggle: (ChatPick) -> Unit,
    onNext: () -> Unit,
    onInfo: () -> Unit,
) {
    var people by remember(api, query) { mutableStateOf<List<PersonSummary>?>(null) }
    var groups by remember(api) { mutableStateOf<List<Thread>?>(null) }
    var peopleError by remember(api, query) { mutableStateOf<String?>(null) }
    var groupsError by remember(api) { mutableStateOf<String?>(null) }
    val emailQuery = query.trim()
    val accounts = LocalAccounts.current
    var email by remember(api, emailQuery, profileId, accounts) { mutableStateOf<EmailAddressOption?>(null) }
    var emailPending by remember(api, emailQuery, profileId, accounts) { mutableStateOf('@' in emailQuery) }
    var emailError by remember(api, emailQuery, profileId, accounts) { mutableStateOf(false) }
    LaunchedEffect(api) {
        try { api.triggerDirectory("new_conversation") } catch (e: Exception) { e.rethrowCancellation() }
    }
    LaunchedEffect(api) {
        try {
            groups = api.threads(HubFilter(kinds = listOf("group")), limit = 400)
                .filter { it.conversationKind == "group" || it.groupId != 0L }
        } catch (e: Exception) {
            e.rethrowCancellation()
            groupsError = "Couldn’t load existing groups."
        }
    }
    LaunchedEffect(api, query) {
        if (query.isNotBlank()) delay(220)
        try {
            people = api.searchPeople(query.trim(), limit = 80, contacts = query.isBlank()).filterNot { it.isSelf }
        } catch (e: Exception) {
            e.rethrowCancellation()
            peopleError = "Couldn’t load people."
        }
    }
    LaunchedEffect(api, emailQuery, profileId, accounts) {
        if ('@' !in emailQuery) return@LaunchedEffect
        delay(220)
        try {
            email = api.emailComposeOptions(emailQuery, profileId)
        } catch (e: Exception) {
            e.rethrowCancellation()
            emailError = true
        }
        emailPending = false
    }
    val matchingGroups = groups.orEmpty().filter { it.title.contains(query.trim(), ignoreCase = true) }
    val selected = picks.mapTo(HashSet()) { it.threadId }

    NewChatFrame("New conversation", onBack, action = "Next", actionEnabled = problem == null, onAction = onNext) {
        NewChatModes(mode, onMode, onInfo)
        OutlinedTextField(
            value = query, onValueChange = onQuery, singleLine = true,
            placeholder = { Text("Search people, groups, or email") },
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp),
        )
        if (picks.isNotEmpty()) {
            Row(
                Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                for (p in picks) {
                    InputChip(
                        selected = true, onClick = { onToggle(p) },
                        label = { Text(p.title, maxLines = 1) },
                        trailingIcon = { Icon(Glyphs.Close, contentDescription = "Remove ${p.title}", modifier = Modifier.size(16.dp)) },
                    )
                }
            }
        }
        problem?.let { reason ->
            Text(reason, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 5.dp))
        }
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), contentPadding = PaddingValues(bottom = 76.dp)) {
            email?.let { target ->
                val pick = ChatPick(0, target.address, email = target.address)
                val checked = pick.threadId in selected
                val network = accounts.firstOrNull { it.id == target.defaultAccountId }?.network
                item(key = pick.threadId) {
                    SectionLabel("Email")
                    val description = when {
                        !target.canCompose -> NoEmailAccount
                        target.contactName.isNotBlank() -> target.address
                        else -> "New email"
                    }
                    ChatPickRow(
                        api, target.contactName.ifBlank { target.address }, target.contactAvatar,
                        listOfNotNull(network), checked, { onToggle(pick) },
                        description = description, enabled = target.canCompose || checked,
                    )
                    HorizontalDivider(thickness = 0.5.dp)
                }
            }
            if (emailError) item { PickerReason("Couldn’t check email options.", error = true) }
            peopleError?.let { message -> item { PickerReason(message) } }
            groupsError?.let { message -> item { PickerReason(message) } }
            if (email == null && !emailError && people.isNullOrEmpty() && matchingGroups.isEmpty()) {
                item {
                    when {
                        emailPending || people == null && peopleError == null || groups == null && groupsError == null -> PickerReason("Loading…")
                        peopleError == null && groupsError == null -> PickerReason("No people or groups found.")
                    }
                }
            }
            if (!people.isNullOrEmpty()) item(key = "people") { SectionLabel("People") }
            items(people.orEmpty(), key = { "p:${it.id}" }) { p ->
                val pick = ChatPick(p.id, p.displayName.ifBlank { "Unknown" })
                NewGroupContactRow(p, api, checked = pick.threadId in selected, onToggle = { onToggle(pick) })
                HorizontalDivider(thickness = 0.5.dp)
            }
            if (matchingGroups.isNotEmpty()) item(key = "groups") { SectionLabel("Existing groups") }
            items(matchingGroups, key = { it.id }) { group ->
                val id = group.groupId.takeIf { it > 0 } ?: group.conversationId
                val pick = ChatPick(id, group.title.ifBlank { "Unnamed group" }, group = true)
                ChatPickRow(api, pick.title, group.avatar, group.networks, checked = pick.threadId in selected, onToggle = { onToggle(pick) })
                HorizontalDivider(thickness = 0.5.dp)
            }
        }
    }
}

@Composable
private fun NewChatModes(mode: NewChatMode, onMode: (NewChatMode) -> Unit, onInfo: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().selectableGroup().padding(horizontal = 12.dp, vertical = 4.dp)
            .height(IntrinsicSize.Min),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        for (choice in NewChatMode.entries) {
            val selected = choice == mode
            val shape = RoundedCornerShape(14.dp)
            val icon = when (choice) {
                NewChatMode.Group -> Glyphs.Group
                NewChatMode.Blast -> Glyphs.Megaphone
                NewChatMode.Conversation -> Glyphs.Compose
            }
            Surface(
                modifier = Modifier.weight(1f).fillMaxHeight()
                    .selectable(selected, role = Role.RadioButton, onClick = { onMode(choice) }),
                shape = shape,
                color = if (selected) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surface,
                border = if (selected) null else BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
            ) {
                Column(
                    Modifier.padding(horizontal = 3.dp, vertical = 8.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(3.dp, Alignment.CenterVertically),
                ) {
                    Icon(icon, contentDescription = null, modifier = Modifier.size(18.dp))
                    Text(choice.label, style = MaterialTheme.typography.labelMedium, textAlign = TextAlign.Center)
                }
            }
        }
        IconButton(onClick = onInfo) {
            Icon(MenuGlyphs.Info, contentDescription = "Explain groups and Blasts", modifier = Modifier.size(20.dp))
        }
    }
}

@Composable
internal fun NewGroupContactRow(p: PersonSummary, api: Api, checked: Boolean, onToggle: () -> Unit) {
    ChatPickRow(api, p.displayName.ifBlank { "Unknown" }, p.avatar, p.networks, checked, onToggle)
}

@Composable
private fun ChatPickRow(
    api: Api, name: String, avatar: String, networks: List<String>, checked: Boolean, onToggle: () -> Unit,
    description: String? = null, enabled: Boolean = true,
) {
    Row(
        Modifier.fillMaxWidth().toggleable(checked, enabled = enabled, role = Role.Checkbox, onValueChange = { onToggle() })
            .padding(start = 12.dp, end = 16.dp, top = 9.dp, bottom = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Avatar(name, networks.firstOrNull().orEmpty(), avatar, api, size = 40)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(name, fontWeight = FontWeight.Medium, maxLines = if (description == null) 1 else 2, overflow = TextOverflow.Ellipsis)
            description?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
            NetworkBadges(networks)
        }
        Checkbox(checked = checked, onCheckedChange = null, enabled = enabled)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun NewChatFrame(
    title: String,
    onBack: () -> Unit,
    action: String? = null,
    actionEnabled: Boolean = false,
    onAction: () -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    Scaffold(
        modifier = Modifier.imePadding(),
        topBar = { TopAppBar(title = { Text(title) }, navigationIcon = { BackIconButton(onBack) }) },
        floatingActionButton = {
            action?.let { label ->
                Button(onClick = onAction, enabled = actionEnabled, elevation = ButtonDefaults.buttonElevation(defaultElevation = 3.dp)) {
                    Text(label)
                }
            }
        },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize(), content = content)
    }
}

@Composable
internal fun PickerReason(text: String, error: Boolean = false) {
    Text(text, style = MaterialTheme.typography.bodySmall,
        color = if (error) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp))
}
