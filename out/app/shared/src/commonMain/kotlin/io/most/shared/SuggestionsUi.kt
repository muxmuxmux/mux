package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

// The person and group suggestion cards (views.md "Merge suggestions page").

/** The person cards of the core's clusters. */
fun personCards(clusters: List<ClusterView>): List<SuggestionCard<PersonSummary>> =
    clusters.filter { it.persons.size >= 2 }.map { SuggestionCard("p:" + it.id, it.persons) }

private fun SuggestionCard<PersonSummary>.reviewIdentities(): Map<Long, List<Long>> =
    members.associate { person -> person.id to person.identities.map { it.id }.sorted() }

private fun SuggestionCard<PersonSummary>.reviewRefs(): Map<Long, ContactMergeRef> =
    members.flatMap { it.identities }.associate { it.id to ContactMergeRef(it.network, it.nativeId) }

internal data class PersonMergeConfirmation(val card: SuggestionCard<PersonSummary>, val selection: CardSelection)

private data class PersonMergeSeat(val personId: Long, val refs: Map<Long, ContactMergeRef>)

private fun PersonSummary.mergeSeat() = PersonMergeSeat(id,
    identities.associate { it.id to ContactMergeRef(it.network, it.nativeId) })

/**
 * The open person clusters and group suggestions, kept current from the core's events, with the
 * cards that stay after a merge. Shared by the People page
 * and the Suggestions route.
 */
class SuggestionsState internal constructor(
    private val scope: CoroutineScope,
    private val profileId: String,
    activeProfileId: String = profileId,
    incognito: Boolean = false,
    private val scopeIsCurrent: () -> Boolean = { true },
) {
    private val readScope = SuggestionScope(profileId, activeProfileId, incognito)
    var clusters by mutableStateOf<List<ClusterView>?>(null)
        internal set
    private var loadedGroupCards by mutableStateOf<List<GroupSuggestionCard>>(emptyList())
    private var groupsLoaded by mutableStateOf(false)
    internal var peopleActionsReady by mutableStateOf(true)
        private set
    internal var groupActionsReady by mutableStateOf(true)
        private set
    internal var loading by mutableStateOf(true)
        private set
    private var initialReadSettled by mutableStateOf(false)
    internal val initialLoading: Boolean get() = !initialReadSettled && !haveBothSections
    internal val haveBothSections: Boolean get() = clusters != null && groupsLoaded
    private var actionError by mutableStateOf<String?>(null)
    private var readError by mutableStateOf<String?>(null)
    val error: String? get() = actionError ?: readError
    private var continuations by mutableStateOf<List<PersonCardContinuation>>(emptyList())
    private var undoContinuations: List<PersonCardContinuation>? = null
    private val mergingPersonSeats = mutableStateMapOf<String, Set<PersonMergeSeat>>()
    private var mergedPersonSeats by mutableStateOf<Set<PersonMergeSeat>>(emptySet())
    private var dismissedPersonCards by mutableStateOf<Set<String>>(emptySet())
    private var peopleChangeRevision = 0L
    private var pendingGroupPairs by mutableStateOf<Set<String>>(emptySet())
    private var acceptedGroupPairs by mutableStateOf<Set<String>>(emptySet())
    private var groupChangeRevision = 0L
    /** Cards taken away at once by Merge or Dismiss while saving; restored if saving fails. */
    internal val pendingRemoval = mutableStateListOf<String>()
    /** The latest card merge or dismiss that Undo can reverse (views.md "Merge suggestions page"). */
    var lastUndo by mutableStateOf<SuggestionUndo?>(null)
        internal set
    /** True for half a second after the shown cards change, so a tap never lands on a moved card. */
    var tapGuard by mutableStateOf(false)
        internal set
    internal var groupReview by mutableStateOf<GroupMergeReview?>(null)
        private set
    internal var personMergeConfirmation by mutableStateOf<PersonMergeConfirmation?>(null)
        private set
    internal var alreadyLinkedPerson by mutableStateOf<PersonMergeConfirmation?>(null)
        private set
    internal var mergingGroups by mutableStateOf(false)
        private set
    internal var groupReviewError by mutableStateOf<String?>(null)
        private set
    internal var recalculating by mutableStateOf(false)
        private set
    internal var recalculationError by mutableStateOf<String?>(null)
        private set
    internal val refresh = Channel<Unit>(CONFLATED)
    private val reloadLock = Mutex()

    val personCardList: List<SuggestionCard<PersonSummary>>
        get() {
            val cards = continuePersonCards(clusters.orEmpty(), continuations, pendingRemoval.toSet() + dismissedPersonCards)
            if (mergingPersonSeats.isEmpty() && mergedPersonSeats.isEmpty()) return cards
            val selected = mergingPersonSeats.values.flatten().toSet() + mergedPersonSeats
            return cards.mapNotNull { card ->
                val members = card.members.filterNot { it.mergeSeat() in selected }
                card.copy(members = members).takeIf { members.size >= 2 }
            }
        }
    internal fun mergingPersonCard(key: String) = key in mergingPersonSeats
    internal val groupCardList: List<GroupSuggestionCard>
        get() {
            val hidden = pendingGroupPairs + acceptedGroupPairs
            return if (hidden.isEmpty()) loadedGroupCards
            else groupCards(loadedGroupCards.flatMap { it.pairs }.filterNot { it.id in hidden })
        }

    /** The number of open cards. */
    val count: Int get() = personCardList.size + groupCardList.size

    internal fun loaded(c: List<ClusterView>, g: List<GroupSuggestionView>) {
        clusters = c
        loadedGroupCards = groupCards(g)
        groupsLoaded = true
        initialReadSettled = true
        peopleActionsReady = true
        groupActionsReady = true
        loading = false
        readError = null
    }

    internal fun seed(api: Api) {
        api.suggestionReads.cachedPeople(readScope)?.let { clusters = it; peopleActionsReady = false }
        api.suggestionReads.cachedGroups(readScope)?.let {
            loadedGroupCards = groupCards(it)
            groupsLoaded = true
            groupActionsReady = false
        }
    }

    internal fun requestRecalculation() {
        if (!scopeIsCurrent() || recalculating) return
        recalculating = true
        recalculationError = null
        refresh.trySend(Unit)
    }

    internal suspend fun watchRefreshes(api: Api) = coroutineScope {
        launch(start = CoroutineStart.UNDISPATCHED) {
            api.suggestionReads.refreshRevision.drop(1).collect { refresh.trySend(Unit) }
        }
        reload(api)
        refresh.receiveAsFlow().collect {
            if (!recalculating) {
                delay(300)
                refresh.tryReceive()
            }
            reload(api)
        }
    }

    // Refreshes share one order, so a read started before Undo cannot replace a restored card.
    internal suspend fun reload(api: Api) = reloadLock.withLock {
        if (!scopeIsCurrent()) return@withLock
        val force = recalculating
        loading = true
        try {
            if (force) {
                api.recalculateSuggestions(profileId)
                api.suggestionReads.invalidate()
            }
            suspend fun <T> read(part: suspend () -> List<T>?, show: (List<T>) -> Unit): String? = try {
                val rows = part()
                if (rows != null && scopeIsCurrent()) show(rows)
                null
            } catch (e: Exception) {
                e.rethrowCancellation()
                e.message ?: "Couldn’t load suggestions."
            }
            val failures = coroutineScope {
                val people = async {
                    val revision = peopleChangeRevision
                    read({ api.suggestionReads.people(api, readScope) }) {
                        clusters = it
                        if (revision == peopleChangeRevision) {
                            mergedPersonSeats = emptySet()
                            dismissedPersonCards = emptySet()
                        }
                        peopleActionsReady = true
                    }
                }
                val groups = async {
                    val revision = groupChangeRevision
                    read({ api.suggestionReads.groups(api, readScope) }) {
                        loadedGroupCards = groupCards(it)
                        if (revision == groupChangeRevision) acceptedGroupPairs = emptySet()
                        groupsLoaded = true
                        groupActionsReady = true
                    }
                }
                listOfNotNull(people.await(), groups.await())
            }
            if (force) recalculationError = failures.firstOrNull()
            else readError = failures.firstOrNull()
        } catch (e: Exception) {
            e.rethrowCancellation()
            if (force) recalculationError = e.message ?: "Couldn’t recalculate suggestions."
            else readError = e.message ?: "Couldn’t load suggestions."
        } finally {
            if (haveBothSections || readError != null || recalculationError != null) initialReadSettled = true
            if (force) recalculating = false
            loading = false
        }
    }

    private suspend fun reloadAfterChange(api: Api) {
        if (!scopeIsCurrent()) return
        api.suggestionReads.invalidate()
        reload(api)
    }

    internal fun canOpenPerson() = peopleActionsReady && scopeIsCurrent()
    internal fun canOpenGroup() = groupActionsReady && scopeIsCurrent()

    /**
     * Merges the ticked members of a person card; the rest stay as a card while two or more
     * remain. The card leaves at once and comes back in its place if saving fails.
     */
    fun mergePersons(api: Api, card: SuggestionCard<PersonSummary>, sel: CardSelection) =
        mergePersons(api, card, sel, confirmReviewed = false)

    internal fun closePersonMerge() { personMergeConfirmation = null }

    internal fun confirmPersonMerge(api: Api) {
        val review = personMergeConfirmation ?: return
        closePersonMerge()
        mergePersons(api, review.card, review.selection, confirmReviewed = true)
    }

    internal fun openAlreadyLinkedPerson(api: Api, onOpen: (Long) -> Unit) {
        if (!canOpenPerson()) return
        val linked = alreadyLinkedPerson ?: return
        alreadyLinkedPerson = null
        scope.launch {
            try {
                val result = api.reviewMergeCluster(linked.selection.chosen, emptyList(), profileId,
                    linked.card.reviewIdentities(), linked.card.reviewRefs(), checkLinkedOnly = true)
                if (result.alreadyLinked && scopeIsCurrent()) onOpen(result.personId)
            } catch (e: Exception) {
                e.rethrowCancellation()
                reloadAfterChange(api)
                actionError = "The linked contact changed. Review the refreshed list."
            }
        }
    }

    private fun mergePersons(api: Api, card: SuggestionCard<PersonSummary>, sel: CardSelection, confirmReviewed: Boolean) {
        if (!canOpenPerson() || !sel.canMerge || sel.members != card.members.map { it.id } || card.key in pendingRemoval) return
        val expected = card.reviewIdentities()
        val refs = card.reviewRefs()
        val current = personCardList.firstOrNull { it.key == card.key }
        if (current == null || current.reviewIdentities() != expected || current.reviewRefs() != refs) {
            refresh.trySend(Unit)
            return
        }
        alreadyLinkedPerson = null
        actionError = null
        val selectedSeats = card.members.filter { it.id in sel.chosen && it.identities.isNotEmpty() }
            .mapTo(HashSet(), PersonSummary::mergeSeat)
        mergingPersonSeats[card.key] = selectedSeats
        pendingRemoval += card.key
        scope.launch {
            var removalPending = true
            try {
                val result = api.reviewMergeCluster(sel.chosen, sel.rest, profileId, expected, refs, confirmReviewed)
                peopleChangeRevision++
                mergedPersonSeats = mergedPersonSeats + selectedSeats
                mergingPersonSeats.remove(card.key)
                if (result.alreadyLinked) {
                    refreshChangedPersonCard(api, card.key)
                    alreadyLinkedPerson = PersonMergeConfirmation(card, sel)
                    return@launch
                }
                undoContinuations = continuations
                val prior = continuations.firstOrNull { it.key == card.key }
                val next = PersonCardContinuation(card.key, prior?.removed.orEmpty() + sel.chosen,
                    card.members.filter { it.id in sel.rest }, result.personId, result.overflowPersonIds.toSet(), card.members.size)
                continuations = continuations.filterNot { it.key == card.key } + next
                lastUndo = SuggestionUndo("Merged ${sel.chosen.size} contacts", result.undo).takeIf { result.undo.isNotEmpty() }
                pendingRemoval -= card.key
                removalPending = false
                reloadAfterChange(api)
            } catch (e: Exception) {
                e.rethrowCancellation()
                when ((e as? CoreError)?.code) {
                    "suggestion_changed" -> {
                        refreshChangedPersonCard(api, card.key)
                        actionError = "The selected contacts changed. Review the refreshed list."
                    }
                    "confirm_reviewed_contacts" -> personMergeConfirmation = PersonMergeConfirmation(card, sel)
                    "contacts_kept_apart" -> actionError = "Some selected contacts were split on this device. Choose other contacts, or use Merge with… in a contact profile to edit those links."
                    "contacts_outside_profile" -> {
                        refreshChangedPersonCard(api, card.key)
                        actionError = "The selected contacts aren’t fully available in this profile. Suggestions refreshed."
                    }
                    else -> actionError = "Couldn’t merge the selected contacts."
                }
            } finally {
                if (removalPending) {
                    mergingPersonSeats.remove(card.key)
                    pendingRemoval -= card.key
                }
            }
        }
    }

    private suspend fun refreshChangedPersonCard(api: Api, key: String) {
        continuations = continuations.filterNot { it.key == key }
        clusters = clusters?.filterNot { "p:" + it.id == key }
        reloadAfterChange(api)
    }

    /** Dismisses the rest of a person card: every member against every other, at once, restored if it fails. */
    fun dismissPersons(api: Api, card: SuggestionCard<PersonSummary>) {
        if (!canOpenPerson() || card.key in pendingRemoval) return
        val current = personCardList.firstOrNull { it.key == card.key }
        if (current == null || current.reviewIdentities() != card.reviewIdentities() || current.reviewRefs() != card.reviewRefs()) {
            refresh.trySend(Unit)
            return
        }
        actionError = null
        pendingRemoval += card.key
        scope.launch {
            var removalPending = true
            try {
                val undo = api.dismissCluster(card.members.map { it.id })
                peopleChangeRevision++
                dismissedPersonCards = dismissedPersonCards + card.key
                undoContinuations = continuations
                continuations = continuations.map {
                    if (it.key == card.key) it.copy(residual = emptyList(), overflow = emptySet()) else it
                }
                lastUndo = SuggestionUndo("Suggestion dismissed", undo).takeIf { undo.isNotEmpty() }
                pendingRemoval -= card.key
                removalPending = false
                reloadAfterChange(api)
            } catch (e: Exception) {
                e.rethrowCancellation()
                actionError = "Couldn’t dismiss. The suggestion is back."
            } finally {
                if (removalPending) pendingRemoval -= card.key
            }
        }
    }

    /** Reverses the latest card merge or dismiss. */
    fun undoLast(api: Api) {
        if (!scopeIsCurrent()) return
        val undo = lastUndo ?: return
        lastUndo = null
        actionError = null
        scope.launch {
            try {
                api.undoPeopleOps(undo.ops)
                undoContinuations?.let { continuations = it }
                undoContinuations = null
                peopleChangeRevision++
                reloadAfterChange(api)
            } catch (e: Exception) {
                e.rethrowCancellation()
                lastUndo = undo
                actionError = e.message ?: "Couldn’t undo."
            }
        }
    }

    internal fun reviewGroups(review: GroupMergeReview) {
        if (!canOpenGroup() || mergingGroups) return
        groupReview = review
        groupReviewError = null
    }

    internal fun closeGroupReview() {
        if (!mergingGroups) groupReview = null
    }

    internal fun confirmGroupMerge(api: Api) {
        val review = groupReview ?: return
        if (!canOpenGroup() || mergingGroups) return
        val pairs = (review.suggestionIds + review.dismissSuggestionIds).toSet()
        if (pairs.any { it in pendingGroupPairs }) return
        mergingGroups = true
        pendingGroupPairs = pendingGroupPairs + pairs
        groupReviewError = null
        scope.launch {
            try {
                api.mergeGroupSuggestions(profileId, review)
                groupChangeRevision++
                acceptedGroupPairs = acceptedGroupPairs + pairs
                groupReview = null
            } catch (e: Exception) {
                e.rethrowCancellation()
                groupReviewError = e.message ?: "Couldn’t merge the selected groups."
            } finally {
                pendingGroupPairs = pendingGroupPairs - pairs
                mergingGroups = false
                reloadAfterChange(api)
            }
        }
    }

    /** Dismisses the displayed pair suggestions in this card. */
    internal fun dismissGroups(api: Api, card: GroupSuggestionCard) {
        if (!canOpenGroup() || groupCardList.none { it.key == card.key && it.pairs == card.pairs }) return
        val pairs = card.pairs.mapTo(HashSet()) { it.id }
        pendingGroupPairs = pendingGroupPairs + pairs
        actionError = null
        scope.launch {
            try {
                for (pair in card.pairs) {
                    api.dismissGroupSuggestion(pair.id, profileId)
                    groupChangeRevision++
                    acceptedGroupPairs = acceptedGroupPairs + pair.id
                    api.suggestionReads.invalidate()
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                actionError = e.message ?: "Couldn’t dismiss the selected groups."
            } finally {
                pendingGroupPairs = pendingGroupPairs - pairs
                reloadAfterChange(api)
            }
        }
    }
}

@Composable
fun rememberSuggestions(api: Api): SuggestionsState {
    val scope = rememberCoroutineScope()
    val profiles = LocalProfiles.current
    val readScope = profiles.suggestionScope()
    val profileReady = profiles?.loaded != false
    val accessRevision by api.suggestionReads.accessRevision.collectAsState()
    val s = remember(api, readScope, profileReady, accessRevision) {
        val revision = accessRevision
        SuggestionsState(scope, readScope.profileId, readScope.activeProfileId, readScope.incognito) {
            profileReady && api.suggestionReads.accessRevision.value == revision && profiles.suggestionScope() == readScope
        }.also { state ->
            if (profileReady) state.seed(api)
        }
    }
    LaunchedEffect(s, profileReady) {
        if (profileReady) s.watchRefreshes(api)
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
    var showDismissed by rememberSaveable { mutableStateOf(false) }
    if (showDismissed) {
        DismissedSuggestionsScreen(api, onBack = { showDismissed = false }, onOpenPerson, onOpenGroup)
        return
    }
    GroupMergeReviewDialog(s, api)
    PersonMergeReviewDialog(s, api)
    SuggestionTapGuard(s)
    Scaffold(snackbarHost = { SuggestionUndoBar(s, api) }, topBar = {
        TopAppBar(
            title = { Text("Merge suggestions") },
            navigationIcon = { BackIconButton(onBack) },
            actions = { SuggestionActions(s, api, onShowDismissed = { showDismissed = true }) },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            PhoneContactsCard(showWhenOn = false)
            SuggestionRecalculationStatus(s)
            SuggestionAlreadyLinked(s, api, onOpenPerson)
            s.error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            SuggestionList(s, api, onOpenPerson, onOpenGroup)
        }
    }
}

/** Merge suggestions opened from Settings and the inbox. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PeoplePage(
    api: Api,
    onBack: () -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit,
) {
    val s = rememberSuggestions(api)
    var showDismissed by rememberSaveable { mutableStateOf(false) }
    if (showDismissed) {
        DismissedSuggestionsScreen(api, onBack = { showDismissed = false }, onOpenPerson, onOpenGroup)
        return
    }
    GroupMergeReviewDialog(s, api)
    PersonMergeReviewDialog(s, api)
    SuggestionTapGuard(s)
    Scaffold(snackbarHost = { SuggestionUndoBar(s, api) }, topBar = {
        TopAppBar(
            title = { Text("Merge suggestions") },
            navigationIcon = { IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = { SuggestionActions(s, api, onShowDismissed = { showDismissed = true }) },
        )
    }) { padding ->
        SuggestionList(s, api, onOpenPerson, onOpenGroup, Modifier.padding(padding), showHeader = true)
    }
}

@Composable
private fun SuggestionList(
    state: SuggestionsState,
    api: Api,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit,
    modifier: Modifier = Modifier,
    showHeader: Boolean = false,
) {
    val accountNames = suggestionAccountNames()
    // The keyed lazy list keeps its visible anchor across data refreshes and drops it across scopes.
    key(state) {
        LazyColumn(modifier.fillMaxSize(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (showHeader) {
                if (state.recalculating || state.recalculationError != null) {
                    item(key = "recalculation") { SuggestionRecalculationStatus(state) }
                }
                state.error?.let { error ->
                    item(key = "error") {
                        Text(error, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp))
                    }
                }
                if (state.alreadyLinkedPerson != null) {
                    item(key = "already-linked") { SuggestionAlreadyLinked(state, api, onOpenPerson) }
                }
            }
            val count = state.count
            val heading = when {
                count == 0 && state.initialLoading -> "Loading…"
                count == 0 && state.haveBothSections && state.error == null -> "No suggested merges right now."
                showHeader && count == 1 -> "1 suggested merge"
                showHeader && count > 1 -> "$count suggested merges"
                else -> null
            }
            if (heading != null) item(key = "header") {
                Text(
                    heading,
                    fontWeight = if (count > 0) FontWeight.Medium else FontWeight.Normal,
                    color = if (count > 0) MaterialTheme.colorScheme.onSecondaryContainer else MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.fillMaxWidth()
                        .let { if (count > 0) it.background(MaterialTheme.colorScheme.secondaryContainer) else it }
                        .padding(horizontal = 16.dp, vertical = 10.dp),
                )
            }
            suggestionCards(state, api, accountNames, onOpenPerson, onOpenGroup)
            item(key = "end") { Spacer(Modifier.size(16.dp)) }
        }
    }
}

@Composable
private fun suggestionAccountNames(): Map<String, String> {
    val accounts = LocalAccounts.current
    return remember(accounts) { accounts.associate { it.id to it.remoteName } }
}

@Composable
private fun SuggestionRecalculationStatus(state: SuggestionsState) {
    if (state.recalculating) {
        Row(
            Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
            Text("Recalculating suggestions…", style = MaterialTheme.typography.bodyMedium)
        }
    }
    state.recalculationError?.let {
        Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp))
    }
}

/** The suggestion cards as list items: group cards, then person cards (people.md "Suggestions"). */
/** At most this many suggestion cards show at once (views.md "Merge suggestions page"). */
const val VisibleSuggestionCards = 4

/** The cards on screen, in order (group cards first), and how many more wait. Display only. */
data class VisibleSuggestions<G, P>(val groups: List<G>, val persons: List<P>, val more: Int)

fun <G, P> visibleSuggestionCards(groups: List<G>, persons: List<P>, limit: Int = VisibleSuggestionCards): VisibleSuggestions<G, P> {
    val shownGroups = groups.take(limit)
    val shownPersons = persons.take(limit - shownGroups.size)
    return VisibleSuggestions(shownGroups, shownPersons, groups.size + persons.size - shownGroups.size - shownPersons.size)
}

/** The line under the shown cards: "1 more suggestion", "6 more suggestions". */
fun moreSuggestionsLine(more: Int): String = "$more more ${if (more == 1) "suggestion" else "suggestions"}"

private fun LazyListScope.suggestionCards(
    state: SuggestionsState,
    api: Api,
    accountNames: Map<String, String>,
    onOpenPerson: (Long) -> Unit,
    onOpenGroup: (Long) -> Unit,
) {
    // Up to 4 at a time; the next moves up when one is merged or dismissed.
    val visible = visibleSuggestionCards(state.groupCardList, state.personCardList)
    items(visible.groups, key = { it.key }) { card ->
        ClusterCard(
            key = card.key,
            heading = card.heading,
            reasons = card.evidence,
            members = card.members,
            memberId = { it.id },
            member = { c -> GroupCandidate(api, c, onOpen = if (state.groupActionsReady) ({
                if (state.canOpenGroup()) onOpenGroup(c.id)
            }) else null) },
            onMerge = { selection -> if (!state.tapGuard) card.review(selection)?.let(state::reviewGroups) },
            onDismiss = { if (!state.tapGuard) state.dismissGroups(api, card) },
            canMerge = { card.review(it) != null },
            review = true,
            actionsEnabled = state.groupActionsReady,
        )
    }
    val clusters = state.clusters.orEmpty()
    val details = if (visible.persons.isEmpty()) emptyMap() else clusters.asSequence()
        .flatMap { it.details.asSequence() }.associateBy { it.personId }
    items(visible.persons, key = { it.key }) { card ->
        val cluster = clusters.firstOrNull { "p:" + it.id == card.key }
        ClusterCard(
            key = card.key,
            heading = cardHeader(cluster?.title?.ifBlank { null } ?: card.members.first().displayName, card.members.size),
            reasons = cluster?.reasons.orEmpty(),
            members = card.members,
            memberId = { it.id },
            member = { p -> PersonCandidate(api, p, details[p.id], accountNames,
                onOpen = if (state.peopleActionsReady) ({ if (state.canOpenPerson()) onOpenPerson(p.id) }) else null) },
            onMerge = { sel -> if (!state.tapGuard) state.mergePersons(api, card, sel) },
            merging = state.mergingPersonCard(card.key),
            onDismiss = { if (!state.tapGuard) state.dismissPersons(api, card) },
            actionsEnabled = state.peopleActionsReady,
        )
    }
    if (visible.more > 0) item(key = "more-suggestions") {
        Text(moreSuggestionsLine(visible.more), style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
    }
}

@Composable
internal fun GroupCandidate(api: Api, conversation: Conversation, onOpen: (() -> Unit)? = null) {
    val accounts = LocalAccounts.current
    val account = accounts.firstOrNull { it.id == conversation.accountId }
    val label = account?.prefs?.label?.takeIf { it.isNotBlank() }
        ?: account?.remoteName?.takeIf { it.isNotBlank() && accounts.count { a -> a.network == conversation.network } > 1 }
        ?: accountLabel(accounts, conversation.accountId)
    val detail = listOfNotNull(
        networkLabel(conversation.network),
        label,
        memberActivity(conversation.lastActivityTs, 0, MinuteClock.now).ifBlank { null },
    ).distinct().joinToString(" · ")
    val title = conversation.title.ifBlank { "Unnamed group" }
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 4.dp)) {
        if (conversation.avatar.isBlank()) PrioritizeAvatar(api, null, conversation.id)
        Avatar(title, conversation.network, conversation.avatar, api, size = 36)
        Column(Modifier.padding(start = 10.dp).weight(1f)) {
            Text(title, fontWeight = FontWeight.Medium, maxLines = 2, overflow = TextOverflow.Ellipsis,
                modifier = if (onOpen == null) Modifier else Modifier.clickable(onClick = onOpen))
            Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
    }
}

@Composable
private fun SuggestionAlreadyLinked(state: SuggestionsState, api: Api, onOpen: (Long) -> Unit) {
    if (state.alreadyLinkedPerson == null) return
    Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text("These identities are already linked in one contact.")
        TextButton(onClick = { state.openAlreadyLinkedPerson(api, onOpen) }) { Text("Open linked contact") }
    }
}

@Composable
private fun PersonMergeReviewDialog(state: SuggestionsState, api: Api) {
    val review = state.personMergeConfirmation ?: return
    val people = review.card.members.filter { it.id in review.selection.chosen }
    val accountNames = suggestionAccountNames()
    AlertDialog(
        onDismissRequest = state::closePersonMerge,
        title = { Text("Merge ${people.size} contacts?") },
        text = {
            Column(
                Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text("Some of these matches were reviewed before. Linking them changes this contact across profiles. You can undo the merge.")
                people.forEach { PersonCandidate(api, it, null, accountNames, onOpen = null) }
            }
        },
        confirmButton = {
            TextButton(onClick = { state.confirmPersonMerge(api) }) { Text("Merge contacts") }
        },
        dismissButton = {
            TextButton(onClick = state::closePersonMerge) { Text("Cancel") }
        },
    )
}

@Composable
private fun GroupMergeReviewDialog(state: SuggestionsState, api: Api) {
    val review = state.groupReview ?: return
    GroupMergeReviewDialog(api, review.conversations, state.mergingGroups, state.groupReviewError,
        onDismiss = state::closeGroupReview, onConfirm = { state.confirmGroupMerge(api) },
        leavesUncheckedApart = review.dismissSuggestionIds.isNotEmpty())
}

@Composable
internal fun GroupMergeReviewDialog(
    api: Api,
    conversations: List<Conversation>,
    merging: Boolean,
    error: String?,
    onDismiss: () -> Unit,
    onConfirm: () -> Unit,
    leavesUncheckedApart: Boolean = false,
) {
    AlertDialog(
        onDismissRequest = { if (!merging) onDismiss() },
        title = { Text("Merge ${conversations.size} groups?") },
        text = {
            Column(
                Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text("This changes how the conversations appear in mux. Each original chat stays on its network.")
                conversations.forEach { GroupCandidate(api, it) }
                if (leavesUncheckedApart) {
                    Text("Unchecked chats will stay separate and won’t be suggested against this merged group again.")
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = {
            TextButton(enabled = !merging, onClick = onConfirm) {
                Text(if (merging) "Merging…" else "Merge groups")
            }
        },
        dismissButton = {
            TextButton(enabled = !merging, onClick = onDismiss) { Text("Cancel") }
        },
    )
}

/**
 * An open card offers Merge and Dismiss. Larger cards let the user choose which members to merge.
 */
@Composable
fun <M> ClusterCard(
    key: String,
    heading: String,
    reasons: List<String>,
    members: List<M>,
    memberId: (M) -> Long,
    member: @Composable (M) -> Unit,
    onMerge: (CardSelection) -> Unit,
    onDismiss: (() -> Unit)?,
    canMerge: (CardSelection) -> Boolean = { it.canMerge },
    review: Boolean = false,
    merging: Boolean = false,
    unavailableReason: String = "Choose groups supported by the same suggestion.",
    /** False briefly after the shown cards change, so a tap never lands on a card that moved. */
    actionsEnabled: Boolean = true,
) {
    val ids = members.map(memberId)
    var selection by remember(key) { mutableStateOf(CardSelection(ids)) }
    val sel = selection.reconcile(ids)
    val ready = canMerge(sel)
    Card(Modifier.fillMaxWidth().padding(horizontal = 12.dp)) {
        Column(Modifier.padding(vertical = 6.dp)) {
            Text(heading, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 2.dp))
            if (reasons.isNotEmpty()) Text(reasons.joinToString(" · "), style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(horizontal = 12.dp))
            for (m in members) {
                val id = memberId(m)
                val rowModifier = if (sel.showsCheckboxes) {
                    Modifier.clickable(enabled = !merging) { selection = sel.toggle(id) }.padding(end = 8.dp)
                } else Modifier.padding(horizontal = 12.dp)
                Row(Modifier.fillMaxWidth().then(rowModifier), verticalAlignment = Alignment.CenterVertically) {
                    if (sel.showsCheckboxes) {
                        Checkbox(checked = id in sel.ticked, enabled = !merging, onCheckedChange = { selection = sel.toggle(id) })
                    }
                    Column(Modifier.weight(1f)) { member(m) }
                }
            }
            if (sel.canMerge && !ready) Text(unavailableReason,
                style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 12.dp))
            Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.CenterVertically) {
                Button(enabled = ready && !merging && actionsEnabled, onClick = { onMerge(sel) }) {
                    Text(when {
                        merging -> "Merging…"
                        review -> "Review merge"
                        sel.showsCheckboxes && sel.chosen.size > 1 -> "Merge ${sel.chosen.size}"
                        else -> "Merge"
                    })
                }
                Spacer(Modifier.weight(1f))
                if (onDismiss != null) TextButton(onClick = onDismiss, enabled = !merging && actionsEnabled) { Text("Dismiss") }
            }
        }
    }
}

/**
 * One candidate person: picture, name, and one line per network with its glyph and the detail that
 * identifies it there, then when it was last active (people.md "Suggestions").
 */
@Composable
fun PersonCandidate(api: Api, p: PersonSummary, detail: MemberDetail?, accountNames: Map<String, String>, onOpen: (() -> Unit)?) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 4.dp)) {
        if (onOpen != null && p.avatar.isBlank()) PrioritizeAvatar(api, p.id)
        Avatar(p.displayName, p.networks.firstOrNull { !it.endsWith("contacts") } ?: p.networks.firstOrNull() ?: "", p.avatar, api, size = 36)
        Spacer(Modifier.width(10.dp))
        Column(Modifier.weight(1f)) {
            Text(p.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = if (onOpen == null) Modifier else Modifier.clickable(onClick = onOpen))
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

/** A card merge or dismiss Undo can reverse: its message and the ops it wrote. */
data class SuggestionUndo(val message: String, val ops: List<String>)

/** How long the Undo bar stays after a merge or dismiss. */
const val SuggestionUndoMillis = 10_000L

/** How long the cards ignore taps after the shown cards change. */
const val SuggestionTapGuardMillis = 500L

/** The keys of the cards on screen, in order: a change of this list starts the tap guard. */
fun shownSuggestionKeys(state: SuggestionsState): List<String> {
    val visible = visibleSuggestionCards(state.groupCardList, state.personCardList)
    return visible.groups.map { it.key } + visible.persons.map { it.key }
}

/** Turns on the tap guard for half a second whenever the shown cards change. */
@Composable
fun SuggestionTapGuard(state: SuggestionsState) {
    val keys = shownSuggestionKeys(state)
    var first by remember(state) { mutableStateOf(true) }
    val previous = remember(state) { mutableStateOf(keys) }
    LaunchedEffect(state, keys) {
        if (first) { first = false; return@LaunchedEffect }
        val old = previous.value
        previous.value = keys
        // Initial rows and value-only updates leave the controls immediately available.
        if (old.isNotEmpty()) state.tapGuard = true
        delay(SuggestionTapGuardMillis)
        state.tapGuard = false
    }
}

/** The floating Undo bar above the bottom of the page, for about ten seconds after a merge or dismiss. */
@Composable
fun SuggestionUndoBar(state: SuggestionsState, api: Api, modifier: Modifier = Modifier) {
    val undo = state.lastUndo ?: return
    LaunchedEffect(undo) {
        delay(SuggestionUndoMillis)
        if (state.lastUndo == undo) state.lastUndo = null
    }
    androidx.compose.material3.Snackbar(
        modifier = modifier.padding(12.dp),
        action = { TextButton(onClick = { state.undoLast(api) }) { Text("Undo") } },
    ) { Text(undo.message) }
}

