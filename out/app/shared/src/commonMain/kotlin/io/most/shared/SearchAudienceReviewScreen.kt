package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

@Composable
internal fun SearchAudienceReviewScreen(
    api: Api,
    initialMode: NewChatMode,
    picks: List<ChatPick>,
    profileId: String,
    onBack: () -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenBlast: (Long) -> Unit,
) {
    var mode by rememberSaveable(initialMode) { mutableStateOf(initialMode.name) }
    var groupName by rememberSaveable { mutableStateOf("") }
    var blastName by rememberSaveable { mutableStateOf("") }
    var attempt by remember { mutableStateOf(0) }
    val accounts = LocalAccounts.current.map { Triple(it.id, it.loginId, it.state) }
    var groups by remember(api, profileId, picks, mode, accounts, attempt) { mutableStateOf<NewGroupOptions?>(null) }
    var blasts by remember(api, profileId, picks, mode, accounts, attempt) { mutableStateOf<BlastCandidates?>(null) }
    var error by remember(api, profileId, picks, mode, accounts, attempt) { mutableStateOf<String?>(null) }
    LaunchedEffect(api, profileId, picks, mode, accounts, attempt) {
        try {
            when (mode) {
                NewChatMode.Group.name -> groups = api.newGroupOptions(picks, profileId)
                NewChatMode.Blast.name -> blasts = api.blastCandidates(picks, profileId)
                else -> Unit
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = if (mode == NewChatMode.Group.name) "Couldn’t check group networks." else "Couldn’t check Blast routes."
        }
    }
    if (mode == NewChatMode.Group.name) {
        GroupSetup(api, picks, profileId, groups, error, { attempt++ }, groupName, { groupName = it },
            onBack, onOpenConversation, onSwitchToBlast = { mode = NewChatMode.Blast.name })
    } else {
        BlastSetup(api, picks, profileId, blasts, error, { attempt++ }, blastName, { blastName = it }, onBack, onOpenBlast)
    }
}

@Composable
internal fun CandidatePersonRow(
    person: PersonSummary, api: Api, onClick: () -> Unit,
    selected: Boolean? = null, enabled: Boolean = true, showIdentities: Boolean = false,
) {
    val description = if (showIdentities) identityRows(person.identities).joinToString(" · ") {
        "${networkLabel(it.network)} ${it.name}"
    }.ifBlank { null } else null
    PersonSearchRow(
        api, person.displayName.ifBlank { "Unknown" }, person.avatar, person.networks, onClick,
        selected = selected, description = description, enabled = enabled,
    )
}

@Composable
internal fun ChatPickRow(
    api: Api, name: String, avatar: String, networks: List<String>, checked: Boolean, onToggle: () -> Unit,
    description: String? = null,
) {
    PersonSearchRow(api, name, avatar, networks, onToggle, selected = checked, description = description)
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
