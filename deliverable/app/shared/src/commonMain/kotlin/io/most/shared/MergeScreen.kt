package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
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
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/**
 * The Merge contacts screen (people.md): search persons and identities across all networks, select
 * several and merge them. Opened from a person, that person is preselected; opened to edit a
 * suggestion, its persons are preselected and approving merges the edited group.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MergeScreen(
    api: Api,
    preselect: List<Long>,
    suggestionId: String?,
    onBack: () -> Unit,
    onDone: (Long) -> Unit,
) {
    var query by remember { mutableStateOf("") }
    var results by remember { mutableStateOf<List<PersonSummary>>(emptyList()) }
    val selected = remember { mutableStateListOf<PersonSummary>() }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()

    LaunchedEffect(preselect) {
        for (id in preselect) {
            try {
                val p = api.person(id)
                if (selected.none { it.id == p.id }) {
                    selected.add(PersonSummary(p.id, p.displayName, p.avatar, p.isSelf, p.networks, p.identities))
                }
            } catch (e: Exception) { e.rethrowCancellation();
                error = e.message
            }
        }
    }
    LaunchedEffect(query) {
        delay(if (query.isBlank()) 0 else 250)
        results = try { api.searchPeople(query, limit = 80) } catch (e: Exception) { e.rethrowCancellation(); error = e.message; emptyList() }
    }
    // Live network results, so a person with no chat can be merged in (directory.md "People search").
    val (_, live) = rememberPeopleSearch(api, query, "merge")

    fun toggle(p: PersonSummary) {
        val i = selected.indexOfFirst { it.id == p.id }
        if (i >= 0) selected.removeAt(i) else selected.add(p)
    }

    Scaffold(topBar = {
        TopAppBar(
            title = { Text(if (suggestionId != null) "Edit suggestion" else "Merge contacts") },
            navigationIcon = { TextButton(onClick = onBack) { Text("Back") } },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            if (selected.isNotEmpty()) {
                SectionLabel("Selected (${selected.size})")
                for (p in selected.toList()) {
                    PersonRow(p, api, onClick = { toggle(p) }, trailing = {
                        TextButton(onClick = { toggle(p) }) { Text("Remove") }
                    })
                }
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), horizontalArrangement = Arrangement.End) {
                    Button(enabled = !busy && selected.size >= 2, onClick = {
                        busy = true
                        scope.launch {
                            try {
                                val ids = selected.map { it.id }
                                val res = if (suggestionId != null) api.acceptSuggestion(suggestionId, ids) else api.merge(ids)
                                onDone(res.personId)
                            } catch (e: Exception) { e.rethrowCancellation();
                                error = e.message
                            }
                            busy = false
                        }
                    }) { Text(if (suggestionId != null) "Approve" else "Merge ${selected.size}") }
                }
                HorizontalDivider()
            }
            OutlinedTextField(
                value = query, onValueChange = { query = it }, singleLine = true,
                placeholder = { Text("Search by name, phone, email or handle") },
                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp),
            )
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            LazyColumn(Modifier.fillMaxSize()) {
                items(results, key = { it.id }) { p ->
                    val isSel = selected.any { it.id == p.id }
                    PersonRow(p, api, onClick = { toggle(p) }, trailing = {
                        Checkbox(checked = isSel, onCheckedChange = { toggle(p) })
                    })
                    HorizontalDivider(thickness = 0.5.dp)
                }
                livePickSections(api, live, (results + selected).map { it.id }.toSet()) { p -> if (selected.none { it.id == p.id }) selected.add(p) }
            }
        }
    }
}

/**
 * The open person and group suggestions, kept current from the core's events, with the cards the
 * user skipped for now (people.md "Suggestions"). Shared by the People page and the Suggestions route.
 */
class SuggestionsState internal constructor(private val scope: kotlinx.coroutines.CoroutineScope) {
    var list by mutableStateOf<List<SuggestionView>?>(null)
        internal set
    var groups by mutableStateOf<List<GroupSuggestionView>>(emptyList())
        internal set
    var error by mutableStateOf<String?>(null)
        internal set
    /** Cards skipped for now: group anchors by conversation ID, person anchors by minus their ID. */
    internal val skipped = mutableStateListOf<Long>()
    internal val refresh = Channel<Unit>(CONFLATED)

    /** The number of open suggestions. */
    val count: Int get() = (list?.size ?: 0) + groups.size

    internal fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); refresh.trySend(Unit) } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
}

@Composable
fun rememberSuggestions(api: Api): SuggestionsState {
    val scope = rememberCoroutineScope()
    val s = remember(api) { SuggestionsState(scope) }
    LaunchedEffect(s) {
        launch { api.client.events.collect { if (it.isPeopleEvent()) s.refresh.trySend(Unit) } }
        s.refresh.trySend(Unit)
        s.refresh.receiveAsFlow().collect {
            try { s.list = api.suggestions(); s.groups = api.groupSuggestions(); s.error = null } catch (e: Exception) { e.rethrowCancellation(); s.error = e.message }
            delay(300)
        }
    }
    return s
}

/** The Suggestions route (people.md), for deep links: the same cards as the People page, on their own. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SuggestionsScreen(
    api: Api,
    onBack: () -> Unit,
    onEdit: (SuggestionView) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit = {},
) {
    val s = rememberSuggestions(api)
    Scaffold(topBar = {
        TopAppBar(title = { Text("Suggestions") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            PhoneContactsCard(showWhenOn = false)
            s.error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            when {
                s.list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                s.count == 0 -> Text("No suggestions right now.", modifier = Modifier.padding(16.dp))
                else -> LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    suggestionCards(s, api, onEdit, onOpenPerson, onOpenGroup)
                }
            }
        }
    }
}

/**
 * The suggestion cards as list items (people.md "Suggestions"): one matching card per anchor group
 * or person, a single candidate keeping the simple card.
 */
fun androidx.compose.foundation.lazy.LazyListScope.suggestionCards(
    state: SuggestionsState,
    api: Api,
    onEdit: (SuggestionView) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit,
) {
    val skipped = state.skipped
    val groups = state.groups
    val l = state.list.orEmpty()
    fun act(block: suspend () -> Unit) = state.act(block)
    val groupCards = groupByAnchor(groups.filter { it.conversations.size == 2 },
        members = { it.conversations[0] to it.conversations[1] }, key = { it.id }, recency = { it.lastActivityTs })
        .filter { it.anchor.id !in skipped }
    items(groupCards, key = { "g${it.anchor.id}" }) { m ->
        if (m.candidates.size == 1) {
            val (s, _) = m.candidates[0]
            Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
                Column(Modifier.padding(vertical = 6.dp)) {
                    Text(
                        s.conversations.joinToString(" and ") { c -> "${c.title.ifBlank { "Unnamed group" }} (${networkLabel(c.network)})" } +
                            " look like the same group",
                        fontWeight = FontWeight.Medium, modifier = Modifier.padding(horizontal = 12.dp),
                    )
                    Text(s.reason, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 12.dp))
                    for (c in s.conversations) {
                        Row(Modifier.fillMaxWidth().clickable { onOpenGroup(c.id) }.padding(horizontal = 12.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Avatar(c.title, c.network, c.avatar, api, size = 36)
                            Text("  " + c.title.ifBlank { "Unnamed group" }, maxLines = 1)
                        }
                    }
                    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Button(onClick = { act { api.acceptGroupSuggestion(s.id) } }) { Text("Merge") }
                        TextButton(onClick = { act { api.dismissGroupSuggestion(s.id) } }) { Text("Dismiss") }
                    }
                }
            }
        } else {
            MatchingCard(
                "Is ${m.anchor.title.ifBlank { "this group" }} (${networkLabel(m.anchor.network)}) the same group as…",
                m, candidateKey = { it.id },
                candidate = { s, c ->
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 4.dp)) {
                        Avatar(c.title, c.network, c.avatar, api, size = 40)
                        Column(Modifier.padding(start = 10.dp)) {
                            Text(c.title.ifBlank { "Unnamed group" }, fontWeight = FontWeight.Medium, maxLines = 1)
                            Text(networkLabel(c.network), style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                            Text(s.reason, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
                        }
                    }
                },
                // The rest are dismissed for this pair first, then the chosen merge into the anchor.
                onMerge = { yes, no -> act {
                    for ((s, _) in no) api.dismissGroupSuggestion(s.id)
                    api.mergeGroups(listOf(m.anchor.id) + yes.map { it.second.id })
                } },
                onDismissAll = { act { for ((s, _) in m.candidates) api.dismissGroupSuggestion(s.id) } },
                onSkip = { skipped += m.anchor.id },
            )
        }
    }
    val personCards = groupByAnchor(l.filter { it.persons.size == 2 },
        members = { it.persons[0] to it.persons[1] }, key = { it.id },
        recency = { it.lastActivityTs }, rank = { tierRank(it.tier) })
        .filter { -it.anchor.id !in skipped }
    items(personCards, key = { "p${it.anchor.id}" }) { m ->
        if (m.candidates.size == 1) {
            val (s, _) = m.candidates[0]
            Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
                Column(Modifier.padding(vertical = 6.dp)) {
                    Text(
                        s.persons.joinToString(" and ") { p ->
                            "${p.displayName} (${p.networks.joinToString(", ") { networkLabel(it) }})"
                        } + " look like the same person",
                        fontWeight = FontWeight.Medium, modifier = Modifier.padding(horizontal = 12.dp),
                    )
                    if (s.reason.isNotBlank()) Text(s.reason, style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 12.dp))
                    for (p in s.persons) PersonRow(p, api, onClick = { onOpenPerson(p.id) })
                    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Button(onClick = { act { api.acceptSuggestion(s.id) } }) { Text("Approve") }
                        OutlinedButton(onClick = { onEdit(s) }) { Text("Edit") }
                        TextButton(onClick = { act { api.dismissSuggestion(s.id) } }) { Text("Dismiss") }
                    }
                }
            }
        } else {
            val a = m.anchor
            MatchingCard(
                "Is ${a.displayName.ifBlank { "this contact" }} (${a.networks.filter { !it.endsWith("contacts") }.joinToString(", ") { networkLabel(it) }}) the same as…",
                m, candidateKey = { it.id },
                candidate = { s, c -> PersonCandidate(api, c, s.reason) },
                // The rest are dismissed for this pair first, then the chosen merge into the anchor.
                onMerge = { yes, no -> act {
                    for ((s, _) in no) api.dismissSuggestion(s.id)
                    api.merge(listOf(a.id) + yes.map { it.second.id })
                } },
                onDismissAll = { act { for ((s, _) in m.candidates) api.dismissSuggestion(s.id) } },
                onSkip = { skipped += -a.id },
            )
        }
    }
}

/**
 * The People page's suggestions (views.md "People directory"): a "N suggested merges" header that
 * collapses or expands the cards, shown in place in a bounded area so the directory stays in view.
 */
@Composable
fun SuggestionsSection(
    api: Api,
    onEdit: (SuggestionView) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit,
) {
    val s = rememberSuggestions(api)
    var open by remember { mutableStateOf(true) }
    val n = s.count
    if (n == 0) return
    Column(Modifier.fillMaxWidth()) {
        Row(
            Modifier.fillMaxWidth().clickable { open = !open }
                .background(MaterialTheme.colorScheme.secondaryContainer).padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(if (n == 1) "1 suggested merge" else "$n suggested merges", fontWeight = FontWeight.Medium,
                color = MaterialTheme.colorScheme.onSecondaryContainer, modifier = Modifier.weight(1f))
            Text(if (open) "▴" else "▾", color = MaterialTheme.colorScheme.onSecondaryContainer)
        }
        s.error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
        if (open) {
            LazyColumn(Modifier.fillMaxWidth().heightIn(max = 360.dp).padding(vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)) {
                suggestionCards(s, api, onEdit, onOpenPerson, onOpenGroup)
            }
            HorizontalDivider()
        }
    }
}
