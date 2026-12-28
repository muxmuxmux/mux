package io.most.shared

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

internal suspend fun Api.searchChatDestination(pick: ChatPick, profile: String, accounts: List<Account>): Screen? {
    pick.typedEmailConversation(NewChatMode.Conversation)?.let { return it }
    if (!pick.group && !pick.literal && pick.id > 0) return searchContactDestination(pick.id, profile, accounts)
    val chat = openPickedChat(pick, profile)
    return when {
        chat.personId != null -> Screen.Person(chat.personId)
        chat.groupId != null -> Screen.Group(chat.groupId)
        chat.conversationId != null -> Screen.Channel(chat.conversationId, chat.title.ifBlank { pick.title })
        else -> null
    }
}

internal suspend fun Api.searchContactDestination(personId: Long, profile: String, accounts: List<Account>): Screen =
    try {
        val contact = person(personId, profile)
        if (contact.channels.isNotEmpty() || contact.newChats.any { it.canUseComposer(accounts) }) {
            Screen.Person(personId)
        } else {
            personEntryScreen(contact.forPersonComposer(accounts), emailAddresses(personId, profile))
        }
    } catch (e: Exception) {
        e.rethrowCancellation()
        Screen.Profile(personId)
    }

@Composable
internal fun SearchChatRoster(
    api: Api,
    entry: SearchChatScope,
    audience: SearchAudienceSelection?,
    onOpen: (ChatPick) -> Unit,
    onSelect: ((ChatPick) -> Unit)?,
    modifier: Modifier,
    busy: Boolean,
) {
    val profile = entry.profileId
    var people by remember(api, entry) { mutableStateOf<List<ChatPick>?>(null) }
    var groups by remember(api, entry) { mutableStateOf<List<ChatPick>?>(null) }
    var peopleError by remember(api, entry) { mutableStateOf(false) }
    var groupsError by remember(api, entry) { mutableStateOf(false) }
    var retry by remember(api, entry) { mutableStateOf(0) }
    LaunchedEffect(api, entry) {
        if (!entry.incognito) {
            try { api.triggerDirectory("new_conversation") } catch (e: Exception) { e.rethrowCancellation() }
        }
    }
    LaunchedEffect(api, entry, retry) {
        if (people != null) return@LaunchedEffect
        peopleError = false
        try {
            people = api.searchPeopleCandidates("", profile, PeopleCandidateMode.NewConversation, limit = 80)
                .filterNot { it.isSelf }.map(PersonSummary::chatPick)
        } catch (e: Exception) {
            e.rethrowCancellation()
            peopleError = true
        }
    }
    LaunchedEffect(api, entry, retry) {
        if (groups != null) return@LaunchedEffect
        groupsError = false
        try {
            groups = api.threads(HubFilter(kinds = listOf("group"), profileId = profile.takeUnless { it == EverythingProfileId }), limit = 400)
                .filter { (it.conversationKind == "group" || it.groupId != 0L) && !it.archiveReadOnly && !it.blocked }
                .mapNotNull(Thread::groupChatPick)
        } catch (e: Exception) {
            e.rethrowCancellation()
            groupsError = true
        }
    }
    val selected = audience?.picks.orEmpty()
    val roster = remember(selected, people, groups) { visibleChatPicks(selected, people.orEmpty() + groups.orEmpty()) }
    LazyColumn(modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = 88.dp)) {
        items(roster, key = ChatPick::threadId) { pick ->
            PersonSearchRow(api, pick.title, pick.avatar, pick.networks,
                onClick = { if (audience == null) onOpen(pick) else onSelect?.invoke(pick) },
                onLongClick = onSelect?.let { { it(pick) } },
                onLongClickLabel = if (onSelect == null) null else "Select for Group or Blast",
                selected = audience?.let { selected.any { row -> row.threadId == pick.threadId } },
                description = if (pick.group) "Group chat" else null,
                enabled = !busy)
        }
        if (peopleError || groupsError) item {
            TextButton(onClick = { retry++ }) { Text("Retry loading people and groups") }
        } else if (roster.isEmpty()) item {
            if (people == null || groups == null) PickerReason("Loading people and groups…")
            else PickerReason("No saved people or groups.")
        }
    }
}

internal data class SearchLiteral(
    val pick: ChatPick? = null,
    val description: String = "",
)

@Composable
internal fun rememberSearchLiteral(api: Api, query: String, profile: String, selecting: Boolean): SearchLiteral {
    val address = query.trim()
    val phone = typedChatPhone(address)
    if (phone != null) {
        return SearchLiteral(ChatPick(0, address, phone = phone),
            if (selecting) "Add phone recipient" else "Open phone conversation")
    }
    if (selecting || '@' !in address) return SearchLiteral()
    var result by remember(api, address, profile) { mutableStateOf(SearchLiteral(description = "Checking email…")) }
    LaunchedEffect(api, address, profile) {
        delay(220)
        result = try {
            val details = api.emailAddressDetails(address, profile)
            if (details == null) SearchLiteral() else SearchLiteral(
                ChatPick(0, details.contact?.name?.ifBlank { null } ?: details.compose.address,
                    avatar = details.contact?.avatar.orEmpty(), email = details.compose.address),
                if (details.compose.canCompose) details.compose.address else NoEmailAccount,
            )
        } catch (e: Exception) {
            e.rethrowCancellation()
            SearchLiteral(description = "Couldn’t check email options.")
        }
    }
    return result
}
