package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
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
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

// The suggestion cards (people.md "Suggestions") and the People page (views.md "People page").

/** The person cards of the core's clusters. */
fun personCards(clusters: List<ClusterView>): List<SuggestionCard<PersonSummary>> =
    clusters.filter { it.persons.size >= 2 }.map { SuggestionCard("p:" + it.id, it.persons) }

/** The group cards: the group pair suggestions clustered into connected components. */
fun groupCards(pairs: List<GroupSuggestionView>): List<SuggestionCard<Conversation>> =
    clusterPairs(pairs.filter { it.conversations.size == 2 }, members = { it.conversations[0] to it.conversations[1] },
        key = { it.id }, recency = { it.lastActivityTs })
        .map { m -> SuggestionCard("g:" + m.map { it.id }.sorted().joinToString(","), m) }

/** How many suggestion cards are open, for the Settings and overflow badges. */
suspend fun Api.suggestionCardCount(): Int = suggestionClusters().size + groupCards(groupSuggestions()).size

/**
 * The open person clusters and group suggestions, kept current from the core's events, with the
 * cards that stay after a merge and the cards the user skipped for now. Shared by the People page
 * and the Suggestions route.
 */
class SuggestionsState internal constructor(private val scope: CoroutineScope) {
    var clusters by mutableStateOf<List<ClusterView>?>(null)
        internal set
    var groups by mutableStateOf<List<GroupSuggestionView>>(emptyList())
        internal set
    var error by mutableStateOf<String?>(null)
        internal set
    /** Account names by account ID, for a Slack candidate's workspace. */
    var accountNames by mutableStateOf<Map<String, String>>(emptyMap())
        internal set
    /** Card keys skipped for now (people.md "Suggestions"). */
    internal val skipped = mutableStateListOf<String>()
    internal val personLeftovers = mutableStateListOf<SuggestionCard<PersonSummary>>()
    internal val groupLeftovers = mutableStateListOf<SuggestionCard<Conversation>>()
    internal val refresh = Channel<Unit>(CONFLATED)

    val personCardList: List<SuggestionCard<PersonSummary>>
        get() = arrangeCards(personCards(clusters.orEmpty()), personLeftovers, { it.id }, skipped.toSet())
    val groupCardList: List<SuggestionCard<Conversation>>
        get() = arrangeCards(groupCards(groups), groupLeftovers, { it.id }, skipped.toSet())

    /** The number of open cards. */
    val count: Int get() = personCardList.size + groupCardList.size

    internal fun loaded(c: List<ClusterView>, g: List<GroupSuggestionView>) {
        clusters = c; groups = g; error = null
        val keepP = pruneLeftovers(personCards(c), personLeftovers.toList(), { it.id })
        personLeftovers.clear(); personLeftovers.addAll(keepP)
        val keepG = pruneLeftovers(groupCards(g), groupLeftovers.toList(), { it.id })
        groupLeftovers.clear(); groupLeftovers.addAll(keepG)
    }

    internal fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); refresh.trySend(Unit) } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }

    /** Merges the ticked members of a person card; the rest stay as a card while two or more remain. */
    fun mergePersons(api: Api, card: SuggestionCard<PersonSummary>, sel: CardSelection) = act {
        api.mergeCluster(sel.chosen, sel.rest)
        personLeftovers.removeAll { it.key == card.key }
        leftoverAfterMerge(card, sel.chosen, { it.id }, "p:")?.let { personLeftovers.add(it) }
    }

    /** Dismisses the rest of a person card: every member against every other. */
    fun dismissPersons(api: Api, card: SuggestionCard<PersonSummary>) = act {
        api.dismissCluster(card.members.map { it.id })
        personLeftovers.removeAll { it.key == card.key }
    }

    /** Merges the ticked groups and dismisses their pair suggestions with the unticked ones. */
    fun mergeGroups(api: Api, card: SuggestionCard<Conversation>, sel: CardSelection) = act {
        val chosen = sel.chosen.toSet()
        val rest = sel.rest.toSet()
        for (s in groups) {
            val (a, b) = s.conversations.getOrNull(0)?.id to s.conversations.getOrNull(1)?.id
            if ((a in chosen && b in rest) || (a in rest && b in chosen)) api.dismissGroupSuggestion(s.id)
        }
        api.mergeGroups(sel.chosen)
        groupLeftovers.removeAll { it.key == card.key }
        leftoverAfterMerge(card, chosen, { it.id }, "g:")?.let { groupLeftovers.add(it) }
    }

    /** Dismisses every group pair suggestion left in a card. */
    fun dismissGroups(api: Api, card: SuggestionCard<Conversation>) = act {
        val ids = card.members.map { it.id }.toSet()
        for (s in groups) if (s.conversations.size == 2 && s.conversations.all { it.id in ids }) api.dismissGroupSuggestion(s.id)
        groupLeftovers.removeAll { it.key == card.key }
    }
}

@Composable
fun rememberSuggestions(api: Api): SuggestionsState {
    val scope = rememberCoroutineScope()
    val s = remember(api) { SuggestionsState(scope) }
    LaunchedEffect(s) {
        launch { api.client.events.collect { if (it.isPeopleEvent()) s.refresh.trySend(Unit) } }
        launch {
            try { s.accountNames = api.accounts().associate { it.id to it.remoteName } } catch (e: Exception) { e.rethrowCancellation() }
        }
        s.refresh.trySend(Unit)
        s.refresh.receiveAsFlow().collect {
            try { s.loaded(api.suggestionClusters(), api.groupSuggestions()) } catch (e: Exception) { e.rethrowCancellation(); s.error = e.message }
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
                s.clusters == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                s.count == 0 -> Text("No suggested merges right now.", modifier = Modifier.padding(16.dp))
                else -> LazyColumn(Modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    suggestionCards(s, api, onOpenPerson, onOpenGroup)
                }
            }
        }
    }
}

/**
 * The People page (views.md "People page"): Search everyone at the top, then the suggestion cards
 * filling the page.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PeoplePage(
    api: Api,
    onBack: () -> Unit,
    onSearchEveryone: () -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit,
) {
    val s = rememberSuggestions(api)
    Scaffold(topBar = {
        TopAppBar(
            title = { Text("People") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = {
                IconButton(onClick = onSearchEveryone) { Icon(Glyphs.Search, contentDescription = "Search everyone", modifier = Modifier.size(22.dp)) }
            },
        )
    }) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            item(key = "search-everyone") {
                Row(Modifier.fillMaxWidth().clickable(onClick = onSearchEveryone).padding(horizontal = 16.dp, vertical = 12.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Icon(Glyphs.Search, contentDescription = null, modifier = Modifier.size(20.dp))
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text("Search everyone", fontWeight = FontWeight.Medium)
                        Text("Find anyone across your networks and contacts", style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                HorizontalDivider()
            }
            s.error?.let { e -> item(key = "error") { Text(e, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) } }
            val n = s.count
            item(key = "header") {
                Text(
                    when {
                        s.clusters == null -> "Loading…"
                        n == 0 -> "No suggested merges right now."
                        n == 1 -> "1 suggested merge"
                        else -> "$n suggested merges"
                    },
                    fontWeight = if (n > 0) FontWeight.Medium else FontWeight.Normal,
                    color = if (n > 0) MaterialTheme.colorScheme.onSecondaryContainer else MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.fillMaxWidth()
                        .let { if (n > 0) it.background(MaterialTheme.colorScheme.secondaryContainer) else it }
                        .padding(horizontal = 16.dp, vertical = 10.dp),
                )
            }
            suggestionCards(s, api, onOpenPerson, onOpenGroup)
            item(key = "end") { Spacer(Modifier.size(16.dp)) }
        }
    }
}

/** The suggestion cards as list items: group cards, then person cards (people.md "Suggestions"). */
fun LazyListScope.suggestionCards(
    state: SuggestionsState,
    api: Api,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit,
) {
    items(state.groupCardList, key = { it.key }) { card ->
        val reasons = state.groups.filter { g -> g.conversations.size == 2 && g.conversations.all { c -> card.members.any { it.id == c.id } } }
            .map { it.reason }.filter { it.isNotBlank() }.distinct()
        ClusterCard(
            key = card.key,
            title = card.members.first().title.ifBlank { "Unnamed group" },
            reasons = reasons,
            members = card.members,
            memberId = { it.id },
            member = { c ->
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 4.dp)) {
                    Avatar(c.title, c.network, c.avatar, api, size = 36)
                    Column(Modifier.padding(start = 10.dp).weight(1f)) {
                        Text(c.title.ifBlank { "Unnamed group" }, fontWeight = FontWeight.Medium, maxLines = 1,
                            overflow = TextOverflow.Ellipsis, modifier = Modifier.clickable { onOpenGroup(c.id) })
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            NetworkIcon(c.network, 13)
                            Text("  " + listOf(networkLabel(c.network), memberActivity(c.lastActivityTs, 0, MinuteClock.now))
                                .filter { it.isNotBlank() }.joinToString(" · "),
                                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
                        }
                    }
                }
            },
            onMerge = { sel -> state.mergeGroups(api, card, sel) },
            onDismiss = { state.dismissGroups(api, card) },
            onSkip = { state.skipped += card.key },
        )
    }
    items(state.personCardList, key = { it.key }) { card ->
        val cluster = state.clusters.orEmpty().firstOrNull { "p:" + it.id == card.key }
        val details = state.clusters.orEmpty().flatMap { it.details }.associateBy { it.personId }
        ClusterCard(
            key = card.key,
            title = cluster?.title?.ifBlank { null } ?: card.members.first().displayName,
            reasons = cluster?.reasons.orEmpty(),
            members = card.members,
            memberId = { it.id },
            member = { p -> PersonCandidate(api, p, details[p.id], state.accountNames, onOpen = { onOpenPerson(p.id) }) },
            onMerge = { sel -> state.mergePersons(api, card, sel) },
            onDismiss = { state.dismissPersons(api, card) },
            onSkip = { state.skipped += card.key },
        )
    }
}

/**
 * One suggestion card: "<name> · N possible matches", the reasons, every member with a checkbox,
 * and Merge (two or more ticked), Dismiss and Skip.
 */
@Composable
fun <M> ClusterCard(
    key: String,
    title: String,
    reasons: List<String>,
    members: List<M>,
    memberId: (M) -> Long,
    member: @Composable (M) -> Unit,
    onMerge: (CardSelection) -> Unit,
    onDismiss: () -> Unit,
    onSkip: () -> Unit,
) {
    val ids = members.map(memberId)
    var selection by remember(key) { mutableStateOf(CardSelection(ids)) }
    val sel = selection.reconcile(ids)
    Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
        Column(Modifier.padding(vertical = 6.dp)) {
            Text(cardHeader(title, members.size), fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 2.dp))
            if (reasons.isNotEmpty()) Text(reasons.joinToString(" · "), style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(horizontal = 12.dp))
            for (m in members) {
                val id = memberId(m)
                Row(Modifier.fillMaxWidth().clickable { selection = sel.toggle(id) }.padding(end = 8.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(checked = id in sel.ticked, onCheckedChange = { selection = sel.toggle(id) })
                    Column(Modifier.weight(1f)) { member(m) }
                }
            }
            Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Button(enabled = sel.canMerge, onClick = { onMerge(sel); selection = CardSelection(sel.rest) }) {
                    Text(if (sel.chosen.size > 1) "Merge ${sel.chosen.size}" else "Merge")
                }
                TextButton(onClick = onDismiss) { Text("Dismiss") }
                Spacer(Modifier.weight(1f))
                TextButton(onClick = onSkip) { Text("Skip") }
            }
        }
    }
}

/**
 * One candidate person: picture, name, and one line per network with its glyph and the detail that
 * identifies it there, then when it was last active (people.md "Suggestions").
 */
@Composable
fun PersonCandidate(api: Api, p: PersonSummary, detail: MemberDetail?, accountNames: Map<String, String>, onOpen: () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 4.dp)) {
        Avatar(p.displayName, p.networks.firstOrNull { !it.endsWith("contacts") } ?: p.networks.firstOrNull() ?: "", p.avatar, api, size = 36)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(p.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.clickable(onClick = onOpen))
            for (row in identityRows(p.identities).take(4)) {
                val ids = row.identities.map { it.id }.toSet()
                val names = detail?.accounts.orEmpty().filter { it.identityId in ids }.mapNotNull { accountNames[it.accountId] }
                val what = identityDetail(row.network, row.identities, names)
                val name = row.name.takeIf { it.isNotBlank() && it != p.displayName && it != what }
                val line = listOfNotNull(name, what.ifBlank { null }).joinToString(" · ").ifBlank { networkLabel(row.network) }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    NetworkIcon(row.network, 13)
                    Text("  $line", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            val activity = memberActivity(p.lastActivityTs, detail?.messages ?: 0, MinuteClock.now)
            if (activity.isNotBlank()) Text(activity, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            // A directory person has no chat: say how it is known instead (directory.md "Provenance").
            if (p.tier == "directory") {
                val known = p.identities.mapNotNull { provenanceText(it.sources, it.network) }.distinct()
                if (known.isNotEmpty()) Text(known.joinToString(" · "), style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}
