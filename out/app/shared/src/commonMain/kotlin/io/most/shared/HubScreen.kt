package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.animation.Crossfade
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.layout.layout
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.snapshots.Snapshot
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.filterNotNull
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.pullToRefresh
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/**
 * The hub list: one row per thread (views.md). Person rows merge all of a person's 1:1 channels;
 * pinned rows come first in the user's order, the rest by last activity.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun HubScreen(
    api: Api,
    onOpenThread: (Thread, List<String>, List<String>) -> Unit,
    onOpenConversation: (Conversation) -> Unit,
    onOpenScheduled: (Conversation, Long) -> Unit,
    onOpenPerson: (Long) -> Unit,
    onOpenContactChat: (Long) -> Unit,
    onAccounts: () -> Unit,
    onChangelog: () -> Unit,
    /** The rail's + in edit mode: New label opens the Labels screen (views.md "Channel rail"). */
    onLabels: () -> Unit = {},
    onEditPerson: (Long) -> Unit,
    onOpenSearchChat: (Screen) -> Unit = {},
    onOpenInboxSearch: (Screen.HubChannel) -> Unit,
    onDismissInboxSearch: (() -> Unit)? = null,
    onOpenFollowUp: (Long) -> Unit = {},
    onEditGroup: (Long) -> Unit,
    /** Settings, the home of everything that is not a quick action (views.md "Settings"). */
    onSettings: () -> Unit = {},
    /** Opens the merge suggestion cards (views.md "Top bar"). */
    onSuggestions: () -> Unit = {},
    /** Opens Connect (views.md "Connect"): the top bar's Connect button. */
    onConnect: (() -> Unit)? = null,
    onOpenPhotos: (Long, String) -> Unit,
    chrome: HubChrome = rememberHubChrome(api),
    /** The very bottom of the channel rail, below "+" (the profile switcher). */
    railBottomContent: @Composable ColumnScope.() -> Unit = {},
    /** Opens a destination of the rail's top section: Map or Graph (views.md "Channel rail"). */
    onRailView: (RailView) -> Unit = {},
    /** Swiping left with the rail closed switches profile; null turns the swipe off. */
    homeShell: HubHomeShell? = null,
    onOpenHomeSidebar: (() -> Unit)? = null,
    onBackFromPage: (() -> Unit)? = null,
    onOpenProfile: (Long) -> Unit = onOpenPerson,
    onOpenMe: (() -> Unit)? = null,
    onOpenBlast: (Long) -> Unit = {},
    onOpenSearchDestination: ((SettingsTarget) -> Unit)? = null,
    /** Opens a chat by ID, for the floating mux button (talk-mode.md "Entering and leaving"). */
    onOpenChannel: (Long, String) -> Unit = { _, _ -> },
    railChrome: HubChrome = chrome,
    onReviewSearchAudience: ((SearchAudienceSelection, NewChatMode) -> Unit)? = null,
    onOpenPinSettings: (() -> Unit)? = null,
) {
    val screenActive = LocalScreenActive.current
    val hubVisible = screenActive || LocalWorkspaceSource.current != null
    val hubPageActive = hubVisible && (homeShell?.active != false)
    val workspaceDetail = LocalWorkspaceDetail.current
    val hostedPage = LocalHostedHubPage.current
    val ownsRail = hostedPage == null || (hostedPage.destination && homeShell != null)
    val inHomeStrip = homeShell != null || hostedPage?.destination == false
    if (hostedPage == null || !platformCapabilities.resizableRail) IncognitoSync(api)
    // Until the core's first answer, the hub shows the last list it showed (views.md "Opening the app").
    // Read without observing: the snapshot only seeds the hub, and is rewritten on every refresh.
    val snapshot = remember { Snapshot.withoutReadObservation { HubSnapshot.entry } }
    var accounts by remember { mutableStateOf<List<Account>>(snapshot?.accounts.orEmpty()) }
    LaunchedEffect(api, hubPageActive) { if (hubPageActive) LiveShares.refresh(api) } // More shows Sharing live location while one runs
    // Accounts that need attention, as the core decides them (views.md "Failing accounts"): read
    // again on every account or Google Photos change, every five minutes for a connection that stays
    // down, and each time the hub shows again, such as back from Accounts.
    LaunchedEffect(api, hubVisible, ownsRail) {
        if (!hubVisible || !ownsRail) return@LaunchedEffect
        val again = Channel<Unit>(CONFLATED).apply { trySend(Unit) }
        launch { api.client.events.collect { if (it.type() in AccountListEvents) again.trySend(Unit) } }
        launch { while (true) { delay(5 * 60_000L); AppForeground.await(); again.trySend(Unit) } }
        for (u in again) {
            AppForeground.await() // no core reads while the app is in the background; one refresh on return
            again.tryReceive() // this read also covers a change that arrived during the wait
            try { accounts = api.accounts() } catch (e: Exception) { e.rethrowCancellation() }
            delay(2_000) // Google Photos progress arrives often while a part is read
        }
    }
    val failingCount = failingAccountCount(accounts)
    var error by remember { mutableStateOf<String?>(null) }
    // The query, filters and channel live in [chrome], so they survive opening a thread (views.md).
    var filter by chrome::filter
    // Search mode, the query and the type chip (views.md "Search and filters"), kept in [chrome].
    val session = chrome.searchSession
    val query = session.query
    // The channel rail (views.md "Channel rail"): the selected channel narrows the hub on top of filter.
    val channel = chrome.channel
    val searchScope = railSearchFilter(channel)
    val phoneRole by PhoneAppHook.role.collectAsState()
    val dialer = rememberDialer()
    var dialPadRequested by remember { mutableStateOf(false) }
    LaunchedEffect(session.searching) { if (!session.searching) dialPadRequested = false }
    val dialPad = phoneRole == PhoneRoleState.Held && dialPadRequested
    val effectiveFilter = channel?.apply(filter) ?: filter
    val followUpFilter = channel?.filter == RailFilter.FollowUps
    val showPins = effectiveFilter.networks.isEmpty()
    val blastGroups = rememberBlastGroups(api)
    val photos = channel?.photos == true
    val calendar = channel?.calendar == true
    val scheduled = channel?.scheduled == true
    val photoHubState = rememberSaveableStateHolder()
    // The active profile scopes the hub, the rail and search (views.md "Profiles").
    val profiles = LocalProfiles.current
    val profileId = profiles?.scopeId
    val phonePage = channel.isPhonePage() && (phoneRole == PhoneRoleState.Held || dialer != null)
    val searchProfile = profileId ?: EverythingProfileId
    val incognito = IncognitoState.on
    val canStartChat = profiles?.loaded != false && !dialPad && !calendar && !photos && !scheduled && !followUpFilter && !phonePage
    val audienceScope = if (canStartChat && onReviewSearchAudience != null) {
        session.audienceScope(searchProfile, searchScope, incognito)
    } else null
    val searchAudience = session.audienceFor(audienceScope)
    val currentAudienceScope by rememberUpdatedState(audienceScope)
    val searchChatScope = if (canStartChat) session.chatEntryScope(searchProfile, incognito, searchScope, filter) else null
    val currentSearchChatScope by rememberUpdatedState(searchChatScope.takeIf { hubPageActive })
    var searchChatBusy by remember(searchChatScope) { mutableStateOf(false) }
    LaunchedEffect(session, audienceScope) { session.clearAudienceOutside(audienceScope) }
    var showPhoneHistory by rememberSaveable(channel?.key, profileId) { mutableStateOf(false) }
    var phoneQuery by rememberSaveable(channel?.key, profileId) { mutableStateOf("") }
    val phonePadShown = phonePage && !showPhoneHistory && !session.searching
    val dialData = rememberDialSearchData(api, profileId,
        hubPageActive && (phoneRole == PhoneRoleState.Held || phonePadShown) && profiles?.loaded != false)
    val inboxChrome = LocalInboxChrome.current ?: chrome
    var startupEntry by remember { mutableStateOf(snapshot) }
    val pinPreferences = if (inboxChrome.loaded) inboxChrome.pinPreferences else startupEntry?.pinPreferences ?: PinPreferences()
    val currentPinPreferences by rememberUpdatedState(pinPreferences)
    val pinsAsRows = showPins && pinPreferences.layout == PinLayout.PinnedRows
    val pinsInActivityOrder = showPins && channel == null && !pinsAsRows &&
        (if (inboxChrome.loaded) inboxChrome.pinnedChatsInInbox else startupEntry?.pinsInActivityOrder == true)
    val pinsInStripOnly = showPins && !pinsAsRows && !pinsInActivityOrder
    val chatFilter = effectiveFilter.copy(
        profileId = profileId, pinsInActivityOrder = pinsInActivityOrder, pinsInStripOnly = pinsInStripOnly,
    )
    val paging = remember(chrome, chatFilter) { chrome.pagesFor(chatFilter) }
    val canShowStartup = ownsRail && effectiveFilter == HubFilter() && (profiles?.switches ?: 0) == 0
    val matchingStartup = startupEntry.takeIf {
        canShowStartup && it != null && it.pinsInActivityOrder == pinsInActivityOrder && it.pinPreferences.layout == pinPreferences.layout
    }
    val scopedProfile = profiles?.active ?: GlobalProfileId
    val unreadChanges by api.hubUnreadChanges.changes.collectAsState()
    val rawThreads = paging.visibleRows ?: matchingStartup?.threads
    val rawPins = paging.visiblePins ?: matchingStartup?.pins
    fun currentRows(rows: List<Thread>?): List<Thread>? =
        rows?.map { it.withUnreadChanges(scopedProfile, unreadChanges) }?.filter {
            (!chatFilter.unreadOnly || it.unreadCount > 0) && (!chatFilter.mentionsOnly || it.unreadMention)
        }
    val threads = remember(rawThreads, scopedProfile, unreadChanges, chatFilter.unreadOnly, chatFilter.mentionsOnly) {
        currentRows(rawThreads)
    }
    val stripPins = remember(rawPins, scopedProfile, unreadChanges, chatFilter.unreadOnly, chatFilter.mentionsOnly) {
        currentRows(rawPins).orEmpty()
    }
    val answered = paging.page != null
    val chatListVisible = !photos && !calendar && !scheduled && !followUpFilter && !session.searching && !phonePadShown &&
        channel?.filter != RailFilter.Requests
    val canReadRailRows by rememberUpdatedState(!hubPageActive || !chatListVisible || answered || error != null)
    val followUpScope = effectiveFilter.copy(networks = effectiveFilter.networks.distinct(), accountIds = effectiveFilter.accountIds.distinct())
    val showFollowUps = (channel == null || followUpFilter || channel.filter == null && channel.network.isNotBlank()) &&
        followUpScope.copy(networks = emptyList(), accountIds = emptyList(), unreadOnly = false) == HubFilter()
    val followUpQuery = if (session.searching) session.query.trim() else ""
    val queryFollowUps = !dialPad && !phonePadShown && !photos && !calendar && !scheduled && session.type == null && showFollowUps && (!session.searching || followUpQuery.isNotBlank())
    var activeFollowUpPage by remember(api, scopedProfile, followUpScope, followUpFilter, followUpQuery, queryFollowUps) {
        mutableStateOf(FollowUpPageState())
    }
    var pastFollowUpPage by remember(api, scopedProfile, followUpScope, followUpFilter, followUpQuery, queryFollowUps) {
        mutableStateOf(FollowUpPageState())
    }
    val conversationMatters = LocalConversationMatters.current
    val linkedMatters = conversationMatters?.byConversation.orEmpty()
    val (openFollowUps, pastFollowUps) = remember(activeFollowUpPage.rows, pastFollowUpPage.rows) {
        followUpSections(activeFollowUpPage.rows, pastFollowUpPage.rows)
    }
    val followUps = openFollowUps.filterNot { conversationMatters?.isDismissed(it.id, it.revision) == true }
    var followUpsLoading by remember(api, scopedProfile, followUpScope, followUpFilter, followUpQuery, queryFollowUps) {
        mutableStateOf(queryFollowUps)
    }
    var followUpsError by remember(api, scopedProfile, followUpScope, followUpFilter, followUpQuery, queryFollowUps) {
        mutableStateOf(false)
    }
    val followUpPagingScope = androidx.compose.runtime.key(api, scopedProfile, followUpScope, followUpFilter, followUpQuery, queryFollowUps) {
        rememberCoroutineScope()
    }
    fun pageFollowUps(past: Boolean) {
        val page = if (past) pastFollowUpPage else activeFollowUpPage
        val before = page.rows.lastOrNull() ?: return
        if (!page.more || page.loading) return
        val pending = page.copy(loading = true, failed = false)
        if (past) pastFollowUpPage = pending else activeFollowUpPage = pending
        followUpPagingScope.launch {
            val next = try {
                val incoming = api.followUps(scopedProfile, past, followUpQuery, followUpScope, before)
                FollowUpPageState(orderFollowUps(page.rows + incoming, past), incoming.size == FollowUpPageSize)
            } catch (e: Exception) {
                e.rethrowCancellation()
                page.copy(failed = true)
            }
            if (past) {
                if (pastFollowUpPage === pending) pastFollowUpPage = next
            } else if (activeFollowUpPage === pending) activeFollowUpPage = next
        }
    }
    LaunchedEffect(api, scopedProfile, followUpScope, followUpFilter, followUpQuery, queryFollowUps, profiles?.loaded, hubPageActive) {
        if (!hubPageActive || !queryFollowUps || profiles?.loaded == false) return@LaunchedEffect
        if (followUpQuery.isNotBlank()) delay(120)
        val changes = Channel<Unit>(CONFLATED)
        launch {
            api.client.events.collect {
                if (it.type() == FollowUpsChanged || it.type() in FollowUpAccessEvents) changes.trySend(Unit)
            }
        }
        changes.trySend(Unit)
        changes.receiveAsFlow().collect {
            AppForeground.await()
            changes.tryReceive() // this read also covers a change that arrived during the wait
            try {
                val active = api.followUps(scopedProfile, false, followUpQuery, followUpScope)
                val past = if (followUpFilter) api.followUps(scopedProfile, true, followUpQuery, followUpScope) else emptyList()
                activeFollowUpPage = FollowUpPageState(active, active.size == FollowUpPageSize)
                pastFollowUpPage = FollowUpPageState(past, past.size == FollowUpPageSize)
                followUpsError = false
            } catch (e: Exception) {
                e.rethrowCancellation()
                activeFollowUpPage = FollowUpPageState()
                pastFollowUpPage = FollowUpPageState()
                followUpsError = true
            } finally { followUpsLoading = false }
            delay(300)
        }
    }

    val currentSearchProfile by rememberUpdatedState(profileId)
    val suggestionScope = profiles.suggestionScope()
    var suggestionCount by remember(suggestionScope) { mutableStateOf(0) }
    val profileActions = rememberProfileActions(api)
    // The hub stays alive under other screens; this also survives Android stopping the app
    // (views.md "Opening screens").
    val listState = rememberLazyListState()
    // A rail selection or a profile switch is a new scope: the list and search start at the top.
    val railScopeRevision = chrome.railScopeRevision + (profiles?.switches ?: 0)
    var resetRailScopeRevision by remember { mutableIntStateOf(railScopeRevision) }
    var loadedRailScopeRevision by remember { mutableIntStateOf(railScopeRevision) }
    LaunchedEffect(railScopeRevision) {
        if (resetRailScopeRevision != railScopeRevision) {
            listState.requestScrollToItem(0)
            resetRailScopeRevision = railScopeRevision
        }
    }
    // The muted block starts collapsed (views.md "Hub list").
    var mutedOpen by rememberSaveable { mutableStateOf(false) }
    // Tracking's past trips, below the active ones (tracking.md "Past trips").
    var pastTrips by remember { mutableStateOf<List<Thread>>(emptyList()) }
    var pastOpen by rememberSaveable { mutableStateOf(false) }
    var allThreads by remember(profileId) {
        mutableStateOf(snapshot?.allThreads.orEmpty().takeIf { (profiles?.switches ?: 0) == 0 }.orEmpty())
    }
    var railRowsLoaded by remember(profileId) { mutableStateOf(false) }
    var labels by remember { mutableStateOf<List<Label>>(snapshot?.labels.orEmpty()) }
    // A snapshot read from the file after the first frame still fills the hub, until the core answers.
    if (snapshot == null) LaunchedEffect(paging, canShowStartup) {
        val late = snapshotFlow { HubSnapshot.entry }.first { it != null } ?: return@LaunchedEffect
        if (canShowStartup && paging.page == null && startupEntry == null) {
            startupEntry = late
            allThreads = late.allThreads
            accounts = late.accounts
            labels = late.labels
        }
    }
    LaunchedEffect(threads, answered) {
        threads?.takeIf { it.isNotEmpty() }?.let { HubTiming.shown(it.size, fromSnapshot = !answered) }
    }
    val scope = rememberCoroutineScope()
    val refresh = remember { Channel<Unit>(CONFLATED) }

    val railRefresh = remember { Channel<Unit>(CONFLATED) }
    LaunchedEffect(api, profileId, suggestionScope, hubVisible, ownsRail) {
        if (!hubVisible || !ownsRail) return@LaunchedEffect
        snapshotFlow { chrome.loaded }.first { it }
        if (profiles != null && !profiles.loaded) withTimeoutOrNull(2_000) { snapshotFlow { profiles.loaded }.first { it } }
        launch {
            api.client.events.collect { evt -> if (evt.type() in HubEvents) railRefresh.trySend(Unit) }
        }
        railRefresh.trySend(Unit)
        railRefresh.receiveAsFlow().collect {
            AppForeground.await()
            railRefresh.tryReceive() // this read also covers a change that arrived during the wait
            try {
                accounts = api.accounts()
                labels = api.labels()
                if (chrome.pendingChannel != null) {
                    chrome.resolvePending(railFilterChannels + PhotosChannel + ScheduledChannel +
                        listOfNotNull(CalendarChannel.takeIf { CalendarHook.workspaceAvailable }) +
                        railRestorable(accounts) + labelRailChannels(labels) +
                        listOfNotNull(chrome.pendingChannel?.let { repoRailChannel(it) ?: spaceRailChannel(it) }))
                }
                // Shared sidebar metadata is queried once by its owner, never by adjacent pages.
                snapshotFlow { canReadRailRows }.first { it }
                AppForeground.await()
                allThreads = withContext(Dispatchers.Default) { api.threads(HubFilter(profileId = profileId)) }
                railRowsLoaded = true
                if (profiles?.loaded != false) suggestionCount = api.suggestionCardCount(suggestionScope)
            } catch (e: Exception) { e.rethrowCancellation() }
            delay(750)
        }
    }

    LaunchedEffect(api, paging, hubPageActive, chatListVisible, railScopeRevision, inHomeStrip) {
        if (!hubPageActive || !chatListVisible) return@LaunchedEffect
        snapshotFlow { chrome.loaded }.first { it }
        if (channel == null) snapshotFlow { inboxChrome.loaded }.first { it }
        if (profiles != null && !profiles.loaded) withTimeoutOrNull(2_000) { snapshotFlow { profiles.loaded }.first { it } }
        val revisions = api.hubThreadUpdates.revisions
        launch {
            revisions.collect { if (!inHomeStrip || paging.needsRefresh(it)) refresh.trySend(Unit) }
        }
        refresh.receiveAsFlow().collect {
            AppForeground.await()
            refresh.tryReceive() // this read also covers a change that arrived during the wait
            val readingRevision = revisions.value
            paging.refreshedAt = null
            paging.refreshing = true
            try {
                val next = paging.refresh { cursor ->
                    withContext(Dispatchers.Default) { api.hubThreadPage(chatFilter, HubChatPageSize, cursor) }
                }
                paging.failed = false
                if (loadedRailScopeRevision != railScopeRevision) {
                    listState.requestScrollToItem(0)
                    loadedRailScopeRevision = railScopeRevision
                }
                pastTrips = if (channel?.network == TrackingNetwork) {
                    withContext(Dispatchers.Default) { api.threads(chatFilter.copy(pastOnly = true)) }
                } else emptyList()
                if (ownsRail && effectiveFilter == HubFilter()) {
                    HubSnapshot.save(HubSnapshot.Entry.firstScreen(next.threads, allThreads, accounts, labels,
                        pinsInActivityOrder = pinsInActivityOrder, pins = next.pins, pinPreferences = currentPinPreferences))
                }
                error = null
                paging.refreshedAt = readingRevision.takeIf { inHomeStrip }
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message
            } finally {
                paging.refreshing = false
            }
            delay(500)
        }
    }

    suspend fun loadOlderChats(cursor: String) {
        val current = paging.page ?: return
        if (current.nextCursor != cursor || paging.loading || paging.refreshing) return
        paging.loading = true
        paging.failed = false
        try {
            AppForeground.await()
            val next = withContext(Dispatchers.Default) { api.hubThreadPage(chatFilter, HubChatPageSize, cursor) }
            if (!paging.refreshing && paging.page === current) paging.page = current.appendPage(next)
        } catch (e: Exception) {
            e.rethrowCancellation()
            if (paging.page === current) paging.failed = true
        } finally {
            paging.loading = false
        }
    }

    val chatGraph = LocalGraph.current
    val noVisibleMomentRows = filter.momentsOnly && chatGraph?.state == "on" &&
        liftRows(paging.page?.threads.orEmpty(), chatGraph, momentsOnly = true, showPins && !pinsInActivityOrder).isEmpty()
    LaunchedEffect(paging, hubPageActive, chatListVisible, noVisibleMomentRows) {
        if (!hubPageActive || !chatListVisible) return@LaunchedEffect
        snapshotFlow {
            val list = listState.layoutInfo
            val page = paging.page
            val mutedTail = !mutedOpen && !chatFilter.mutedOnly && channel?.filter == null &&
                page?.threads?.lastOrNull()?.let { it.muted && !it.unreadMention && (!it.pinned || pinsInActivityOrder) } == true
            if (!paging.failed && !paging.refreshing && !mutedTail && (noVisibleMomentRows ||
                nearHubListEnd(list.visibleItemsInfo.maxOfOrNull { it.index }, list.totalItemsCount))) {
                page?.nextCursor
            } else null
        }.filterNotNull().collect { cursor -> loadOlderChats(cursor) }
    }

    fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block(); refresh.trySend(Unit) } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
        }
    }
    val threadActions = rememberThreadActions(api) { refresh.trySend(Unit) }
    // Multi-select (views.md "Multi-select"): the rows shown, the selected ones among them, and the
    // snackbar that reports a bulk action and offers Undo.
    var selection by remember { mutableStateOf(HubSelection.None) }
    var bulkDialog by remember { mutableStateOf<BulkDialog?>(null) }
    val snackbar = remember { SnackbarHostState() }
    ScreenNotices(snackbar)
    // A rail filter such as Archived keeps search inside it: the query narrows its rows (views.md "Channel rail").
    val selectableRows = if (pinsInActivityOrder || pinsInStripOnly) (stripPins + threads.orEmpty()).distinctBy { it.id } else threads.orEmpty()
    val shownRows: List<Thread> = selectableRows.let { l ->
        if (followUpFilter || channel?.requests == true || photos || scheduled) emptyList()
        else if (session.showsResults) emptyList()
        else if (filter.mutedOnly || channel?.filter != null) l
        else l.partition { it.muted && !it.unreadMention && !(showPins && it.pinned) }.let { (muted, main) -> main + if (mutedOpen) muted else emptyList() }
    }
    // MCP client chats are not Store threads, so selection and its batch actions skip them.
    val shownIds = shownRows.filter { it.kind != McpClientThreadKind }.map { it.id }
    LaunchedEffect(shownIds) { selection = selection.retain(shownIds) }
    val selectedRows = selection.selected(shownRows.filter { it.kind != McpClientThreadKind })
    /** Ends selection, runs [run], then reports it; [undo] gets the result's Undo when there is one. */
    fun bulk(verb: String, undo: (suspend () -> Unit)? = null, noun: String = "conversation", run: suspend () -> BulkResult) {
        selection = HubSelection.None
        scope.launch {
            val r = run()
            refresh.trySend(Unit)
            val res = snackbar.showSnackbar(bulkMessage(verb, r, noun), actionLabel = if (undo != null && r.done > 0) "Undo" else null,
                duration = SnackbarDuration.Short)
            if (res == SnackbarResult.ActionPerformed && undo != null) {
                try { undo() } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                refresh.trySend(Unit)
            }
        }
    }
    val chatActions = rememberChatActions(api) { refresh.trySend(Unit) }
    // Hide and Forget… on person rows and person search results (views.md "Person actions").
    val personActions = remember(api, scope) {
        PersonActions(api, scope, notify = { message, undo ->
            refresh.trySend(Unit)
            scope.launch {
                val result = snackbar.showSnackbar(message, actionLabel = if (undo != null) "Undo" else null, duration = SnackbarDuration.Short)
                if (result == SnackbarResult.ActionPerformed) { undo?.invoke(); refresh.trySend(Unit) }
            }
        })
    }

    // Search and filters stay hidden until the user pulls the list down or asks for search (views.md).
    val search = chrome.search
    val searchDismissSwipe = remember(scope) { SearchDismissSwipe(scope) }
    LaunchedEffect(session.searching) { if (!session.searching) searchDismissSwipe.reset() }
    val rail = chrome.rail
    val keepSearchHeader = filter != HubFilter()
    val searchPinned = session.searching || keepSearchHeader
    val storyPeople = LocalGraph.current?.storyPeople.orEmpty()
    val unfilteredStrip = channel == null && filter == HubFilter()
    val showShortcuts = unfilteredStrip && !session.searching && !selection.active
    val hiddenShortcuts = pinPreferences.hiddenCategories
    val stripStories = storyStripPeople(storyPeople, MinuteClock.now, unfilteredStrip, session.searching, selection.active)
    val hasStoryShortcuts = stripStories.isNotEmpty() && PinShortcutCategory.Stories !in hiddenShortcuts
    val stripReady = chrome.loaded && showShortcuts && profiles?.loaded != false
    val stripSteam = rememberSteamPlaying(api, profileId,
        stripReady && PinShortcutCategory.Activity !in hiddenShortcuts && accounts.any { it.network == "steam" })
    val presence = LocalPersonPresence.current
    val stripOnline = remember(presence, profileId, hiddenShortcuts, stripReady) {
        presence?.takeIf { it.profile == (profileId ?: EverythingProfileId) &&
            stripReady && PinShortcutCategory.Online !in hiddenShortcuts }?.shortcutPeople().orEmpty()
    }
    val showNearby = stripReady && PinShortcutCategory.Nearby !in hiddenShortcuts
    val stripNearby = rememberNearbyEndpoints(api, profileId, showNearby,
        pollLocal = accounts.any { it.network in nearbyEndpointNetworks })
    val nearbyScope by rememberUpdatedState(profileId to showNearby)
    fun openNearby(endpoint: NearbyEndpoint) {
        scope.launch {
            try {
                val conversation = api.openNearbyEndpoint(profileId, endpoint)
                if (nearbyScope == (profileId to true) && (!endpoint.online || !IncognitoState.on)) {
                    conversation.nearbyContactChat()?.let(onOpenContactChat) ?: onOpenConversation(conversation)
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (nearbyScope == (profileId to true))
                    snackbar.showSnackbar("This endpoint is no longer available.", duration = SnackbarDuration.Short)
            }
        }
    }
    var storyViewer by remember(profileId) { mutableStateOf<StripStoryOpen?>(null) }
    storyViewer?.let { open ->
        StripStoryViewer(api, open, onOpenProfile = onOpenProfile, onOpenChat = onOpenPerson,
            onMove = { storyViewer = it }, onDismiss = { storyViewer = null })
    }
    val focus = remember { FocusRequester() }
    // While the rail offers Graph, its page's data and first pictures are fetched in the
    // background, a while after the hub shows, so the first open is quick (graph.md "Graph page").
    val graphOn = LocalGraph.current?.state == "on"
    val graphProfileId = profiles?.scopeId ?: EverythingProfileId
    LaunchedEffect(api, graphOn, graphProfileId) {
        if (!graphOn) return@LaunchedEffect
        kotlinx.coroutines.delay(25_000)
        AppForeground.await() // no core reads while the app is in the background
        try { GraphNetworkPrefetch.warm(api, graphProfileId) } catch (e: Exception) { e.rethrowCancellation() }
    }
    val focusManager = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    // Search always works: it shows the area, focuses the field and shows the keyboard, also
    // while search is already open (views.md "Search and filters").
    // The dedicated dial mode opens without the keyboard. The field can still take a typed name.
    val dialPadNow by rememberUpdatedState(dialPad)
    fun openSearch() { search.animateTo(scope, true); session.open() }
    LaunchedEffect(session, session.focusRequests) {
        if (!session.takeFocusRequest()) return@LaunchedEffect
        search.animateTo(scope, true)
        if (!calendar) snapshotFlow { search.fraction == 1f && search.extent > 0f }.first { it }
        withFrameNanos { }
        if (session.searching && !dialPadNow && focus.requestFocus()) keyboard?.show()
    }
    fun hideKeyboard() { keyboard?.hide(); focusManager.clearFocus() }
    fun openSearchChat(source: SearchChatScope, query: String, pick: ChatPick) {
        if (currentSearchChatScope != source || session.query != query || searchChatBusy) return
        val selection = session.audienceFor(currentAudienceScope)
        if (selection != null && pick.phone.isBlank()) return
        searchChatBusy = true
        hideKeyboard()
        scope.launch {
            try {
                if (selection != null) {
                    val person = api.addPhoneRecipient(pick.phone, source.profileId).chatPick()
                    check(person.id > 0) { "Couldn’t add the phone recipient." }
                    if (currentSearchChatScope == source && currentAudienceScope == selection.scope) {
                        session.addAudiencePhone(selection, pick, person)
                    }
                } else {
                    val target = api.searchChatDestination(pick, source.profileId, accounts)
                    if (currentSearchChatScope == source && session.query == query && session.audienceFor(currentAudienceScope) == null) {
                        if (target == null) error = "This chat is unavailable in this profile."
                        else onOpenSearchChat(target)
                    }
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (currentSearchChatScope == source && session.query == query) error = e.message ?: "Couldn’t open the chat."
            } finally {
                searchChatBusy = false
            }
        }
    }

    // The floating buttons and pull-to-refresh (views.md "Hub buttons").
    val canDial = platformCapabilities.dialPad && (phoneRole == PhoneRoleState.Held || dialer != null)
    val hubButtonList = hubButtons(canDial)
    val showHubButtons = !selection.active && !photos && !calendar && !scheduled && !phonePadShown
    val foreground by AppForeground.visible.collectAsState()
    val acceptsHubScroll = foreground && hubPageActive && showHubButtons && !session.searching
    val hubButtonsHide = rememberHubButtonsScrollHide(acceptsHubScroll, profileId, channel?.key, workspaceDetail)
    val muxAIDock = LocalHubMuxAIDock.current.takeIf { screenActive && hubPageActive && showHubButtons }
    val hubButtonSpace = if (showHubButtons) hubButtonsClearance(hubButtonList.size + if (muxAIDock != null) 1 else 0) else 0.dp
    // A button's surface in the hub (search, the dial pad) keeps the stack away until it closes.
    val stackShown = hubButtonsShown(showHubButtons, session.searching, hubButtonsHide.visible)
    val refresher = remember { HubRefresher() }
    val refreshing = refresher.refreshing
    val refreshState = rememberPullToRefreshState()
    fun refreshHub() {
        DeviceRefreshHook.run(nowMillis())
        refresher.start(scope, refresh = { api.hubRefresh() }, done = { result ->
            refresh.trySend(Unit)
            railRefresh.trySend(Unit)
            refreshFailureNote(result)?.let { note -> scope.launch { snackbar.showSnackbar(note, duration = SnackbarDuration.Short) } }
        })
    }
    val refreshHubNow by rememberUpdatedState(::refreshHub)
    LaunchedEffect(hubPageActive) { if (hubPageActive) HubRefreshRequests.requests.collect { refreshHubNow() } }
    // The tracking chips the user has items for, read when search opens (views.md "Search and filters").
    var trackingChips by remember { mutableStateOf<List<String>>(emptyList()) }
    LaunchedEffect(hubPageActive, session.searching, calendar) {
        if (!hubPageActive || calendar) return@LaunchedEffect
        trackingChips = try { api.searchTypes() } catch (e: Exception) { e.rethrowCancellation(); trackingChips }
    }
    // Leaving search restores the hub as it was.
    fun exitSearch(afterSwipe: Boolean = false) {
        searchDismissSwipe.reset()
        session.exit()
        hideKeyboard()
        if (filter == HubFilter()) {
            if (afterSwipe) search.snapTo(false) else search.animateTo(scope, false)
        }
    }
    fun dismissSearch(afterSwipe: Boolean = false) {
        exitSearch(afterSwipe)
        onDismissInboxSearch?.invoke()
    }
    // A rail entry that opens another screen leaves search first (views.md "Search and filters").
    fun leaveSearchFor(go: () -> Unit) { if (session.searching) { session.rail(RailTap.Destination); exitSearch() }; go() }
    fun setIncognito(show: Boolean) {
        scope.launch {
            error = runAction { IncognitoState.privacy = api.setPrivacy(incognito = show) }
        }
    }
    // The networks a person or merged group opens filtered to (views.md "Search in conversation"):
    // while the hub is narrowed by network, account or label, the row's own networks, which the core
    // computed from only the matching conversations. Works the same for chips, the rail and labels.
    fun scopeOf(t: Thread): List<String> = hubScope(effectiveFilter.copy(profileId = profileId), t)
    // Edit… for a contact and Merge… for a group, on both rows and pins.
    fun rowEdit(thread: Thread): (() -> Unit)? = when {
        thread.kind == "person" && thread.personId != null -> { { onEditPerson(thread.personId) } }
        thread.kind == "group" && thread.conversationKind == "group" -> { { onEditGroup(thread.groupId.takeIf { it != 0L } ?: thread.conversationId) } }
        else -> null
    }

    BoxWithConstraints(Modifier.fillMaxSize()) {
    // A wide window shows the rail permanently (views.md "Channel rail").
    val wide = onBackFromPage == null && (LocalPersistentHubRail.current || maxWidth >= 600.dp)
    // Back leaves search first (the keyboard, then search mode), then closes the rail (views.md).
    val searchClosable = session.searching || (!photos && !calendar && !scheduled && search.open && !searchPinned)
    // The Drafts entry shows while drafts exist; when the last one goes, a hub on Drafts returns to
    // Inbox (views.md "Drafts").
    val emailDrafts by rememberEmailDrafts(api) // new-email drafts with no thread (email.md, Drafts)
    val railRows = if (ownsRail) allThreads else threads.orEmpty()
    val draftCount = remember(railRows) { railRows.count { it.draft.isNotBlank() } } + emailDrafts.size
    val railEvidenceReady = threads != null && (!ownsRail || railRowsLoaded)
    // Mentions hides once no unread mention is left, like Drafts (views.md "Channel rail").
    val mentionCount = remember(railRows) { railRows.count { it.unreadMention } }
    LaunchedEffect(mentionCount, channel, railEvidenceReady) {
        if (railEvidenceReady && mentionCount == 0 && channel?.filter == RailFilter.Mentions) chrome.pick(null)
    }
    LaunchedEffect(draftCount, channel, railEvidenceReady) {
        if (railEvidenceReady && draftCount == 0 && channel?.drafts == true) chrome.pick(null)
    }
    // The Send later and Snoozed badges show the pending counts (views.md "Channel rail").
    val railCountState = rememberRailCounts(api, profileId)
    val railCounts by railCountState
    // The rail's entries (views.md "Channel rail"): the profile's channels, in groups, with a selected
    // GitHub account's organizations and a Discord account's guilds after it; then each label.
    // Each is a function of its keys alone and walks every thread, so it is kept until one changes.
    val customProfiles = profiles?.custom
    val railMembers = remember(accounts, allThreads, profileId, channel, customProfiles) {
        withSpaceChannels(withRepoChannels(profileRailChannels(railChannels(accounts, allThreads), allThreads, profileId,
            channel, accounts, customProfiles), allThreads, channel), allThreads, channel)
    }
    val railLabels = remember(labels, allThreads, profileId, channel) {
        profileRailChannels(labelRailChannels(labels), allThreads, profileId, channel)
    }
    val graphOn = LocalGraph.current?.state == "on"
    // The Map entry's live dot: people sharing a live location now (views.md "Channel rail").
    val liveCount = presence?.live?.positions?.size ?: 0
    val photoStats = GPhotosState.status.collectAsState().value?.stats
    LaunchedEffect(photos, photoStats?.people) {
        if (photos && photoStats?.people == 0) chrome.pick(null)
    }
    val railViewState = RailViewState(drafts = draftCount, graphOn = graphOn, live = liveCount,
        scheduled = railCounts.scheduled, snoozed = railCounts.snoozed,
        requests = railCounts.requestsShown, requestCount = railCounts.requests,
        mentions = mentionCount,
        photos = (photoStats?.people ?: 0) > 0, calendar = CalendarHook.workspaceAvailable)
    val railLayout = railChrome.railLayout
    val railShown = remember(railViewState, railMembers, railLabels, railLayout) {
        railSections(railViews(railViewState), railMembers, railLabels, railLayout)
    }
    // A selected group follows its visible members and its layout in the active profile.
    LaunchedEffect(railShown, channel?.key, answered, ownsRail, railRowsLoaded) {
        if (!ownsRail) return@LaunchedEffect
        val group = channel?.group ?: return@LaunchedEffect
        val replacement = railSelectedGroup(group, railShown.groups)
        if (replacement != null && replacement.key == channel.key) chrome.refreshSelected(listOf(replacement))
        else if (answered && railRowsLoaded) chrome.pick(replacement)
    }
    // Back: edit mode, then search (all of it at once), then a member returns to its group and any other
    // rail selection to Inbox (each remembered); on Inbox Back leaves the app. It never opens or
    // closes the rail (views.md "Channel rail").
    val hubBackAction = hubBack(session.searching, searchClosable, channel,
        parent = railParent(channel, railShown.groups), editing = railChrome.railEdit.editing,
        drawer = false)
    PlatformBackHandler(enabled = screenActive && hubPageActive && hubBackAction != HubBack.Exit &&
        (hostedPage == null && onOpenHomeSidebar == null && onBackFromPage == null ||
            hubBackAction == HubBack.ExitEdit || hubBackAction == HubBack.ExitSearch)) {
        when (hubBackAction) {
            HubBack.ExitEdit -> railChrome.railEdit = RailEdit()
            HubBack.CloseDrawer -> chrome.closeRail(scope, wide)
            // The group stays expanded under its own selection (views.md "Channel rail").
            HubBack.ToGroup -> railParent(channel, railShown.groups)?.let { g ->
                railChrome.saveRailExpanded(railChrome.railExpanded + g.key)
                chrome.pick(g)
            }
            // One Back closes search, its keyboard and its area, whether the field has focus or not.
            HubBack.ExitSearch -> dismissSearch()
            HubBack.ToInbox -> chrome.pick(null)
            HubBack.Exit -> {}
        }
    }
    // Back ends selection first (views.md "Multi-select").
    PlatformBackHandler(enabled = screenActive && hubPageActive && selection.active) { selection = HubSelection.None }
    PlatformBackHandler(enabled = screenActive && hubPageActive && searchAudience != null) { session.cancelAudience() }
    // Each row's count is worked out once per chat list, not at every redraw of the rail. Snoozed also depends on the time.
    val railUnread = remember(allThreads) { mutableMapOf<RailChannel?, Int>() }
    fun countUnread(c: RailChannel?) = allThreads.count { it.unreadCount > 0 && (c == null || c.matches(it)) }
    val railContent: @Composable () -> Unit = {
        ChannelRail(
            channels = railMembers,
            selected = channel,
            selectedPageKey = homeShell?.selected,
            unread = { c -> if (c?.filter == RailFilter.Snoozed) countUnread(c) else railUnread.getOrPut(c) { countUnread(c) } },
            onPick = { picked ->
                if (homeShell != null) homeShell.onPickChannel(picked)
                else if (picked?.photos == true || picked?.scheduled == true || calendar || picked?.calendar == true) leaveSearchFor { chrome.pick(picked) }
                else chrome.pick(picked)
            },
            onAddAccount = { leaveSearchFor(onAccounts) },
            labels = railLabels,
            bottomContent = railBottomContent,
            views = railViewState,
            onOpenView = { v ->
                if (homeShell != null) homeShell.onPickView(v)
                else leaveSearchFor { onRailView(v) }
            },
            layout = railChrome.railLayout,
            onLayout = { updated ->
                if (channel != null && channel.group == null && updated.hidden != railChrome.railLayout.hidden &&
                    railShown.showsChannel(channel.key)
                ) {
                    val next = railSections(railViews(railViewState), railMembers, railLabels, updated)
                    if (!next.showsChannel(channel.key)) chrome.pick(null)
                }
                railChrome.saveRailLayout(updated)
            },
            edit = railChrome.railEdit,
            onEdit = { railChrome.railEdit = it },
            expanded = railChrome.railExpanded,
            onExpanded = { railChrome.saveRailExpanded(it) },
            onNewLabel = { leaveSearchFor(onLabels) },
            labelFraction = LocalHomeSidebarLabels.current,
        )
    }
    val calendarHeadingActions = remember(profileId) { CalendarHeadingActions() }
    val hubContent: @Composable () -> Unit = {
    Scaffold(snackbarHost = { SnackbarHost(snackbar) }, topBar = {
        if (selection.active) SelectionBar(selectedRows, allSelected = selectedRows.size == shownIds.size,
            hasCustomProfile = profiles?.custom?.isNotEmpty() == true,
            onExit = { selection = HubSelection.None },
            onAction = { action ->
                val rows = selectedRows
                when (action) {
                    BulkAction.SelectAll -> selection = selection.selectAll(shownIds)
                    BulkAction.MarkRead -> bulk("Marked read") { HubBulk.markRead(api, rows, scopedProfile) }
                    BulkAction.MarkUnread -> bulk("Marked unread") { HubBulk.markUnread(api, rows, scopedProfile) }
                    BulkAction.Archive, BulkAction.Unarchive -> {
                        val archive = action == BulkAction.Archive
                        val targets = rows.filter { it.archived != archive }
                        bulk(if (archive) "Archived" else "Unarchived", undo = { HubBulk.archive(api, targets, !archive) }) {
                            HubBulk.archive(api, targets, archive)
                        }
                    }
                    BulkAction.Mute, BulkAction.Unmute -> {
                        val muted = action == BulkAction.Mute
                        val targets = rows.filter { it.muted != muted }
                        bulk(if (muted) "Muted" else "Unmuted", undo = { HubBulk.restoreMute(api, targets) }) { HubBulk.mute(api, targets, muted) }
                    }
                    BulkAction.Pin, BulkAction.Unpin -> {
                        val pinned = action == BulkAction.Pin
                        var changed = emptyList<Thread>()
                        bulk(if (pinned) "Pinned" else "Unpinned", undo = { HubBulk.pin(api, changed, !pinned, profileId) }) {
                            HubBulk.pin(api, rows, pinned, profileId).also { changed = it.second }.first
                        }
                    }
                    // Cancels the pending snoozes only; Undo sets each back to its time (views.md "Multi-select").
                    BulkAction.Unsnooze -> bulk("Unsnoozed", undo = { HubBulk.restoreSnooze(api, rows) }, noun = "chat") { HubBulk.unsnooze(api, rows) }
                    BulkAction.ClearSnooze -> bulk("Cleared", noun = "chat") { HubBulk.clearReminder(api, rows.filter(::snoozeFired)) }
                    BulkAction.Snooze, BulkAction.ChangeSnooze -> bulkDialog = BulkDialog(BulkDialog.Kind.Snooze, rows)
                    BulkAction.Labels -> bulkDialog = BulkDialog(BulkDialog.Kind.Labels, rows)
                    BulkAction.Profile -> bulkDialog = BulkDialog(BulkDialog.Kind.Profile, rows)
                    BulkAction.Delete -> bulkDialog = BulkDialog(BulkDialog.Kind.Delete, rows)
                    BulkAction.Unsubscribe -> bulkDialog = BulkDialog(BulkDialog.Kind.Unsubscribe, rows)
                }
            })
        else if (calendar) TopAppBar(navigationIcon = { onBackFromPage?.let { BackIconButton(it) } }, title = {
            Box(Modifier.clickable(enabled = onBackFromPage == null && (onOpenHomeSidebar != null || !wide), onClickLabel = "Open sidebar") {
                if (onOpenHomeSidebar != null) onOpenHomeSidebar()
                else if (rail.open) chrome.closeRail(scope, wide) else rail.animateTo(scope, true)
            }) { CalendarHeadingTitle(calendarHeadingActions.dateLabel) { RailTitle(CalendarChannel) } }
        }, actions = {
            IconButton(onClick = { openSearch() }) {
                Icon(Glyphs.Search, contentDescription = "Search calendar events")
            }
            CalendarHeadingMenu(chrome.calendarView, chrome::selectCalendarView,
                onPicker = { leaveSearchFor { calendarHeadingActions.pending = CalendarHeadingAction.ChooseDate } },
                onCalendars = { leaveSearchFor { calendarHeadingActions.pending = CalendarHeadingAction.ManageCalendars } },
                button = { open -> HubMoreButton(label = "Calendar options", onClick = open) },
            ) { close ->
                ChangelogOverflowItem { close(); leaveSearchFor(onChangelog) }
            }
        })
        else TopAppBar(navigationIcon = { onBackFromPage?.let { BackIconButton(it) } }, title = {
            val c = channel?.let { withSpaceName(it, allThreads) }
            val toggleRail = Modifier.clickable(enabled = onBackFromPage == null && (onOpenHomeSidebar != null || !wide), onClickLabel = "Open sidebar") {
                if (onOpenHomeSidebar != null) onOpenHomeSidebar()
                else if (rail.open) chrome.closeRail(scope, wide) else rail.animateTo(scope, true)
            }
            Box(toggleRail) {
                if (c != null) RailTitle(c) else Wordmark()
            }
        }, actions = {
            if (platformCapabilities.refreshButton) IconButton(onClick = { refreshHub() }, enabled = !refreshing) {
                Icon(MenuGlyphs.Refresh, contentDescription = "Refresh", modifier = Modifier.size(22.dp))
            }
            if (onConnect != null) IconButton(onClick = onConnect) {
                Icon(Glyphs.PersonAdd, contentDescription = "Connect", modifier = Modifier.size(22.dp))
            }
            if (onOpenMe != null) IconButton(onClick = onOpenMe) {
                Icon(Glyphs.Contact, contentDescription = "My profile", modifier = Modifier.size(22.dp))
            }
            var overflow by remember { mutableStateOf(false) }
            Box {
                val dot = when (overflowDot(failingCount, suggestionCount)) {
                    OverflowDot.Failing -> MaterialTheme.colorScheme.error
                    OverflowDot.Suggestions -> MaterialTheme.colorScheme.primary
                    OverflowDot.None -> null
                }
                HubMoreButton(statusDot = dot, onClick = { overflow = true })
                // Only quick, frequent actions; everything else is in Settings (views.md "Top bar").
                val scheduledCount = railCounts.scheduled
                DropdownMenu(expanded = overflow, onDismissRequest = { overflow = false }) {
                    val liveShareCount = LiveShares.active(MinuteClock.now).size
                    for (entry in hubMenuItems(scheduledCount, suggestionCount, liveShareCount)) when (entry) {
                        HubMenuItem.Changelog -> ChangelogOverflowItem {
                            overflow = false
                            leaveSearchFor(onChangelog)
                        }
                        HubMenuItem.Search -> DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Search), text = { Text("Search") }, onClick = { overflow = false; openSearch() })
                        HubMenuItem.Incognito -> IncognitoMenuItem {
                            overflow = false
                            setIncognito(!IncognitoState.on)
                        }
                        HubMenuItem.Scheduled -> DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Clock), text = { Text("Scheduled ($scheduledCount)") }, onClick = { overflow = false; leaveSearchFor { chrome.pick(ScheduledChannel) } })
                        HubMenuItem.LiveShares -> DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Place),
                            text = { Text("Sharing live location") },
                            trailingIcon = { CountBadge(MenuBadge(liveShareCount, failing = false)) },
                            onClick = { overflow = false; leaveSearchFor { AppNavigation.request(NavRequest.LiveShares) } })
                        HubMenuItem.MergeSuggestions -> DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Merge),
                            text = { Text("Merge suggestions") }, trailingIcon = menuBadge(entry, failingCount, suggestionCount),
                            onClick = { overflow = false; leaveSearchFor(onSuggestions) })
                        HubMenuItem.Accounts -> DropdownMenuItem(leadingIcon = menuIcon(SettingsGlyphs.Accounts),
                            text = { Text("Accounts") }, trailingIcon = menuBadge(entry, failingCount, suggestionCount),
                            onClick = { overflow = false; leaveSearchFor(onAccounts) })
                        HubMenuItem.Settings -> DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Settings), text = { Text("Settings") },
                            onClick = { overflow = false; leaveSearchFor(onSettings) })
                    }
                }
            }
        })
    }, floatingActionButton = {
        if (showHubButtons) HubButtonStack(hubButtonList, stackShown, muxAIDock = muxAIDock, onClick = { button ->
            when (button) {
                HubButton.Search -> {
                    dialPadRequested = false
                    val inbox = inboxSearchFromFilter(searchScope, filter)
                    if (inbox == null) openSearch() else onOpenInboxSearch(inbox)
                }
                HubButton.DialPad -> if (phoneRole == PhoneRoleState.Held) {
                    dialPadRequested = true
                    session.clear()
                    session.chooseType(null)
                    openSearch()
                } else dialer?.invoke("")
            }
        })
    }) { padding ->
        Box(Modifier.padding(padding).fillMaxSize()) {
        Column(Modifier.fillMaxSize()) {
            BackgroundHealthCard()
            AppUpdateCard()
            AddSourcesPrompt(api, accounts)
            if (phonePage && showPhoneHistory && !session.searching && !selection.active) {
                TextButton(onClick = { showPhoneHistory = false }, modifier = Modifier.align(Alignment.End).padding(horizontal = 12.dp)) {
                    Text("Dial pad")
                }
            }
            if (calendar) photoHubState.SaveableStateProvider(CalendarChannel.key) {
                if (session.searching) {
                    HubSearchBar(session, focus, onExit = { exitSearch() }, hint = "Search calendar events")
                }
                if (chrome.loaded && profiles?.loaded != false) CalendarScreen(
                    api, profiles?.activeProfile?.id, query.takeIf { session.searching },
                    chrome.calendarView, chrome::selectCalendarView, header = calendarHeadingActions,
                ) else LinearProgressIndicator(Modifier.fillMaxWidth())
            } else if (photos && !session.searching) photoHubState.SaveableStateProvider(PhotosChannel.key) {
                PhotosHubContent(api, photoStats, onOpenProfile, onOpenPhotos)
            } else if (scheduled && !session.searching) {
                if (profiles?.loaded != false) {
                    key(api, profileId) { ScheduledList(api, profileId, onOpenScheduled) }
                } else LinearProgressIndicator(Modifier.fillMaxWidth())
            } else if (phonePadShown) {
                PhonePageDialPad(phoneQuery, onQuery = { phoneQuery = it }, onKeypadQuery = { phoneQuery = it; hideKeyboard() },
                    onHistory = { hideKeyboard(); showPhoneHistory = true },
                    onCall = { number, pick -> if (phoneRole == PhoneRoleState.Held) placeMuxDialCall(number, pick) else dialer?.invoke(number) },
                    onMessage = { number -> session.edit(number); search.animateTo(scope, true); hideKeyboard() },
                    onOpenContact = if (phoneRole == PhoneRoleState.Held) {
                        { AppNavigation.request(NavRequest.DialContact(it)) }
                    } else null,
                    knownContact = rememberKnownDialContact(api, dialInput(phoneQuery), profiles), data = dialData)
            } else Box(Modifier.fillMaxSize().nestedScroll(hubButtonsHide)
                .pullToRefresh(refreshing, refreshState, enabled = !session.searching && !selection.active) { refreshHub() }) {
            PullDownReveal(search, searchPinned, Modifier.fillMaxSize(), onHidden = { focusManager.clearFocus() },
                onShown = { session.open() }, revealByPull = false,
                dismissSwipe = searchDismissSwipe.takeIf { session.searching }, keepHeaderOnDismiss = keepSearchHeader,
                onSwipeDismiss = { dismissSearch(afterSwipe = true) },
                header = {
                Column(Modifier.fillMaxWidth().padding(bottom = 6.dp)) {
                    HubSearchBar(session, focus, onExit = { if (searchAudience != null) session.cancelAudience() else dismissSearch() },
                        hint = when {
                            dialPad -> "Search or dial a number"
                            searchAudience != null -> "Search people or groups"
                            else -> "Search people, chats and messages"
                        },
                        onSelectContacts = audienceScope?.takeIf { searchAudience == null }?.let { source ->
                            { if (currentAudienceScope == source) session.beginAudience(source) }
                        })
                    // One chip row, the same before and while searching: the types, then the hub
                    // list's own Unread and Moments. Networks, labels and Muted are in the rail
                    // (views.md "Search and filters").
                    if (!dialPad && searchAudience == null) SearchChipRow(ChipRow(session.type, filter.unreadOnly, filter.momentsOnly), trackingChips,
                        momentsOn = LocalGraph.current?.state == "on") { row ->
                        filter = filter.copy(unreadOnly = row.unread, momentsOnly = row.moments)
                        // Unread and Moments narrow the hub list, so with nothing typed they show it.
                        if ((row.unread || row.moments) && session.query.isBlank()) session.exit() else session.chooseType(row.type)
                    }
                    searchAudience?.let { audience ->
                        val source = audience.scope
                        SearchAudienceBar(audience,
                            onRemove = { if (currentAudienceScope == source) session.toggleAudienceRecipient(source, it) },
                            onCancel = session::cancelAudience,
                            onReview = { mode ->
                                session.audienceFor(currentAudienceScope)?.takeIf { it.scope == source && it.canReview(mode) }?.let {
                                    hideKeyboard()
                                    onReviewSearchAudience?.invoke(it, mode)
                                }
                            })
                    }
                }
            }) {
            val hideKeyboardOnScroll = remember {
                object : NestedScrollConnection {
                    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                        if (source == NestedScrollSource.UserInput && available.y != 0f) hideKeyboard()
                        return Offset.Zero
                    }
                }
            }
            Column(Modifier.fillMaxSize()) {
            (error ?: threadActions.error ?: chatActions.error)?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            val graph = LocalGraph.current
            val list = if (followUpFilter) emptyList() else threads?.let {
                liftRows(it, graph, filter.momentsOnly, showPins && !pinsInActivityOrder)
            }
            val separatePins = liftRows(stripPins, graph, filter.momentsOnly)
            val visibleBlasts = if (showBlastsInHub(effectiveFilter)) {
                blastGroups.filter { !effectiveFilter.unreadOnly || it.unseen > 0 }.associateBy { "blast:${it.id}" }
            } else emptyMap()
            val pullable = Modifier.fillMaxSize()
            when {
                // Search results are sectioned by source (SearchResultsUi.kt), in
                // the active profile (Everything searches everything), and in the rail's channel
                // (views.md "Hub search"). Scrolling the results hides the keyboard.
                session.searching && dialPad -> DialSearch(
                    session.query, onQuery = { number -> session.edit(number); hideKeyboard() },
                    onMessage = { number -> dialPadRequested = false; session.edit(number) },
                    modifier = Modifier.fillMaxSize().moveWithSearchSwipe(searchDismissSwipe),
                    onOpenContact = { AppNavigation.request(NavRequest.DialContact(it)) },
                    knownContact = rememberKnownDialContact(api, dialInput(session.query), profiles),
                    data = dialData,
                    numberInSearchField = true,
                )
                followUpFilter -> LazyColumn(Modifier.fillMaxSize(), state = listState,
                    contentPadding = PaddingValues(bottom = hubButtonSpace)) {
                    if (followUps.isNotEmpty()) item(key = "followups-ai-context") {
                        key(scopedProfile, followUpScope, followUpQuery) {
                            FollowUpAIContext(followUps, onOpenFollowUp)
                        }
                    }
                    items(followUps, key = { "followup:${it.id}" }) { row ->
                        Box(Modifier.openWorkspaceRow((workspaceDetail as? Screen.FollowUpDetail)?.id == row.id)) {
                            FollowUpRow(row, api,
                                dismissEnabled = conversationMatters?.canDismiss(row.id, row.revision) == true,
                                onDismiss = conversationMatters?.let { state ->
                                    { state.dismiss(row.id, row.revision, scope, snackbar) }
                                },
                            ) { onOpenFollowUp(row.id) }
                        }
                    }
                    if (activeFollowUpPage.more) item(key = "followups-more-active") {
                        FollowUpLoadMore(activeFollowUpPage) { pageFollowUps(past = false) }
                    }
                    if (pastFollowUps.isNotEmpty() || pastFollowUpPage.more) {
                        item(key = "followups-past-divider") { SettingsHeader("Past") }
                        items(pastFollowUps, key = { "followup:${it.id}" }) { row ->
                            Box(Modifier.openWorkspaceRow((workspaceDetail as? Screen.FollowUpDetail)?.id == row.id)) {
                                FollowUpRow(row, api) { onOpenFollowUp(row.id) }
                            }
                        }
                        if (pastFollowUpPage.more) item(key = "followups-more-past") {
                            FollowUpLoadMore(pastFollowUpPage) { pageFollowUps(past = true) }
                        }
                    }
                    if (followUps.isEmpty() && pastFollowUps.isEmpty()) item {
                        if (followUpsLoading) LinearProgressIndicator(Modifier.fillMaxWidth()) else
                        Text(if (followUpsError) "Couldn't load Matters"
                            else if (followUpQuery.isNotBlank()) "No matching Matters" else "No Matters",
                            Modifier.padding(16.dp))
                    }
                }
                session.searching -> Crossfade(session.showsResults || followUps.isNotEmpty() || searchScope.canBrowseContacts() || searchChatScope != null, label = "search") { results ->
                    if (!results) SearchStart(Modifier.dismissSearchOnSwipe(searchDismissSwipe) { dismissSearch(afterSwipe = true) }
                        .moveWithSearchSwipe(searchDismissSwipe), selectingRecipients = searchAudience != null)
                    else Column(Modifier.nestedScroll(hideKeyboardOnScroll)) {
                        if (followUps.isNotEmpty() && searchAudience == null) {
                            Text("Matters", modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp),
                                style = MaterialTheme.typography.titleSmall)
                            followUps.take(3).forEach { row -> FollowUpRow(row, api) { onOpenFollowUp(row.id) } }
                        }
                        val destinations = if (searchAudience == null && channel == null && filter == HubFilter() && session.type == null &&
                            onOpenSearchDestination != null
                        ) {
                            val memberships = profiles?.custom.orEmpty().takeIf { profiles?.loaded != false }
                            remember(query, accounts, profileId, memberships) {
                                hubSearchDestinations(query, accounts, profileId, memberships)
                            }
                        } else emptyList()
                        UnifiedSearchResults(api, query, profileId = profileId, type = session.type,
                            rail = searchScope, railScopeRevision = railScopeRevision,
                            destinations = destinations,
                            dismissSwipe = searchDismissSwipe,
                            onSwipeDismiss = { dismissSearch(afterSwipe = true) },
                            audience = searchAudience,
                            onSelectRecipient = audienceScope?.let { source -> { pick ->
                                if (currentAudienceScope == source && session.query == query) session.toggleAudienceRecipient(source, pick)
                            } },
                            searchChatScope = searchChatScope,
                            onOpenChatEntry = searchChatScope?.let { source -> { pick -> openSearchChat(source, query, pick) } },
                            chatEntryBusy = searchChatBusy,
                            onOpenDestination = { target ->
                                if (target.hubChannel() != null) {
                                    leaveSearchFor { onOpenSearchDestination?.invoke(target) }
                                } else {
                                    hideKeyboard()
                                    onOpenSearchDestination?.invoke(target)
                                }
                            },
                            onOpenThread = {
                                onOpenThread(it, searchScope?.networks.orEmpty(), searchScope?.accountIds.orEmpty())
                            },
                            onOpenPerson = onOpenPerson,
                            onOpenContactChat = { id ->
                                scope.launch {
                                    val target = api.searchContactDestination(id, profileId.orEmpty(), accounts)
                                    if (currentSearchProfile == profileId && session.audienceFor(currentAudienceScope) == null) {
                                        if (target is Screen.Person) onOpenContactChat(id) else onOpenProfile(id)
                                    }
                                }
                            },
                            onOpenProfile = onOpenProfile,
                            savedContactMenu = { person, thread, dismiss ->
                                if (person.isSavedSearchContact) {
                                    MenuItem("Open profile", Glyphs.Contact, { dismiss(); onOpenProfile(person.id) })
                                    MenuItem("Edit contact", MenuGlyphs.Edit, { dismiss(); onEditPerson(person.id) })
                                }
                                if (thread != null) {
                                    ThreadPinMenuItem(api, scope, threadId = thread.id, dismiss = dismiss)
                                    threadActions.MenuItems(thread.id, 0, thread.archived, thread.reminder, dismiss)
                                    chatActions.RowItems(thread, dismiss)
                                }
                                if (!person.isSelf) personActions.QuickItems(person.id, person.displayName, dismiss)
                            },
                            onOpenConversation = onOpenConversation,
                            onOpenChannel = { id, _ -> scope.launch {
                                val chat = api.conversationToOpen(id)
                                if (chat != null && currentSearchProfile == profileId) onOpenConversation(chat)
                            } })
                    }
                }
                // The Requests filter shows the pending requests in place of the threads (requests.md).
                channel?.requests == true -> RequestsList(api, onOpenConversation = { id, _ ->
                    scope.launch { api.conversationToOpen(id)?.let(onOpenConversation) }
                })
                // Only until the first hub list arrives: a slim bar, not words (views.md "Hub list").
                list == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                list.isEmpty() && channel?.drafts == true && emailDrafts.isNotEmpty() ->
                    Column(pullable.verticalScroll(rememberScrollState())) { EmailDraftRows(api, emailDrafts) }
                list.isEmpty() && separatePins.isEmpty() && (!queryFollowUps || followUps.isEmpty()) && pastTrips.isEmpty() && visibleBlasts.isEmpty() && !hasStoryShortcuts &&
                    stripNearby.isEmpty() && stripOnline.isEmpty() && stripSteam.isEmpty() -> Box(pullable.verticalScroll(rememberScrollState())) {
                    val text = hubEmptyText(channel, filter, "", hubEmpty = allThreads.isEmpty(), accounts)
                    if (text == null) EmptyHub(onAccounts)
                    else Text(text, modifier = Modifier.padding(16.dp))
                }
                else -> {
                    val (pins, rows) = if (showPins) {
                        inboxPinRows(list, separatePins, pinsInActivityOrder)
                    } else emptyList<Thread>() to list
                    val pinnedIds = pins.map { it.id }
                    // The core sorts muted rows last; they sit behind a collapsible "Muted (N)" divider,
                    // except under the Muted filter and the rail's other filters. A muted row with an
                    // unread mention stays among the others (views.md "Hub list").
                    val (mutedRows, mainRows) = if (filter.mutedOnly || channel?.filter != null) emptyList<Thread>() to rows
                        else rows.partition { it.muted && !it.unreadMention }
                    val standalone = remember(followUps, linkedMatters, pins, mainRows, mutedRows, mutedOpen) {
                        standaloneMatters(followUps, linkedMatters, pins + mainRows + if (mutedOpen) mutedRows else emptyList())
                    }
                    fun openRow(thread: Thread) {
                        // Opening a thread whose reminder came due clears its mark (views.md).
                        if ((thread.reminder?.firedTs ?: 0L) > 0L) act { api.clearReminder(thread.id) }
                        val draftChannel = thread.visibleDraftChannel()
                        if (draftChannel != null) {
                            onOpenChannel(draftChannel, thread.title)
                        } else {
                            onOpenThread(thread, scopeOf(thread), effectiveFilter.accountIds)
                        }
                    }
                    fun movePin(thread: Thread, delta: Int) {
                        val i = pinnedIds.indexOf(thread.id)
                        val j = i + delta
                        if (i >= 0 && j in pinnedIds.indices) {
                            val order = pinnedIds.toMutableList()
                            order[i] = order[j].also { order[j] = order[i] }
                            act { api.reorderPins(order, profileId) }
                        }
                    }
                    val rowContent: @Composable (Thread) -> Unit = { thread -> Column(Modifier.openWorkspaceRow(
                        !selection.active && workspaceDetail.matchesWorkspaceRow(thread),
                    )) {
                        val blast = visibleBlasts[thread.id]
                        if (blast != null) BlastHubRow(blast, api, enabled = !selection.active) { onOpenBlast(blast.id) }
                        else ThreadRow(
                            thread, api,
                            selecting = selection.active,
                            selected = thread.id in selection,
                            onToggle = { selection = selection.toggle(thread.id) },
                            onClick = { openRow(thread) },
                            onPin = { act { api.pin(thread.id, profileId) } },
                            onUnpin = { act { api.unpin(thread.id, profileId) } },
                            onMerge = rowEdit(thread),
                            onMove = { delta -> movePin(thread, delta) },
                            canMoveUp = pinnedIds.indexOf(thread.id) > 0,
                            canMoveDown = pinnedIds.indexOf(thread.id).let { it >= 0 && it < pinnedIds.lastIndex },
                            showPinMark = showPins,
                            onOpenPinSettings = onOpenPinSettings,
                            menuExtras = { dismiss ->
                                threadActions.MenuItems(thread.id, 0, thread.archived, thread.reminder, dismiss)
                                chatActions.RowItems(thread, dismiss)
                                profileActions.MenuItem(thread.id, dismiss)
                                if (thread.kind == "person") thread.personId?.let { personActions.QuickItems(it, thread.title, dismiss) }
                            },
                            labelColors = thread.labels.mapNotNull { id -> labels.firstOrNull { it.id == id }?.color },
                        )
                    } }
                    val now = MinuteClock.now
                    LazyColumn(pullable, state = listState,
                        contentPadding = PaddingValues(bottom = hubButtonSpace)) {
                        if (pinsAsRows) items(pins, key = { it.id }) { rowContent(it) }
                        val avatarPins = if (pinsAsRows) emptyList() else pins
                        if (avatarPins.isNotEmpty() || hasStoryShortcuts || stripNearby.isNotEmpty() || stripSteam.isNotEmpty() ||
                            stripOnline.isNotEmpty()) item(key = "pin-strip") {
                            PinStrip(avatarPins, api,
                                onOpen = ::openRow,
                                stories = stripStories,
                                onOpenStory = { entry, key ->
                                    if (entry.preview.isFriendStatus) onOpenProfile(entry.person.id)
                                    else storyViewer = StripStoryOpen(entry, key, storyViewOrder(
                                        stripTiles(pins, stripStories, stripSteam, stripOnline, stripNearby, pinPreferences),
                                    ))
                                },
                                endpoints = stripNearby,
                                steamPlaying = stripSteam,
                                onOpenSteamContact = onOpenProfile,
                                online = stripOnline,
                                onOpenPerson = onOpenProfile,
                                onOpenEndpoint = ::openNearby,
                                selecting = selection.active,
                                matterCount = { linkedMatters.mattersFor(it.matterConversationIds()).size },
                                isSelected = { it.id in selection },
                                onToggle = { selection = selection.toggle(it.id) },
                                menu = { thread, dismiss ->
                                    DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Pin), text = { Text("Unpin") },
                                        onClick = { dismiss(); act { api.unpin(thread.id, profileId) } })
                                    if (onOpenPinSettings != null) PinSettingsMenuItem(dismiss, onOpenPinSettings)
                                    val at = pinnedIds.indexOf(thread.id)
                                    if (at > 0) DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.ArrowLeft), text = { Text("Move left") },
                                        onClick = { dismiss(); movePin(thread, -1) })
                                    if (at in 0 until pinnedIds.lastIndex) DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.ArrowRight),
                                        text = { Text("Move right") }, onClick = { dismiss(); movePin(thread, 1) })
                                    rowEdit(thread)?.let { edit ->
                                        ThreadEditMenuItem(thread, onClick = { dismiss(); edit() })
                                    }
                                    threadActions.MenuItems(thread.id, 0, thread.archived, thread.reminder, dismiss)
                                    chatActions.RowItems(thread, dismiss)
                                    profileActions.MenuItem(thread.id, dismiss)
                                    if (thread.kind == "person") thread.personId?.let { personActions.QuickItems(it, thread.title, dismiss) }
                                },
                                scrollRevision = profiles?.switches ?: 0,
                                preferences = pinPreferences, suppressedPins = pins)
                        }
                        if (channel?.drafts == true && emailDrafts.isNotEmpty()) item(key = "email-drafts") { EmailDraftRows(api, emailDrafts) }
                        val displayedRows = interleaveBlastThreads(mainRows, visibleBlasts.values)
                        if (channel?.filter == null || channel.filter == RailFilter.Muted) {
                            val dividers = hubDayDividers(displayedRows, now, isLifted = { it.isLiftedInHub(graph) })
                            val feed = mergeFollowUpFeed(displayedRows, standalone.takeIf { queryFollowUps }.orEmpty()) {
                                it.isLiftedInHub(graph) || (it.reminder?.firedTs ?: 0) > it.lastActivityTs
                            }
                            val shownDays = mutableSetOf<Long>()
                            val today = localParts(now).epochDay
                            for (entry in feed) {
                                val thread = entry.thread
                                val followUp = entry.followUp
                                if (thread != null) {
                                    dividers[thread.id]?.takeIf { shownDays.add(it.day) }?.let { divider ->
                                        item(key = "hub-day:${divider.day}") { DayDivider(divider.timestamp, now) }
                                    }
                                    item(key = thread.id) { rowContent(thread) }
                                } else if (followUp != null) {
                                    val day = followUp.activity.takeIf { it > 0 }?.let { localParts(it).epochDay }
                                    if (day != null && day < today && shownDays.add(day)) {
                                        item(key = "hub-day:$day") { DayDivider(followUp.activity, now) }
                                    }
                                    item(key = "followup:${followUp.id}") {
                                        Box(Modifier.openWorkspaceRow((workspaceDetail as? Screen.FollowUpDetail)?.id == followUp.id)) {
                                            FollowUpRow(followUp, api,
                                                dismissEnabled = conversationMatters?.canDismiss(followUp.id, followUp.revision) == true,
                                                onDismiss = conversationMatters?.let { state ->
                                                    { state.dismiss(followUp.id, followUp.revision, scope, snackbar) }
                                                },
                                            ) { onOpenFollowUp(followUp.id) }
                                        }
                                    }
                                }
                            }
                        } else {
                            items(displayedRows, key = { it.id }) { rowContent(it) }
                        }
                        if (mutedRows.isNotEmpty()) {
                            item(key = "muted-divider") {
                                MutedDivider(mutedRows.size, mutedOpen) { mutedOpen = !mutedOpen }
                            }
                            if (mutedOpen) items(mutedRows, key = { it.id }) { rowContent(it) }
                        }
                        if (paging.page?.nextCursor != null) item(key = "hub-chat-page-tail") {
                            if (paging.failed) {
                                TextButton(onClick = { paging.page?.nextCursor?.let { cursor ->
                                    scope.launch { loadOlderChats(cursor) }
                                } }) { Text("Retry loading more") }
                            } else if (paging.loading) {
                                LinearProgressIndicator(Modifier.fillMaxWidth())
                            } else Spacer(Modifier.height(1.dp))
                        }
                        if (pastTrips.isNotEmpty()) {
                            item(key = "past-trips") {
                                PastTripsDivider(pastTrips.size, pastOpen) { pastOpen = !pastOpen }
                            }
                            if (pastOpen) items(pastTrips, key = { it.id }) { rowContent(it) }
                        }
                    }
                }
            }
            }
            }
            PullToRefreshDefaults.Indicator(refreshState, refreshing, Modifier.align(Alignment.TopCenter))
            }
        }
        }
    }
    }
    if (homeShell != null) {
        CompositionLocalProvider(LocalHomeRailCounts provides HomeRailCounts(api, profileId, IncognitoState.on, railCountState)) {
            homeShell.content(railShown, railContent, hubContent)
        }
    } else hubContent()
    threadActions.Dialogs()
    chatActions.Dialogs()
    personActions.Dialog()
    profileActions.Dialogs()
    bulkDialog?.let { d ->
        val rows = d.rows
        val close = { bulkDialog = null }
        fun done(verb: String, undo: (suspend () -> Unit)? = null, run: suspend () -> BulkResult) { close(); bulk(verb, undo, run = run) }
        when (d.kind) {
            // One Snooze (views.md "Reminders and snooze"): the same preset sheet and core call as a single row.
            BulkDialog.Kind.Snooze -> SnoozeSheet(
                onSnooze = { ts -> done("Snoozed") { HubBulk.snooze(api, rows, ts) } },
                onDismiss = close)
            BulkDialog.Kind.Labels -> BulkLabelDialog(api, rows,
                onSave = { checked, cleared -> done("Labelled", undo = { HubBulk.restoreLabels(api, rows) }) { HubBulk.setLabels(api, rows, checked, cleared) } },
                onDismiss = close)
            BulkDialog.Kind.Profile -> {
                val ps = profiles
                if (ps != null) BulkProfileDialog(ps, rows.size, onPick = { id ->
                    done("Moved") { HubBulk.assignProfile(api, rows, id).also { ps.refresh() } }
                }, onDismiss = close)
            }
            BulkDialog.Kind.Delete -> BulkDeleteDialog(api, rows, onConfirm = { done("Deleted") { HubBulk.delete(api, rows) } }, onDismiss = close)
            // One confirmation for every sender (email.md "Several senders at once"); no Undo.
            BulkDialog.Kind.Unsubscribe -> BulkUnsubscribeDialog(api, rows, onConfirm = { ids, archive, mute ->
                close()
                selection = HubSelection.None
                scope.launch {
                    val message = try { unsubscribeRunMessage(api.unsubscribe(ids, archive, mute, bulk = true)) }
                        catch (e: Exception) { e.rethrowCancellation(); e.message ?: "Unsubscribe failed" }
                    refresh.trySend(Unit)
                    snackbar.showSnackbar(message, duration = SnackbarDuration.Short)
                }
            }, onDismiss = close)
        }
    }
    }
}

@Composable
private fun Modifier.openWorkspaceRow(open: Boolean): Modifier =
    if (open) fillMaxWidth()
        .background(MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.55f))
        .semantics { selected = true }
    else this

private fun Screen?.matchesWorkspaceRow(thread: Thread): Boolean = when (this) {
    is Screen.Person -> thread.kind == "person" && personId == thread.personId
    is Screen.Profile -> thread.kind == "person" && personId == thread.personId
    is Screen.Group -> conversationId == thread.groupId
    is Screen.Channel -> conversationId == thread.conversationId || conversationId in thread.conversationIds
    else -> false
}

/** The "Muted (N)" row above the muted block; tapping it expands or collapses the block. */
/** Tracking's "Past (N)" section under the active chats (tracking.md "Past trips"). */
@Composable
private fun PastTripsDivider(count: Int, open: Boolean, onToggle: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onToggle).padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Glyphs.Archive, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(16.dp))
        Spacer(Modifier.width(8.dp))
        Text(pastTripsLabel(count), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f))
        Text(if (open) "▴" else "▾", color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun MutedDivider(count: Int, open: Boolean, onToggle: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onToggle).padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Glyphs.BellOff, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(16.dp))
        Spacer(Modifier.width(8.dp))
        Text("Muted ($count)", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f))
        Text(if (open) "▴" else "▾", color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun EmptyHub(onAccounts: () -> Unit) {
    // No account yet: the hub offers to add one (views.md "Hub list").
    Column(Modifier.fillMaxWidth().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Text("No accounts yet", style = MaterialTheme.typography.titleMedium)
        Spacer(Modifier.height(8.dp))
        Text("Log in to WhatsApp or Telegram to see your chats here.")
        Spacer(Modifier.height(16.dp))
        TextButton(onClick = onAccounts) { Text("Add an account") }
    }
}

@Composable
fun SectionLabel(text: String) {
    Text(text, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.padding(start = 12.dp, top = 12.dp, bottom = 4.dp))
}

/**
 * The networks a hub row opens its person or merged group filtered to: while the hub is narrowed by
 * network, account or label, the row's networks (the core lists only the matching conversations'),
 * otherwise none, meaning all.
 */
private data class FollowUpPageState(
    val rows: List<FollowUp> = emptyList(), val more: Boolean = false,
    val loading: Boolean = false, val failed: Boolean = false,
)

@Composable
private fun FollowUpLoadMore(page: FollowUpPageState, onClick: () -> Unit) {
    TextButton(enabled = !page.loading, onClick = onClick) {
        Text(when {
            page.loading -> "Loading…"
            page.failed -> "Retry loading more"
            else -> "Load more"
        })
    }
}

fun hubScope(filter: HubFilter, t: Thread): List<String> {
    val narrowed = filter.networks.isNotEmpty() || filter.accountIds.isNotEmpty() || filter.labelIds.isNotEmpty() ||
        filter.profileId != null
    return if (narrowed) t.networks else emptyList()
}

/** A Marketplace chat's title, "<other party> · <listing title>" (views.md "Marketplace threads"). */
data class MarketplaceTitle(val party: String, val listing: String)

fun marketplaceParts(title: String): MarketplaceTitle {
    val i = title.indexOf(" · ")
    return if (i < 0) MarketplaceTitle("", title.ifBlank { "Marketplace listing" })
    else MarketplaceTitle(title.substring(0, i).trim(), title.substring(i + 3).trim().ifBlank { "Marketplace listing" })
}

/** The quiet "Marketplace" label with the other party's name. */
@Composable
fun MarketplaceLabel(party: String) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text("Marketplace", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSecondaryContainer,
            modifier = Modifier.clip(RoundedCornerShape(4.dp)).background(MaterialTheme.colorScheme.secondaryContainer)
                .padding(horizontal = 5.dp, vertical = 1.dp))
        if (party.isNotBlank()) {
            Text("  with $party", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

fun hubKindLabel(kind: String): String = when (kind) {
    "person" -> "People"
    "group" -> "Groups"
    "marketplace" -> "Marketplace"
    else -> "Other"
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ThreadRow(
    thread: Thread,
    api: Api,
    onClick: () -> Unit,
    onPin: () -> Unit,
    onUnpin: () -> Unit,
    onMerge: (() -> Unit)?,
    onMove: (Int) -> Unit,
    canMoveUp: Boolean,
    canMoveDown: Boolean,
    showPinMark: Boolean,
    onOpenPinSettings: (() -> Unit)? = null,
    menuExtras: @Composable (dismiss: () -> Unit) -> Unit = {},
    labelColors: List<String> = emptyList(),
    /** Multi-select (views.md "Multi-select"): the picture toggles; while selecting, so does the row. */
    selecting: Boolean = false,
    selected: Boolean = false,
    onToggle: () -> Unit = {},
) {
    var menu by remember { mutableStateOf(false) }
    // An MCP client's chat is not a Store thread: it opens, but has no pin, label, archive or selection.
    if (thread.kind == McpClientThreadKind) {
        HubThreadRowContent(thread, api, Modifier.fillMaxWidth().clickable(onClick = onClick),
            showPinMark = false, labelColors = emptyList(), selected = false, avatarAction = Modifier)
        return
    }
    Box {
        HubThreadRowContent(thread, api,
            Modifier.fillMaxWidth()
                .background(if (selected) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else Color.Transparent)
                .combinedClickable(onClick = if (selecting) onToggle else onClick, onLongClick = { if (selecting) onToggle() else menu = true }),
            showPinMark = showPinMark, labelColors = labelColors, selected = selected,
            avatarAction = Modifier.clickable(onClick = onToggle))
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (thread.pinned) {
                DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Pin), text = { Text("Unpin") }, onClick = { menu = false; onUnpin() })
                if (onOpenPinSettings != null) PinSettingsMenuItem({ menu = false }, onOpenPinSettings)
                if (canMoveUp) DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.ArrowUp), text = { Text("Move up") }, onClick = { menu = false; onMove(-1) })
                if (canMoveDown) DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.ArrowDown), text = { Text("Move down") }, onClick = { menu = false; onMove(1) })
            } else {
                DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Pin), text = { Text(if (showPinMark) "Pin to top" else "Pin") }, onClick = { menu = false; onPin() })
            }
            if (onMerge != null) ThreadEditMenuItem(thread, onClick = { menu = false; onMerge() })
            menuExtras { menu = false }
        }
    }
}

@Composable
private fun PinSettingsMenuItem(dismiss: () -> Unit, open: () -> Unit) {
    DropdownMenuItem(leadingIcon = menuIcon(MenuGlyphs.Settings), text = { Text("Pin settings") },
        onClick = { dismiss(); open() })
}

/** The shared Inbox row layout, with interaction supplied by the list that owns it. */
@Composable
internal fun HubThreadRowContent(
    thread: Thread,
    api: Api,
    modifier: Modifier,
    showPinMark: Boolean = false,
    labelColors: List<String> = emptyList(),
    selected: Boolean = false,
    avatarAction: Modifier = Modifier,
    scheduledStatus: String? = null,
    scheduledFailed: Boolean = false,
) {
    val linkedMatters = LocalConversationMatters.current?.byConversation.orEmpty()
    val matterCount = remember(linkedMatters, thread.conversationIds, thread.conversationId, thread.archiveReadOnly,
        thread.kind, thread.groupId, thread.conversationKind, thread.visibleDraftChannel()) {
        linkedMatters.mattersFor(thread.matterConversationIds()).size
    }
    val market = if (thread.kind == "marketplace") marketplaceParts(thread.title) else null
    val title = market?.listing ?: thread.title.ifBlank { if (thread.kind == "person") "Unknown" else "Unnamed chat" }
    Row(
        modifier // Muted rows are dimmed (views.md "Hub list").
            .alpha(if (thread.muted) 0.58f else 1f)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        // One network's badge, or the network cluster (views.md "Hub list", "Avatar badges").
        val networks = badgeNetworks(thread)
        val story = contactStoryRing(thread.personId.takeIf { thread.kind == "person" })
        Box(Modifier.contactStoryRing(story).then(avatarAction)) {
            ThreadPicture(thread, title, api, networks = networks)
            if (selected) SelectedMark()
        }
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(title, fontWeight = if (thread.unreadCount > 0) FontWeight.Bold else FontWeight.Medium,
                    maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                if (labelColors.isNotEmpty()) {
                    LabelDots(labelColors)
                    Spacer(Modifier.width(6.dp))
                }
                // GitHub's reason ("Review", "Mention"…) as a small chip (views.md "Hub list").
                if (thread.githubReason.isNotBlank()) {
                    Box(Modifier.padding(horizontal = 4.dp)) { GitHubChip(thread.githubReason) }
                }
                // A Google Photos export email (google-photos.md "In the email's conversation").
                if (thread.conversationIds.isNotEmpty() || thread.conversationId != 0L) {
                    GPhotosHubChip(thread.conversationIds + thread.conversationId)
                }
                LinkedMatterMark(matterCount, Modifier.padding(end = 5.dp))
                if (showPinMark && thread.pinned) {
                    Icon(Glyphs.Pin, contentDescription = "Pinned", tint = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(end = 4.dp).size(14.dp))
                }
                val event = thread.previewEvent?.takeIf { thread.draft.isBlank() }
                if (event == null) {
                    FriendlyTime(thread.lastActivityTs, style = MaterialTheme.typography.labelSmall)
                } else {
                    Text(calendarInboxTimeLabel(event, localZoneId(), MinuteClock.now),
                        style = MaterialTheme.typography.labelSmall, maxLines = 1)
                }
            }
            if (market != null) MarketplaceLabel(market.party)
            HubMomentLine(thread)
            Row(verticalAlignment = Alignment.CenterVertically) {
                val prefix = when {
                    thread.previewFromMe -> "You: "
                    thread.kind != "person" && thread.previewSender.isNotBlank() -> "${thread.previewSender.substringBefore(' ')}: "
                    else -> ""
                }
                if (thread.draft.isNotBlank()) {
                    Text("Draft: ", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
                }
                // A pending scheduled message: a clock mark where "Draft:" sits (views.md "Hub list").
                if (thread.scheduled > 0) {
                    Icon(Glyphs.Clock, contentDescription = "Scheduled message", tint = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.padding(end = 4.dp).size(14.dp))
                }
                // A running mux assistant turn's live status replaces the preview (views.md "Hub list").
                val muxStatus = muxAIHubStatus(thread.conversationIds + thread.conversationId)?.takeIf { thread.draft.isBlank() }
                // Someone typing replaces the preview until they stop; a draft still wins (views.md "Hub list").
                val typingIds = remember(thread.conversationIds, thread.conversationId) {
                    (thread.conversationIds + thread.conversationId).filter { it != 0L }.distinct()
                }
                val typing by rememberTypingLabel(api.typingStore, typingIds, isGroup = thread.kind == "group")
                val showTyping = typing != null && thread.draft.isBlank() && muxStatus == null
                // A call shows its mark and its direction, state and length (views.md "Hub list").
                val call = thread.previewCall?.takeIf { thread.draft.isBlank() && !showTyping && muxStatus == null }?.let { callPreviewLine(it, thread.previewNetwork) }
                if (muxStatus != null) {
                    Text(muxStatus, maxLines = 1, overflow = TextOverflow.Ellipsis, fontStyle = FontStyle.Italic,
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.weight(1f))
                } else if (showTyping) {
                    Text(typing.orEmpty(), maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.primary, modifier = Modifier.weight(1f))
                } else if (call != null) {
                    CallMark(call.arrow, call.video, call.missed)
                    Spacer(Modifier.width(4.dp))
                    // The network the call came on, as in the timeline's call rows (views.md "Hub list").
                    if (thread.previewNetwork.isNotBlank()) {
                        NetworkIcon(thread.previewNetwork, 14)
                        Spacer(Modifier.width(4.dp))
                    }
                    Text(call.text, maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodyMedium,
                        color = if (call.missed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.weight(1f))
                } else {
                    Text(if (thread.draft.isNotBlank()) thread.draft.replace('\n', ' ') else prefix + thread.preview.replace('\n', ' '),
                        maxLines = 1, overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.weight(1f))
                }
                if (thread.muted) Icon(Glyphs.BellOff, contentDescription = "Muted", tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(start = 4.dp).size(14.dp))
                if (!thread.unreadMention && thread.unreadCount == 0) {
                    // Reserve the badge's font-scaled height without narrowing the preview or drawing a badge.
                    Text("0", fontSize = 12.sp, maxLines = 1, softWrap = false,
                        modifier = Modifier.clearAndSetSemantics { }.layout { measurable, constraints ->
                            val label = measurable.measure(constraints.copy(minWidth = 0, maxWidth = Constraints.Infinity))
                            layout(0, label.height) { }
                        }.padding(vertical = 2.dp))
                }
                if (thread.unreadMention) {
                    // An unread mention shows through the mute, in the accent colour (views.md "Hub list").
                    Spacer(Modifier.width(6.dp))
                    Box(Modifier.clip(CircleShape).background(MaterialTheme.colorScheme.primary)
                        .semantics { contentDescription = "Mentions you" }
                        .padding(horizontal = 6.dp, vertical = 2.dp)) {
                        Text("@", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.Bold, maxLines = 1, softWrap = false)
                    }
                }
                if (thread.unreadCount > 0) {
                    Spacer(Modifier.width(6.dp))
                    // A muted row's badge is grey, not the accent colour.
                    Box(Modifier.clip(CircleShape).background(if (thread.muted) MaterialTheme.colorScheme.outline else MaterialTheme.colorScheme.primary)
                        .padding(horizontal = 7.dp, vertical = 2.dp)) {
                        Text("${thread.unreadCount}", color = Color.White, fontSize = 12.sp, maxLines = 1, softWrap = false)
                    }
                }
            }
            val detail = scheduledStatus ?: reminderLabel(thread.reminder)
            detail?.let {
                Text(it, style = MaterialTheme.typography.labelSmall, color =
                    if (scheduledFailed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
    }
}

@Composable
private fun ThreadEditMenuItem(thread: Thread, onClick: () -> Unit) {
    val group = thread.kind == "group"
    DropdownMenuItem(leadingIcon = menuIcon(if (group) MenuGlyphs.Merge else MenuGlyphs.Edit),
        text = { Text(if (group) "Merge…" else "Edit…") }, onClick = onClick)
}

/** A person with their identities, for search results and the merge screens. */
@Composable
fun PersonRow(person: PersonSummary, api: Api, onClick: () -> Unit, trailing: @Composable (() -> Unit)? = null) {
    Row(
        Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        val networks = personBadgeNetworks(person.networks)
        Avatar(person.displayName, networks.firstOrNull().orEmpty(), person.avatar, api, size = 40, networks = networks)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(person.displayName.ifBlank { "Unknown" }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(
                identityRows(person.identities).joinToString(" · ") { "${networkLabel(it.network)} ${it.name}" },
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 2, overflow = TextOverflow.Ellipsis,
            )
        }
        trailing?.invoke()
    }
}

/** One item of the hub's top-bar "…" menu (views.md "Top bar"). */
enum class HubMenuItem { Changelog, Search, Incognito, Scheduled, LiveShares, MergeSuggestions, Accounts, Settings }

/**
 * The hub's "…" menu, in order (views.md "Top bar"): Scheduled only while messages are scheduled,
 * Sharing live location only while a share runs, Merge suggestions only while suggestion cards
 * are open, then Accounts and Settings.
 */
fun hubMenuItems(scheduledCount: Int, suggestionCount: Int, liveShareCount: Int = 0): List<HubMenuItem> = buildList {
    add(HubMenuItem.Changelog)
    add(HubMenuItem.Search)
    add(HubMenuItem.Incognito)
    if (scheduledCount > 0) add(HubMenuItem.Scheduled)
    if (liveShareCount > 0) add(HubMenuItem.LiveShares)
    if (suggestionCount > 0) add(HubMenuItem.MergeSuggestions)
    add(HubMenuItem.Accounts)
    add(HubMenuItem.Settings)
}

/** A menu entry's count badge: red for the error colour, green for the app's accent. */
data class MenuBadge(val count: Int, val failing: Boolean)

/**
 * The badge an entry of the "…" menu shows (views.md "Top bar"): Accounts a red count of failing
 * accounts, Merge suggestions a green count of open suggestions, each only while it is above zero.
 */
fun hubMenuBadge(entry: HubMenuItem, failingAccounts: Int, suggestionCount: Int): MenuBadge? = when (entry) {
    HubMenuItem.Accounts -> MenuBadge(failingAccounts, failing = true).takeIf { failingAccounts > 0 }
    HubMenuItem.MergeSuggestions -> MenuBadge(suggestionCount, failing = false).takeIf { suggestionCount > 0 }
    else -> null
}

private fun menuBadge(entry: HubMenuItem, failingAccounts: Int, suggestionCount: Int): (@Composable () -> Unit)? =
    hubMenuBadge(entry, failingAccounts, suggestionCount)?.let { b -> { CountBadge(b) } }

/** A count in a small pill, in the same colour as the "…" button's dot for it. */
@Composable
private fun CountBadge(b: MenuBadge) {
    val (bg, fg) = if (b.failing) MaterialTheme.colorScheme.error to MaterialTheme.colorScheme.onError
        else MaterialTheme.colorScheme.primary to MaterialTheme.colorScheme.onPrimary
    Box(Modifier.clip(CircleShape).background(bg).padding(horizontal = 6.dp, vertical = 1.dp), contentAlignment = Alignment.Center) {
        Text("${b.count}", color = fg, style = MaterialTheme.typography.labelSmall)
    }
}

@Composable
private fun HubMoreButton(statusDot: Color? = null, label: String = "More", onClick: () -> Unit) {
    IconButton(onClick = onClick) {
        Box {
            Icon(
                Glyphs.More,
                contentDescription = label,
                modifier = Modifier.size(22.dp),
            )
            if (statusDot != null) {
                Box(Modifier.align(Alignment.TopEnd).size(7.dp).clip(CircleShape).background(statusDot))
            }
        }
    }
}

@Composable
private fun ChangelogOverflowItem(onClick: () -> Unit) {
    DropdownMenuItem(
        leadingIcon = menuIcon(Glyphs.Megaphone),
        text = { Text(ChangelogTitle) },
        onClick = onClick,
    )
}
