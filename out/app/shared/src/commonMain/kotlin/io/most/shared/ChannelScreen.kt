package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch

/** The channel view: one conversation, like a normal chat app, with a text composer (views.md). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ChannelScreen(api: Api, conversationId: Long, title: String, onBack: () -> Unit, onOpenProfile: (Long) -> Unit = {}, onOpenGroup: (Long) -> Unit = {},
    /** Opens another conversation, such as a tracking update's email or a trip's other booking. */
    onOpenConversation: (Long) -> Unit = {},
    blastReply: BlastReply? = null,
    onOpenThreadProfile: (Long, String) -> Unit = { _, _ -> },
    scheduledId: Long? = null,
    muxLink: String? = null,
    onOpenMuxLink: (String, MuxAILinkDestination) -> Unit = { _, _ -> },
    onVerifyLocalSend: (Long, String) -> Unit = { _, _ -> },
    /** Opens the mux profile, from the mux chat's header and its account prompts (mux-ai.md "Profile"). */
    onOpenMuxProfile: () -> Unit = {},
    onOpenMuxSettings: () -> Unit = onOpenMuxProfile,
    muxLinkProfile: String? = null,
    onOpenFinderAccount: ((String) -> Unit)? = null,
    onOpenFinderMap: ((Long) -> Unit)? = null,
) {
    val floating = LocalFloatingMuxAI.current
    val profileId = floating?.profileId ?: LocalProfiles.current?.scopeId
    var conv by remember(api, conversationId, profileId, muxLink) { mutableStateOf<Conversation?>(null) }
    var items by remember(api, conversationId, profileId, muxLink) { mutableStateOf<List<Item>>(emptyList()) }
    var channelUnavailable by remember(conversationId, profileId, muxLink) { mutableStateOf(false) }
    var loadingLatest by remember(api, conversationId, profileId, muxLink) { mutableStateOf(true) }
    var timelineReady by remember(api, conversationId, profileId, muxLink) { mutableStateOf(false) }
    var latestLoadError by remember(api, conversationId, profileId, muxLink) { mutableStateOf<String?>(null) }
    var hasOlder by remember(conversationId, profileId, muxLink) { mutableStateOf(true) }
    var loadingOlder by remember(conversationId, profileId, muxLink) { mutableStateOf(false) }
    var olderFailed by remember(conversationId, profileId, muxLink) { mutableStateOf(false) }
    var requestedEarlier by remember(conversationId, profileId, muxLink) { mutableStateOf(false) }
    val archived = conv?.takeIf { it.id == conversationId && it.archiveReadOnly }
    if (archived != null) {
        if (archived.isDeviceSyncHistory) DeviceSyncHistory(api, archived, profileId, onBack)
        else ArchivedChannelContent(api, archived, onBack)
        return
    }
    val finderChannel = conv?.takeIf { it.id == conversationId }
    val finderProvider = finderChannel?.network?.let { FinderProvider.fromNetwork(it) }
    if (finderChannel != null && finderProvider != null) {
        FinderDeviceChat(api, finderChannel, finderProvider, profileId, onBack, onOpenProfile, onOpenFinderAccount, onOpenFinderMap,
            onOpenConversation)
        return
    }
    val draftState = rememberDraft(api, conversationId = conversationId)
    var draft by draftState
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    // The rows' keys, so jumps find a row by key, never by counting positions.
    val rowKeys = remember { RowKeys() }
    val chatSearch = rememberChatSearch(conversationId)
    var searchHighlight by remember(conversationId) { mutableStateOf<Long?>(null) }
    // Message actions (views.md "Message actions"): the reply or edit in progress and what the network supports.
    var replyingTo by remember { mutableStateOf<Item?>(null) }
    var nativeThreadRoot by rememberSaveable(conversationId, profileId) { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf<Item?>(null) }
    // An email bubble's Reply or Reply all puts the composer in reply mode (views.md "Reply channel").
    var emailReply by remember { mutableStateOf<EmailReplyTarget?>(null) }
    // Read again when an account connects or disconnects, so the menu follows the connection (views.md "Message actions").
    var accountRevision by remember { mutableStateOf(0) }
    var receiptRevision by remember { mutableStateOf(0) }
    var customizationRevision by remember { mutableStateOf(0) }
    val features by produceState(ChatFeatures.Unknown, api, conversationId, profileId, timelineReady,
        IncognitoState.revision, conv?.unreadCount, accountRevision, receiptRevision, customizationRevision) {
        value = if (timelineReady) try { api.features(conversationId) }
            catch (e: Exception) { e.rethrowCancellation(); ChatFeatures.Unknown }
        else ChatFeatures.Unknown
    }
    var appliedBlastReply by rememberSaveable(conversationId, blastReply?.itemId) { mutableStateOf(false) }
    LaunchedEffect(blastReply, conv, features.reply) {
        val quote = blastReply ?: return@LaunchedEffect
        val channel = conv ?: return@LaunchedEffect
        if (appliedBlastReply || channel.id != conversationId) return@LaunchedEffect
        if (channel.kind == "email_thread" && quote.emailSubject != null) {
            emailReply = EmailReplyTarget(quote.itemId, conversationId, all = false, label = quote.sender, subject = quote.emailSubject)
            appliedBlastReply = true
        } else if (features.reply && quote.nativeId.isNotBlank()) {
            replyingTo = Item(quote.itemId, conversationId = conversationId, nativeId = quote.nativeId, senderName = quote.sender, summary = quote.summary)
            appliedBlastReply = true
        }
    }
    val reveal = rememberTimeReveal()
    val chatActions = rememberChatActions(api) { onBack() }
    val opener = rememberUnreadOpener(conversationId, scope)
    val reading = rememberReadOpening()
    val active = LocalScreenActive.current && (floating == null || floating.state.chatOpen)
    val profiles = LocalProfiles.current
    val activeProfile = profiles?.active
    val localSendProfile = profileId ?: EverythingProfileId
    val localSend = if (conv?.isLocalSendThread() == true) {
        rememberLocalSendChatState(api, conversationId, localSendProfile, active)
    } else LocalSendChatState()
    // The mux assistant's streamed reply, running turn and provider accounts (mux-ai.md "The conversation").
    val muxAI = if (conv?.network == MuxAINetwork) rememberMuxAIChat(api, conversationId) else null
    val nearbyPerson by produceState<Long?>(null, api, conv?.takeIf { it.isNearbyDeviceThread() }?.id, profileId, active) {
        value = null
        if (!active || conv?.isNearbyDeviceThread() != true) return@produceState
        suspend fun load() {
            try { value = api.nearbyDevice(conversationId, localSendProfile)?.personId?.takeIf { it > 0 } }
            catch (e: Exception) { e.rethrowCancellation() }
        }
        api.client.refreshOnEvents({ it.isNearbyProfileEvent() || it.type() == "conversation.changed" }) { load() }
    }
    val profileNow by rememberUpdatedState(profileId)
    val activeNow by rememberUpdatedState(active)
    val timelineScope = remember(api, conversationId, profileId, activeProfile, muxLink, muxLinkProfile) { Any() }
    val timelineScopeNow by rememberUpdatedState(timelineScope)
    fun openedAccountId(): String? = conv?.takeIf {
        activeNow && profileNow == profileId && it.id == conversationId
    }?.accountId
    val openMuxLinkNow by rememberUpdatedState(onOpenMuxLink)
    var linkJob by remember { mutableStateOf<Job?>(null) }
    fun openMuxLink(link: String) {
        linkJob?.cancel()
        linkJob = scope.launch {
            val dest = try { api.resolveMuxAILink(link, profileId) }
                catch (e: Exception) { e.rethrowCancellation(); null }
            if (!activeNow || profileNow != profileId) return@launch
            error = if (dest == null) MuxAILinkUnavailable else null
            if (dest != null) openMuxLinkNow(link, dest)
        }
    }
    val unread = opener.mark
    val dirty = remember(conversationId) { Channel<Unit>(CONFLATED) }
    var threadRevision by remember(conversationId) { mutableStateOf(0) }
    val nativeThreadCounts = rememberChannelThreadCounts(api, conversationId, profileId, listState,
        active && features.channelThreads && nativeThreadRoot == null) { threadRevision }
    LaunchedEffect(active) { if (active) dirty.trySend(Unit) }
    // A GitHub thread's state, CI and reason (github.md "Rendering").
    val githubThread = rememberGitHubThread(api, conv)
    // A tracking chat's status card (tracking.md "Status card").
    val trackingCard = rememberTrackingCard(api, conv)
    val trackingPill = remember(conversationId) { TrackingPillState() }
    PlatformBackHandler(enabled = trackingPill.expanded) { trackingPill.collapse() }

    if (floating == null) DisposableEffect(conversationId) {
        UiState.visibleConversationId = conversationId
        onDispose { if (UiState.visibleConversationId == conversationId) UiState.visibleConversationId = null }
    }

    suspend fun reloadLatest(visibleOnly: Boolean = true): Boolean {
        val accountId = conv?.accountId ?: return false
        fun isCurrent() = timelineScopeNow === timelineScope && (!visibleOnly || activeNow) &&
            conv?.let { it.id == conversationId && it.accountId == accountId && !it.archiveReadOnly } == true
        if (!isCurrent()) return false
        val page = api.items(conversationId, limit = ChannelHistoryPage + 1, profileId = profileId)
        currentCoroutineContext().ensureActive()
        if (!isCurrent()) return false
        // Refresh the newest page and keep older pages already loaded.
        val latest = page.historyPage(ChannelHistoryPage)
        channelUnavailable = muxLink == null && conv?.let {
            it.kind == "email_thread" && it.lastActivityTs > 0 && latest.isEmpty()
        } == true
        if (channelUnavailable) {
            items = emptyList()
            return true
        }
        val oldestLatest = latest.firstOrNull()?.timelineTs ?: Long.MAX_VALUE
        val latestIds = latest.mapTo(HashSet()) { it.id }
        val older = items.filter { it.timelineTs < oldestLatest && it.id !in latestIds }
        items = if (requestedEarlier) older + latest else latest
        if (!requestedEarlier) hasOlder = page.size > ChannelHistoryPage
        return true
    }

    suspend fun loadOlderPage(first: Item): List<Item> =
        if (conv?.kind == "event") api.channelTimeline(conversationId,
            TimelineQuery(beforeTs = first.timelineTs, beforeId = first.id, limit = ChannelHistoryPage + 1))
        else api.olderChannelItems(conversationId, first, limit = ChannelHistoryPage + 1, profileId = profileId)

    suspend fun jumpToMessage(hit: Item, isCurrent: () -> Boolean = { true }): Boolean {
        val since = rowKeys.version
        val page = items.takeIf { rows -> rows.any { it.id == hit.id } } ?: jumpPage(hit, { q ->
            api.channelTimeline(conversationId, q).map { TimelineEntry("item", it.timelineTs, item = it) }
        }, emptyList()).mapNotNull { it.item }
        if (!isCurrent() || page.none { it.id == hit.id && !it.redacted }) return false
        items = page
        requestedEarlier = true
        hasOlder = true
        val target = groupAlbums(page).visibleRowId(hit)
        searchHighlight = target
        chatSearch.close()
        val key = page.firstOrNull { it.id == target }?.channelRowKey() ?: target
        opener.keepUserPosition()
        return rowKeys.awaitIndex(key, since)?.let { listState.scrollToItem(it); true } ?: false
    }

    // Opening a direct chat lets the core read its theme where the network offers that, at most once
    // a day and under the network's pacing (chat-networks.md "Telegram").
    LaunchedEffect(api, conversationId, profileId, conv?.kind, timelineReady) {
        if (timelineReady && muxLink == null && conv?.kind == "dm") try {
            api.openedChatLook(conversationId)
        } catch (e: Exception) { e.rethrowCancellation() }
    }
    LaunchedEffect(api, conversationId, profileId, activeProfile, muxLink, muxLinkProfile) {
        launch {
            api.client.events.collect { evt ->
                when (evt.type()) {
                    "item.added", "item.changed" -> if (evt.long("conversation_id") == conversationId) {
                        dirty.trySend(Unit)
                        if (features.channelThreads) threadRevision++
                    }
                    "devicesync.history.changed" -> if (evt.long("conversation_id") == conversationId) dirty.trySend(Unit)
                    "calendar.changed" -> if (conv?.kind == "event") dirty.trySend(Unit)
                    "conversation.removed", "conversation.deleted" ->
                        if (evt.long("conversation_id") == conversationId) dirty.trySend(Unit)
                    "conversation.changed" ->
                        if ((evt["conversation"] as? kotlinx.serialization.json.JsonObject)?.long("id") == conversationId) {
                            receiptRevision++
                            dirty.trySend(Unit)
                        }
                    "person.avatars_changed", "people.changed" ->
                        if (conv?.let { it.kind == "email_thread" || it.isGitHubThread() } == true) dirty.trySend(Unit)
                    "account.changed", "core.ready" -> {
                        accountRevision++
                        if (evt.type() == "core.ready" || muxLink != null) dirty.trySend(Unit)
                    }
                    "profiles.changed" -> if (muxLink != null) dirty.trySend(Unit)
                    // The chat's customizations or its Use network theme choice (chat-networks.md "Chat customizations").
                    "conversation.customization_changed", "prefs.changed" -> {
                        val changed = evt.long("conversation_id")
                        if (changed == conversationId || (changed == 0L && evt.type() == "conversation.customization_changed")) customizationRevision++
                    }
                }
            }
        }
        dirty.trySend(Unit)
        var markedRead = false
        var linkOpened = false
        if (muxLink != null) {
            items = emptyList()
            conv = null
        }
        dirty.receiveAsFlow().collect {
            // The floating chat can be on screen over another app, so only the full view waits for the app's own window.
            if (floating == null) {
                AppForeground.await() // no core reads while the app is in the background; one refresh on return
                dirty.tryReceive() // this read also covers a change that arrived during the wait
            }
            loadingLatest = true
            latestLoadError = null
            try {
                if (muxLinkProfile != null && muxLinkProfile != activeProfile) throw CoreError(MuxAILinkUnavailable)
                val linked = muxLink?.let { api.resolveMuxAILink(it, muxLinkProfile ?: profileId) }
                if (linked != null && (linked.conversationId != conversationId || profileNow != profileId)) {
                    throw CoreError(MuxAILinkUnavailable)
                }
                val current = api.conversation(conversationId, profileId)
                if (timelineScopeNow !== timelineScope) return@collect
                conv = current
                if (current == null) {
                    timelineReady = false
                    if (muxLink != null) error = MuxAILinkUnavailable else channelUnavailable = true
                    items = emptyList()
                    return@collect
                }
                if (current.archiveReadOnly || current.network.isFinderNetwork()) return@collect
                if (!reloadLatest(visibleOnly = false)) return@collect
                if (channelUnavailable) return@collect
                if (linked != null && !linkOpened) {
                    val anchor = linked.item
                    if (anchor != null && !jumpToMessage(anchor) { activeNow && profileNow == profileId }) {
                        items = emptyList()
                        conv = null
                        error = MuxAILinkUnavailable
                        return@collect
                    }
                    error = null
                    linkOpened = true
                }
                timelineReady = true
                loadingLatest = false
                if (muxLink != null) return@collect
                if ((floating == null || activeNow) && !markedRead && scheduledId == null) {
                    // Open at the unread divider (views.md): rows are the typing line, then the
                    // messages newest first, with the divider right after the first unread one.
                    val counts = mapOf(conversationId to (conv?.unreadCount ?: 0))
                    opener.onLoaded(listState, counts, { items }, loadAnchors = { api.loadUnreadAnchors(counts) },
                        rowOf = { rowKeys.indexOf(UnreadDividerRowKey) })
                }
                // The app may have left the screen during the read; what arrives then stays unread until it is back.
                if (floating == null) AppForeground.await()
                if (activeNow && nativeThreadRoot == null && (!markedRead || (conv?.unreadCount ?: 0) > 0)) {
                    markedRead = true
                    // Opening, not the user's Mark as read: the receipt policy decides (Manual leaves it unread).
                    reading.read(api, conversationId, overOtherApps = floating != null) { activeNow }
                }
            } catch (e: Exception) { e.rethrowCancellation();
                if (muxLink != null) {
                    conv = null
                    items = emptyList()
                    error = MuxAILinkUnavailable
                    return@collect
                }
                if (loadingLatest) latestLoadError = e.message?.takeIf { it.isNotBlank() } ?: "Could not load messages."
                else error = e.message
            } finally {
                loadingLatest = false
            }
            delay(300)
        }
    }

    fun loadEarlier(manual: Boolean) {
        val first = items.firstOrNull() ?: return
        if (!activeNow || channelUnavailable || !hasOlder || loadingOlder || olderFailed && !manual) return
        loadingOlder = true
        requestedEarlier = true
        scope.launch {
            try {
                val older = loadOlderPage(first)
                if (activeNow && profileNow == profileId && !channelUnavailable && items.firstOrNull()?.id == first.id) {
                    val combined = withOlderPage(older.historyPage(ChannelHistoryPage), items)
                    hasOlder = older.size > ChannelHistoryPage && combined.size > items.size
                    items = combined
                    olderFailed = false
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                olderFailed = true
            } finally {
                loadingOlder = false
            }
        }
    }

    // Pending scheduled messages of this chat (views.md "Pending scheduled messages").
    val pendingSends = rememberPendingSends(api, setOf(conversationId))
    // Hide, Block in mux and Forget for a 1:1 chat's person (views.md "Person actions").
    val personActions = remember(api, scope, conversationId) {
        PersonActions(api, scope, notify = { message, undo ->
            scope.launch {
                val result = pendingSends.snackbar.showSnackbar(message, actionLabel = if (undo != null) "Undo" else null)
                if (result == androidx.compose.material3.SnackbarResult.ActionPerformed) undo?.invoke()
            }
        }, onForgotten = { onBack() })
    }
    personActions.Dialog()
    ScreenNotices(pendingSends.snackbar, setOf(conversationId))
    var selectedScheduledId by rememberSaveable(conversationId, scheduledId) { mutableStateOf(scheduledId) }
    var scheduledPanel by remember { mutableStateOf<ScheduledSend?>(null) }
    LaunchedEffect(api, conversationId, selectedScheduledId) {
        val id = selectedScheduledId ?: return@LaunchedEffect
        val refresh = Channel<Unit>(CONFLATED)
        val conversations = setOf(conversationId)
        launch {
            api.client.events.collect {
                if (it.type() == "scheduled.changed" && pendingSendsChanged(it, conversations)) refresh.trySend(Unit)
            }
        }
        refresh.trySend(Unit)
        for (ignored in refresh) {
            try {
                val entry = api.scheduledEntry(conversationId, id)
                if (entry?.send?.opensPanel() == true) {
                    scheduledPanel = entry.send
                    continue
                }
                scheduledPanel = null
                val status = entry?.send?.status
                if ((status == "sent" || status == "sent_late") && entry?.item?.let { jumpToMessage(it) } != true) {
                    error = "The sent message is no longer available in this conversation."
                }
                selectedScheduledId = null
                break
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message
                selectedScheduledId = null
                scheduledPanel = null
                break
            }
        }
    }
    scheduledPanel?.let { message ->
        fun dismiss() {
            scheduledPanel = null
            selectedScheduledId = null
        }
        ScheduledMessagePanel(message, pendingSends, onDismiss = ::dismiss, onEdit = {
            dismiss()
            draft = it.text
            pendingSends.startEdit(it)
        })
    }
    // Unsubscribe for an email thread's sender (email.md "Unsubscribe").
    val unsubscribe = rememberUnsubscribe(api, conv)
    var emailReport by remember { mutableStateOf<EmailReportTarget?>(null) }
    val isGroup = conv?.kind == "group" && conv?.threadKind == "group"
    val senderAvatars = rememberGroupSenderAvatars(api, items)
    val seenPositions = rememberChatReadPositions(
        api, groupId = conversationId.takeIf { conv?.kind == "group" },
        directSources = if (conv?.kind == "dm") setOf(conversationId) else emptySet(),
    )
    val calendarItem = if (conv?.kind == "event") items.lastOrNull { it.kind == "event" && !it.redacted } else null
    val calendarEvent = remember(calendarItem) { calendarItem?.eventPayload() }
    val openCalendarEvent = LocalCalendarOpenEvent.current
    val group by produceState<GroupDetail?>(null, conversationId, isGroup, conv?.avatar, active, profileId) {
        if (isGroup) value = try {
            api.group(conversationId, profileId)
        } catch (e: Exception) { e.rethrowCancellation(); null }
    }
    // The 1:1's person, for the header's Call button and menu and for what the call rows open.
    val callPersonId = conv?.takeIf { it.kind == "dm" && !it.opensMuxProfile() }?.channelProfilePerson(nearbyPerson)
    val callPerson by androidx.compose.runtime.key(api, callPersonId, profileId) {
        produceState<PersonDetail?>(null) {
            val id = callPersonId ?: return@produceState
            api.client.refreshOnEvents({ it.type() in setOf("people.changed", "profiles.changed") ||
                id in it.changedAvatarPeople() }) {
                value = try { api.person(id, profileId ?: EverythingProfileId).takeIf { it.id == id } }
                catch (e: Exception) { e.rethrowCancellation(); null }
            }
        }
    }
    val linkedInArchive = rememberLinkedInChatArchive(api, conversationId.takeIf { conv?.network == "linkedin" })
    var showLinkedInArchive by remember(conversationId) { mutableStateOf(false) }
    if (showLinkedInArchive && linkedInArchive != null) {
        ModalBottomSheet(onDismissRequest = { showLinkedInArchive = false }) {
            LinkedInArchivePanel(
                api, linkedInArchive.accountId, FileImportStatus(messages = linkedInArchive.messages),
                onBack = { showLinkedInArchive = false }, conversation = linkedInArchive.conversation,
            )
        }
    }

    val aiPage = if (floating == null && !channelUnavailable) muxAIChannelPage(conv, features) else null
    ReportMuxPageSelection(aiPage) {
        aiPage?.context?.visibleMessageIds(listState.visibleMuxMessageRows(),
            items.asReversed().asSequence(), Item::channelRowKey).orEmpty()
    }
    val instructionEditor = rememberConversationInstructionEditor(api,
        aiPage?.context?.conversationId?.let { ConversationInstructionTarget(conversationId = it) })
    instructionEditor?.Dialog()
    Scaffold(topBar = {
        if (floating == null) TopAppBar(
            title = {
                val channel = conv
                // The mux chat's header opens the mux profile, never a person's (mux-ai.md "Profile").
                val muxProfile = channel?.opensMuxProfile() == true
                val dmPerson = channel?.takeUnless { muxProfile }?.channelProfilePerson(nearbyPerson)
                val market = channel?.takeIf { it.threadKind == "marketplace" }?.let { marketplaceParts(it.title) }
                val groupName = group?.takeIf { g -> g.conversations.count { it.kind == "group" } == 1 }
                    ?.customName?.ifBlank { null }
                val chatTitle = market?.listing ?: groupName ?: channel?.title?.ifBlank { null } ?: title.ifBlank { "Chat" }
                val sourceOnAvatar = channel?.let {
                    it.hasThreadProfile() || calendarEvent != null || channelUsesChatHeader(it)
                } == true
                val openHeader = when {
                    muxProfile -> Modifier.clickable(onClickLabel = "Open mux profile", onClick = onOpenMuxProfile)
                    channel?.hasThreadProfile() == true -> Modifier.clickable(onClickLabel = "Open conversation profile") {
                        onOpenThreadProfile(conversationId, chatTitle)
                    }
                    calendarItem != null && calendarEvent != null && openCalendarEvent != null ->
                        Modifier.clickable(onClickLabel = "Open event details") { openCalendarEvent(calendarItem.eventReference()) }
                    else -> Modifier
                }
                Row(openHeader, verticalAlignment = Alignment.CenterVertically) {
                    if (channel != null && sourceOnAvatar) {
                        when {
                            channel.kind == "email_thread" -> {
                                EmailThreadPicture(chatTitle, channel.avatarMembers, api, size = 34, networks = listOf(channel.network))
                            }
                            channel.isGitHubThread() -> GitHubThreadPicture(chatTitle, channel.avatar, channel.avatarMembers, api,
                                size = 34, networks = listOf(channel.network))
                            calendarItem != null && calendarEvent != null -> CalendarEventPicture(
                                rememberCalendarEventAvatars(api, calendarItem, calendarEvent), api, size = 34, networks = listOf(channel.network),
                                title = calendarEvent.title, eventType = calendarEvent.eventType, allDay = calendarEvent.allDay,
                                pictureUri = calendarEvent.pictureUri,
                            )
                            channel.kind == "group" -> {
                                val members = remember(group?.members) { group?.members.orEmpty().map { it.avatarMember() } }
                                GroupPicture(chatTitle, group?.avatar ?: channel.avatar, members, api,
                                    size = 34, networks = listOf(channel.network))
                            }
                            muxProfile -> MuxAssistantAvatar(api, channel.avatar, size = 34)
                            dmPerson != null -> {
                                val contact = callPerson?.takeIf { it.id == dmPerson }
                                ChatStoryAvatar(api, dmPerson, contact?.displayName?.ifBlank { chatTitle } ?: chatTitle,
                                    contact?.avatar ?: channel.avatar, channel.network, onOpenProfile, profileId = profileId)
                            }
                            else -> Avatar(chatTitle, channel.network, channel.avatar, api, size = 34)
                        }
                        Spacer(Modifier.width(8.dp))
                    } else if (channel != null) {
                        // Tracking uses the same product picture as its hub row (shopping.md).
                        chatHeaderPicture(channel)?.let { uri ->
                            Avatar(chatTitle, channel.network, uri, api, size = 34)
                            Spacer(Modifier.width(8.dp))
                        }
                    }
                    ChannelProfileTitle(dmPerson, onOpenProfile, if (isGroup) ({ onOpenGroup(conversationId) }) else null) {
                        Text(chatTitle, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        val profileNetwork = channel?.takeIf { it.kind == "dm" }?.network
                        val profileRefresh = profileNetwork?.let { networkSpec(it)?.profileAboutRefreshLabel }
                        if (profileRefresh != null || profileNetwork in setOf("whatsapp", "telegram", "signal", "slack", "matrix") ||
                            profileNetwork?.let { networkSpec(it)?.gatewayFriendStatus } == true) {
                            ProfileAboutLine(api, conversationId = conversationId, refreshProvider = when (profileNetwork) {
                                "telegram" -> "Telegram bio"
                                "slack" -> "Slack status"
                                else -> profileRefresh
                            })
                        }
                        if (dmPerson != null) ChatStoryLine(api, dmPerson, chatTitle, onOpenProfile)
                        if (market != null) MarketplaceLabel(market.party)
                        githubThread?.let { GitHubStateChips(it) }
                        if (channel != null) ChannelSourceSubtitle(api, channel, sourceOnAvatar)
                        // The running mux assistant turn's live status (mux-ai.md "Replies").
                        if (muxAI != null) MuxAIHeaderStatus(muxAI.stream)
                        if (channel?.isLocalSendThread() == true) {
                            LocalSendHeaderChip(api, channel.id, channel.nativeId, localSendProfile, localSend.transfers, onError = { error = it })
                        }
                    }
                }
            },
            navigationIcon = { if (LocalConversationBackVisible.current) BackIconButton(onBack) },
            actions = {
                if (channelUnavailable) return@TopAppBar
                // Open in <Network>: the chat or email thread in its own app (views.md "Open in app").
                val openInApp = conv?.let { c ->
                    openInAppEntries(listOf(OpenInAppSource(c.network, c.accountId, c.lastActivityTs, features.openUrl)))
                }.orEmpty()
                callPerson?.let { pd ->
                    // A 1:1's Call button, next to the "…" menu (views.md "Call").
                    CallButton(pd.displayName, remember(pd.identities, conv?.network, openInApp) {
                        callOptions(pd.identities, conv?.network.orEmpty(), chatLinks = openInApp)
                    })
                }
                val openUrl = rememberUrlOpener { error = it }
                if (conv != null && conv?.network != TrackingNetwork) ChatSearchButton(chatSearch)
                if (conv?.kind != "email_thread" && conv?.network != "github") ThreadMenuButton(api, conversationId = conversationId,
                    extra = { dismiss ->
                        ThreadPinMenuItem(api, scope, conversationId = conversationId, dismiss = dismiss)
                        instructionEditor?.MenuItem(dismiss)
                        if (conv?.isLocalSendThread() == true) {
                            DropdownMenuItem(text = { Text("Verify device") }, onClick = {
                                dismiss()
                                onVerifyLocalSend(conversationId, localSendProfile)
                            })
                            LocalSendTrustMenuItem(api, conversationId, onError = { error = it }, dismiss = dismiss)
                        }
                        chatActions.HeaderItems(conv, features, dismiss, opener::apply)
                        NetworkThemeMenuItem(features) { on ->
                            dismiss()
                            scope.launch { error = runAction { api.setPref(conversationId, NetworkThemePref, if (on) "" else "off") } }
                        }
                        OpenInAppMenuItems(openInApp, dismiss, openUrl)
                        TrackingMenuItems(trackingCard, conv, dismiss, onError = { error = it })
                        if (linkedInArchive != null) {
                            MenuItem("Archived messages", Glyphs.Archive, onClick = {
                                dismiss()
                                showLinkedInArchive = true
                            })
                        }
                        val person = callPerson
                        if (callPersonId != null && person != null && !person.isSelf) {
                            androidx.compose.material3.HorizontalDivider()
                            personActions.MenuItems(callPersonId, person.displayName, person.networks, dismiss)
                        }
                    })
                EmailThreadMenu(api, conv, onBack, onMarkedUnread = opener::apply, extra = { dismiss ->
                    ThreadPinMenuItem(api, scope, conversationId = conversationId, dismiss = dismiss)
                    instructionEditor?.MenuItem(dismiss)
                    UnsubscribeMenuItems(unsubscribe, dismiss)
                    OpenInAppMenuItems(openInApp, dismiss, openUrl)
                })
                GitHubThreadMenu(api, conv, githubThread, onLeave = onBack, onError = { error = it }) { dismiss ->
                    instructionEditor?.MenuItem(dismiss)
                }
            },
        )
    }, snackbarHost = { androidx.compose.material3.SnackbarHost(pendingSends.snackbar) }) { padding ->
        CompositionLocalProvider(LocalAudioPlayer provides rememberAudioPlayer()) {
        ChatThreadBody(padding) {
            floating?.state?.talkStatus?.let {
                Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp))
            }
            if (channelUnavailable && !loadingLatest && latestLoadError == null) {
                Column(Modifier.fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.Center,
                    horizontalAlignment = Alignment.CenterHorizontally) {
                    Text("This conversation is no longer available.", style = MaterialTheme.typography.bodyLarge)
                    if (floating == null) TextButton(onClick = onBack) { Text("Back") }
                }
                return@ChatThreadBody
            }
            if (chatSearch.open && ChatSearchPanel(
                    api, chatSearch, "Search this conversation", listOfNotNull(conv?.network),
                    conversationIds = setOf(conversationId),
                    modifier = Modifier.weight(1f).fillMaxWidth(), fetch = { q ->
                        api.channelTimeline(conversationId, q).map {
                            TimelineEntry("item", it.timelineTs, conv?.network.orEmpty(), it)
                        }
                    },
                ) { result ->
                    val hit = result.item ?: return@ChatSearchPanel
                    val isCurrent = chatSearch.claimPick()
                    scope.launch {
                        try {
                            jumpToMessage(hit, isCurrent)
                        } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                    }
                }) return@ChatThreadBody
            if (active && loadingLatest) ChatHistoryProgress()
            val telegramTopic = conv?.takeIf { active && it.network == "telegram" && it.kind == "group" }
            if (telegramTopic != null) TelegramForumTopics(api, telegramTopic, profileId, onOpenConversation)

            if (active && conv?.isLocalSendThread() == true) {
                LocalSendChatControls(api, conversationId, localSendProfile, localSend, onError = { error = it })
            }
            val emailImagesThread = conv?.takeIf { it.id == conversationId && it.kind == "email_thread" && it.accountId.isNotBlank() }
                ?.let { channel ->
                    activeProfile?.takeIf { profiles?.loaded == true }
                        ?.let { RemoteImagesThread(conversationId, channel.accountId, it) }
                }
            val emailImages = rememberRemoteImages("conv:$conversationId", emailImagesThread, api)
            val emailParticipants = rememberEmailThreadParticipants(api, conv?.takeIf { it.kind == "email_thread" }?.id)
            EmailImagesBanner(api, emailImages)
            UnsubscribeBar(unsubscribe, onLeave = onBack)
            if (floating == null && conv?.id == conversationId) {
                ConversationMatterBar(listOf(conversationId), pendingSends.snackbar)
            }
            // A tracking chat's card floats over the timeline, collapsed to one line (tracking.md "Collapsed and expanded").
            val pinned = trackingCard.card?.takeIf { conv?.network == TrackingNetwork }
            // A Google Photos export email's import bar (google-photos.md "In the email's conversation").
            val gphotosStatus by GPhotosState.status.collectAsState()
            val exportHere = pinned == null && exportOf(gphotosStatus, listOf(conversationId)) != null
            // The standard chat status bar takes its own room above the timeline, so the email stays
            // readable below it (views.md "Chat status bar").
            if (exportHere) GPhotosExportBar(api, conversationId)
            val timelineNetwork = conv?.network.orEmpty()
            val firstUnreadId = unread?.firstUnreadId
            val timeline = remember(items, timelineNetwork, firstUnreadId, seenPositions) {
                chatTimelineRows(items, timelineNetwork, firstUnreadId, seenPositions)
            }
            val currentOnOpenProfile by rememberUpdatedState(onOpenProfile)
            // Remembered, so the message rows keep equal actions while typing or a streamed reply
            // reruns the list's content, and skip recomposing.
            val actions = remember(features, conversationId, profileId, api) { MessageActions(
                features = features,
                onReply = { editing = null; replyingTo = it },
                onReplyInThread = { nativeThreadRoot = it.channelThreadRoot.ifBlank { it.nativeId } },
                onEdit = { replyingTo = null; editing = it; draft = it.editableText().orEmpty() },
                onReact = { it, key -> scope.launch { error = toggleReaction(api, conversationId, it, key) } },
                onDelete = { it -> scope.launch { error = runAction { api.deleteForEveryone(conversationId, it.nativeId) } } },
                onQuoteTap = { nativeId ->
                    // The quoted message's row by its key, whatever rows sit below it.
                    val row = items.firstOrNull { it.nativeId == nativeId }?.let { rowKeys.indexOf(it.channelRowKey()) } ?: -1
                    if (row >= 0) {
                        opener.keepUserPosition()
                        scope.launch { listState.animateScrollToItem(row) }
                    }
                },
                onSender = { ident -> scope.launch { try { currentOnOpenProfile(api.personOfIdentity(ident)) } catch (e: Exception) { e.rethrowCancellation(); error = e.message } } },
                onForward = { it, to -> scope.launch { error = runAction { api.forward(it.nativeId, to, profileId) } } },
                onDeleteForMe = { it -> scope.launch { error = runAction {
                    api.deleteForMe(conversationId, it.nativeId, failedOnly = it.fromMe && it.sendStatus == "failed")
                } } },
                retry = { api.retryChatSend(it, profileId, openedAccountId()); reloadLatest() },
                onMarkUnread = { it ->
                    reading.markUnread(api, conversationId, scope, { error = it }, opener::apply) {
                        UnreadAction(it.id, api.markUnreadFrom(conversationId, it.nativeId))
                    }
                },
            ) }
            // The mux assistant's stored replies, read once per item list (mux-ai.md "Replies").
            val muxCache = remember(conversationId) { MuxAIReplyCache() }
            if (muxAI != null) {
                val stored = muxCache.of(items)
                LaunchedEffect(stored) { muxAI.stream = muxAI.stream.settled(stored.stored, stored.storedReasoning) }
            }
            // What a call row's tap and menu open (views.md "Bubbles"): the 1:1 person's call options
            // and this chat's Open in app link.
            val callRowContext = remember(callPerson, conv?.network, conv?.accountId, features.openUrl) {
                val links = conv?.let { c -> openInAppEntries(listOf(OpenInAppSource(c.network, c.accountId, c.lastActivityTs, features.openUrl))) }.orEmpty()
                CallRowContext(callPerson?.let { callOptions(it.identities, conv?.network.orEmpty(), chatLinks = links) }.orEmpty(), links,
                    saved = phoneContactKeys(callPerson?.identities.orEmpty()).isNotEmpty())
            }
            if (floating == null || floating.state.chatOpen) Box(
                Modifier.weight(1f).fillMaxWidth().chatThemeBackground(features),
            ) {
            ChatMessageTimeline(
                state = listState, reveal = reveal, rowKeys = rowKeys, opener = opener,
                topClearance = if (pinned != null) TrackingPillClearance else 0.dp,
                outgoing = immediateChatPreviews(api, conv?.let {
                    listOf(ImmediateChatRoute(conversationId, it.accountId, profileId ?: EverythingProfileId))
                }.orEmpty(), items),
                dismissOutgoing = api.immediateChatSends::remove,
                modifier = Modifier.fillMaxSize().loadEarlierOnScroll(listState) { loadEarlier(manual = false) },
            ) {
                val isGroup = conv?.kind != "dm"
                // The label is read inside the row, so a typing change recomposes only this row.
                item(key = "typing") {
                    val typing by rememberTypingLabel(api.typingStore, listOf(conversationId), isGroup)
                    TypingBubble(typing)
                }
                // The mux assistant's replies not stored yet, newest at the bottom. Each is keyed as its
                // stored item will be, so the stored item takes the same row (mux-ai.md "Replies").
                val muxStatus = muxAI?.stream?.status
                // The same item list as the rows below, so a reply is never both live and stored.
                val muxReplies = if (muxAI != null) muxCache.of(items) else MuxAIReplyCache.None
                val liveReplies = muxAI?.stream?.liveRows(muxReplies.stored).orEmpty()
                val liveReasoning = muxAI?.stream?.reasoning.orEmpty()
                    .filterNot { it.itemId in muxReplies.storedReasoning }.associateBy { it.replyId }
                liveReplies.asReversed().forEach { view ->
                    item(key = view.key, contentType = MuxAIReplyContentType) { MuxAIReplyRow(view, null, actions, ::openMuxLink) }
                    liveReasoning[view.itemId]?.let { summary ->
                        item(key = summary.key, contentType = "muxai_reasoning") { MuxAIReasoningRow(summary) }
                    }
                }
                val liveReplyIds = liveReplies.mapTo(HashSet()) { it.itemId }
                liveReasoning.values.toList().asReversed().filterNot { it.replyId in liveReplyIds }.forEach { summary ->
                    item(key = summary.key, contentType = "muxai_reasoning") { MuxAIReasoningRow(summary) }
                }
                // Pending scheduled messages, after the newest message (views.md "Pending scheduled messages").
                if (pendingSends.list.isNotEmpty()) item(key = "pending-sends") {
                    PendingSendBubbles(pendingSends, mapOf(conversationId to conv?.network.orEmpty())) { m ->
                        draft = m.text
                        pendingSends.startEdit(m)
                    }
                }
                val albums = timeline.albums
                val unreadRowId = unread?.firstUnreadId?.let(albums::visibleRowId)
                val runs = timeline.runs
                val deliveryTail = timeline.deliveryTail
                val readers = timeline.readers
                items.asReversed().forEach { item ->
                    val muxReply = muxReplies.byItem[item.id]
                    val reasoning = muxReplies.reasoning[item.id]
                    val contentType = when {
                        reasoning != null -> "muxai_reasoning"
                        muxReply != null -> MuxAIReplyContentType
                        else -> item.kind
                    }
                    item(key = reasoning?.key ?: muxReply?.key ?: item.id, contentType = contentType) { Column(searchHighlightModifier(item.id == searchHighlight)) {
                        // A tracking chat or trip gathers the emails and texts themselves (tracking.md "What is in a chat").
                        item.via?.let { TrackingViaLabel(it, onOpenConversation) }
                        val system = item.systemLine()
                        if (system != null) SystemLine(system)
                        else if (item.kind == "email") CompositionLocalProvider(LocalEmailReply provides { r -> emailReply = r },
                            LocalEmailThreadParticipants provides emailParticipants) {
                            val emailThread = conv?.takeIf { it.id == item.conversationId && it.kind == "email_thread" }
                            EmailBubble(api, item, reveal, emailThread?.title.orEmpty(),
                                onLeave = onBack, images = emailImages, onReport = { emailReport = item.reportTarget() },
                                onMarkedUnread = opener::apply)
                        }
                        else if (item.kind == "event") CalendarEventCard(api, item)
                        else if (item.kind == "call") CompositionLocalProvider(LocalCallRowContext provides callRowContext) { CallRow(item, conv?.network.orEmpty()) }
                        else if (reasoning != null) MuxAIReasoningRow(reasoning)
                        else if (item.kind == MuxAICardKind) MuxAICard(api, item, items, muxAI, onSettings = onOpenMuxSettings)
                        // A tracking update, with Open email or Open text (tracking.md "What is in a chat").
                        else if (item.kind == "tracking") TrackingUpdateRow(item, onOpenConversation)
                        // A GitHub comment (github.md "Rendering"); Reply quotes it in the posted comment.
                        else if (item.kind == "github") GitHubBubble(api, item,
                            onReply = { editing = null; replyingTo = it }, onError = { error = it },
                            sender = item.senderIdentityId?.let(senderAvatars::get), onOpenProfile = onOpenProfile)
                        // A mux assistant reply: the same bubble it streamed in (mux-ai.md "Replies").
                        else if (muxReply != null) MuxAIReplyRow(muxReply.withStatus(muxStatus), item, actions, ::openMuxLink)
                        else if (!albums.hides(item)) MessageRow(api, item, isGroup = isGroup, reveal = reveal,
                            network = conv?.network, account = accountLabel(LocalAccounts.current, item.accountId),
                            actions = actions, album = albums.albumOf(item),
                            senderAvatar = item.senderIdentityId?.let(senderAvatars::get),
                            directName = conv?.title.orEmpty().takeIf { !isGroup }.orEmpty(),
                            directAvatar = conv?.avatar.orEmpty().takeIf { !isGroup }.orEmpty(),
                            canRevealDeleted = item.conversationId == conversationId,
                            run = runs[item.id] ?: MessageRunPosition.Single,
                            deliveryItem = chatDeliveryItem(deliveryTail, item, albums),
                            readers = readers[item.id].orEmpty())
                        if (features.channelThreads && !albums.hides(item)) {
                            val alignment = if (item.fromMe) Alignment.End else Alignment.Start
                            NativeThreadLink(item, nativeThreadCounts[item.nativeId] ?: 0,
                                modifier = Modifier.align(alignment)) { nativeThreadRoot = it }
                        }
                    } }
                    if (unread != null && unreadRowId == item.id) {
                        item(UnreadDividerRowKey) { UnreadDivider(unread.count) }
                    }
                    timeline.dayStarts[item.id]?.let { ts ->
                        item(key = "chat-day:${item.id}") { ChatDayDivider(ts) }
                    }
                }
                if (hasOlder && items.isNotEmpty()) item(key = "earlier-history") {
                    EarlierMessagesButton(loadingOlder, olderFailed) { loadEarlier(manual = true) }
                }
                if (!loadingLatest && latestLoadError == null && conv != null && items.isEmpty() &&
                    liveReplies.isEmpty() && pendingSends.list.isEmpty()) item(key = "empty-history") {
                    Text("No messages yet.", Modifier.padding(16.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            pinned?.let { card ->
                TrackingPinnedCard(card, trackingPill, Modifier.align(Alignment.TopCenter)) {
                    if (card.kind == "trip") TripCard(api, card, onOpenConversation, onChanged = {}, onError = { error = it }, embedded = true)
                    else TrackingStatusCard(card, onOpenConversation, embedded = true, onSplit = {
                        scope.launch { error = runAction { api.trackingSplitAuto(card.conversationId) } }
                    })
                }
            }
            }
            latestLoadError?.let {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = 12.dp)) {
                    Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.weight(1f, fill = false))
                    TextButton(onClick = { dirty.trySend(Unit) }) { Text("Retry") }
                }
            }
            (error ?: chatActions.error)?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            ReceiptBanner(api, listOf(conversationId), { features })
            chatActions.Dialogs()
            TypingSender(api, conversationId, if (editing == null) draft else "", enabled = features.typing && features.sendTyping)
            // After every send the newest message comes into view, also once it arrives (views.md "Composer").
            val toNewest = rememberScrollToNewest(listState, items.lastOrNull()?.id, opener)
            // The conversation's "always translate and send" setting applies here too (views.md).
            val translateSend = rememberTranslateSend(api, conversationId, draft, { draft = it }) { text ->
                val replyTo = replyingTo
                api.sendMessage(conversationId, text, replyTo?.nativeId, profileId = profileId,
                    openedAccountId = openedAccountId()).also {
                    replyingTo = null
                    if (reloadLatest()) toNewest()
                }
            }
            translateSend.Sheet()
            val composeConversation = conv ?: return@ChatThreadBody
            if (composeConversation.network == "imessage") {
                SystemSourcesHook.openMessages?.let { open ->
                    TextButton(onClick = open) { Text("Open Messages") }
                }
                return@ChatThreadBody
            }
            if (composeConversation.network == PhoneSmsNetwork || composeConversation.network == PhoneNetwork ||
                composeConversation.network == "gmessages" && !hasMessagesAccount(LocalAccounts.current, composeConversation.accountId)
            ) return@ChatThreadBody
            // The shared composer (views.md "Composer"): toolbar above, rounded field, Send on the right.
            // A calendar event has nothing to send to (calendar-meetings.md).
            if (conv?.kind == "event") return@ChatThreadBody
            // Nor does a Quick Share device: most only watches arrivals (nearby-share.md).
            if (conv?.network == ArrivalsNetwork) return@ChatThreadBody
            // Nor does a tracking chat: most only reads what it finds (tracking.md "What the user sees").
            if (conv?.network == TrackingNetwork) return@ChatThreadBody
            if (conv?.network in ReceiveOnlyEmailNetworks &&
                LocalAccounts.current.none { it.id == conv?.accountId && it.outgoingSmtp }
            ) return@ChatThreadBody
            // The provider list also contains local models that have never been selected.
            if (muxAI != null && muxAI.providers?.let { it.current?.ready != true } == true) {
                MuxAINoAccount(onAdd = onOpenMuxSettings)
                return@ChatThreadBody
            }
            val channel = PersonChannel(id = conversationId, accountId = conv?.accountId.orEmpty(), network = conv?.network.orEmpty(),
                kind = conv?.kind.orEmpty(), title = conv?.title.orEmpty())
            // Suggested replies above the composer while the last message is theirs (views.md "Composer").
            val replySettings = rememberReplySettings(api)
            // Only where the composer's Send works now (the core's send flag), so a tap never fails on routing.
            val composerCanSuggest = pendingSends.editing == null && emailReply == null && features.replySendBlock() == null
            val chipsShown = composerCanSuggest && replyChipsShown(replySettings, conv, items, draft, replyingTo != null, editing != null)
            val incomingShown = composerCanSuggest && !features.incognito &&
                replyChipsShown(replySettings?.copy(learned = true), conv, items, draft, replyingTo != null, editing != null)
            val replyChips = rememberReplySuggestions(api, conversationId, items.lastOrNull()?.id, chipsShown, items.lastOrNull()?.replyTurnHash())
            ReplyComposer(listOf(channel), emptyList(), ReplyTarget.Existing(channel), sending = false, onPick = {},
                draft = draft, onDraft = { draft = it },
                draftMentions = draftState.mentionContext, onMentionDraft = { text, mentions ->
                    if (text.isNotEmpty() && text != draft) floating?.state?.showChat()
                    draftState.setComposerText(text, mentions)
                },
                allowMentions = editing == null,
                emailReply = emailReply, onCancelEmailReply = { emailReply = null },
                // Send later… and Translate… sit in the Send dropdown as modes (views.md "Composer").
                onSchedule = if (editing == null && emailReply == null && conv?.kind != "email_thread" && conv?.network != "steam" && muxAI == null) { text, due, original -> pendingSends.schedule(conversationId, text, due, original) } else null,
                pending = pendingSends,
                translate = translateSend.takeIf { editing == null && emailReply == null && conv?.kind != "email_thread" && muxAI == null },
                messageExpiryAvailable = active,
                api = api, onSentInMode = { toNewest(); scope.launch { reloadLatest() } },
                contextBar = {
                    if (muxAI != null && (floating == null || floating.state.chatOpen)) MuxAIComposerBar(api, muxAI)
                    val turn = latestPersonReplyItem(items)
                    val activation = if (chipsShown && turn != null) ReplyChipActivation(channel, profileId, turn.id, turn.replyTurnHash()) else null
                    val incomingActivation = if (incomingShown && turn != null)
                        ReplyChipActivation(channel, profileId, turn.id, turn.replyTurnHash(), exactSource = true) else null
                    SendableReplyChips(api, replyChips, activation,
                        current = {
                            activeNow && profileNow == profileId && conv?.id == conversationId &&
                                conv?.accountId == channel.accountId && conv?.network == channel.network &&
                                draft.isBlank() && replyingTo == null && editing == null && emailReply == null && pendingSends.editing == null
                        }, onEdit = { draft = it }, normalSend = { convId, text ->
                            api.sendMessage(convId, text, profileId = profileId, muxAIReadOnly = true)
                        },
                        // A direct chip send can start a read-only assistant turn.
                        accepted = { error = null; muxAI?.started(); if (reloadLatest()) toNewest() }, onError = { error = it },
                        ownerKey = listOf("channel", conversationId, profileId), incomingActivation = incomingActivation)
                    replyingTo?.let { r -> ComposeContextBar("Replying to ${if (r.fromMe) "yourself" else r.senderName.ifBlank { conv?.title.orEmpty() }}", r.summary) { replyingTo = null } }
                    editing?.let { e -> ComposeContextBar("Editing", e.summary) { editing = null; draft = "" } }
                },
                leading = {
                    val showMedia = floating == null || floating.state.chatOpen
                    if (editing == null && showMedia) {
                        val threadWithoutFiles = conv?.kind == "email_thread" || conv?.network == "github"
                        ComposerMediaButtons(api, conversationId, composerMedia(features).takeUnless { threadWithoutFiles },
                            onInsertText = { draft += it }, replyTo = { replyingTo?.nativeId },
                            onSent = { replyingTo = null; scope.launch { if (reloadLatest()) toNewest() } },
                            onError = { error = it }, textAfterFiles = muxAI != null,
                            supportsSeparateText = features.known && (features.chat || muxAI != null || conv?.isNearbyDeviceThread() == true),
                            onAttachmentSent = { quoted, withText ->
                                if (replyingTo?.nativeId == quoted) replyingTo = null
                                if (withText) muxAI?.started()
                                scope.launch { if (reloadLatest()) toNewest() }
                            },
                            talkGroup = conv?.kind == "group", talkMux = muxAI != null,
                            shareKey = ShareDestination.Chat(conversationId).key, mediaKnown = features.known || threadWithoutFiles,
                            immediatePreview = features.composerPreview, immediateQuote = { replyingTo },
                            onImmediatePreview = { quoted ->
                                if (replyingTo?.nativeId == quoted) replyingTo = null
                                toNewest()
                            },
                            restoreImmediateQuote = { native ->
                                if (replyingTo == null && native != null) replyingTo = items.firstOrNull { it.nativeId == native }
                            })
                    }
                },
                talkTextLimit = features.maxTextLength,
                onTalkSend = { text, mentions ->
                    check(activeNow && profileNow == profileId && editing == null) { "The selected chat is no longer ready to send" }
                    val mail = emailReply
                    val item = if (mail != null) api.emailReply(mail.itemId, mail.all, text, profileId)
                        else if (floating != null) floating.send(api, conversationId, text)
                        else api.sendMessage(conversationId, text, replyingTo?.nativeId, mentions, profileId)
                    replyingTo = null
                    emailReply = null
                    error = null
                    if (mail == null) muxAI?.started()
                    if (item != null && item.conversationId == conversationId && items.none { it.id == item.id }) {
                        items = (items + item).sortedWith(compareBy(Item::timelineTs, Item::id))
                    }
                    dirty.trySend(Unit)
                    toNewest()
                },
                onSend = { mentions ->
                    if (mentions == null && editing == null && emailReply == null && translateSend.interceptSend()) return@ReplyComposer
                    val original = draft
                    val originalMentions = draftState.mentionContext
                    val text = original.trim()
                    draft = ""
                    val replyTo = replyingTo
                    val edit = editing
                    val mail = emailReply
                    val immediateRoute = channel.takeIf {
                        features.composerPreview && edit == null && mail == null && floating == null && mentions == null
                    }?.let { ImmediateChatRoute(it.id, it.accountId, profileId ?: EverythingProfileId) }
                    var mayRestore = immediateRoute == null
                    replyingTo = null
                    editing = null
                    emailReply = null
                    scope.launch {
                        submitChannelComposer(
                            submit = {
                                when {
                                    mail != null -> api.emailReply(mail.itemId, mail.all, text, profileId)
                                    edit != null -> {
                                        api.editMessage(conversationId, edit.nativeId, text)
                                        null
                                    }
                                    floating != null -> floating.send(api, conversationId, text)
                                    immediateRoute != null -> {
                                        toNewest()
                                        try {
                                            api.sendImmediateComposerText(immediateRoute, text, replyTo, openedAccountId())
                                        } catch (e: CoreError) {
                                            mayRestore = e.code == NotQueued
                                            throw e
                                        }
                                    }
                                    else -> api.sendMessage(conversationId, text, replyTo?.nativeId, mentions, profileId,
                                        openedAccountId = openedAccountId().takeIf { mentions == null })
                                }
                            },
                            onAccepted = { item ->
                                error = null
                                if (edit == null && mail == null) muxAI?.started()
                                if (item != null && item.conversationId == conversationId && items.none { it.id == item.id }) {
                                    items = (items + item).sortedWith(compareBy(Item::timelineTs, Item::id))
                                }
                                dirty.trySend(Unit)
                                toNewest()
                            },
                            onRejected = { message ->
                                error = message
                                if (mayRestore && profileNow == profileId && draft.isEmpty() &&
                                    replyingTo == null && editing == null && emailReply == null
                                ) {
                                    draftState.setComposerText(original, originalMentions)
                                    replyingTo = replyTo
                                    editing = edit
                                    emailReply = mail
                                }
                            },
                        )
                    }
                })
        }
        }
    }
    val channelForThread = conv
    val rootForThread = nativeThreadRoot
    if (active && channelForThread != null && rootForThread != null) {
        ChannelThreadPanel(api, channelForThread, rootForThread, profileId) {
            nativeThreadRoot = null
            dirty.trySend(Unit)
        }
    }
    emailReport?.let { target ->
        EmailReportDialog(api, target, onDismiss = { emailReport = null }, onApplied = { unsubscribe?.reload() },
            // The thread was this view's only content: return to the previous screen (email.md "Report an email").
            viewConversationIds = setOf(conversationId), onCloseView = onBack)
    }
}

internal suspend fun submitChannelComposer(
    submit: suspend () -> Item?,
    onAccepted: (Item?) -> Unit,
    onRejected: (String) -> Unit,
) {
    val item = try {
        submit()
    } catch (e: Exception) {
        e.rethrowCancellation()
        onRejected(e.message ?: "Failed")
        return
    }
    onAccepted(item)
}

internal fun Conversation.isGitHubThread(): Boolean = kind == "thread" && network == "github"

internal fun Conversation.isLocalSendThread(): Boolean = kind == "dm" && network == "localsend"

internal fun Conversation.isKdeConnectThread(): Boolean = kind == "dm" && network == "kdeconnect"

internal fun Conversation.isNearbyDeviceThread(): Boolean = isKdeConnectThread() || isLocalSendThread()

internal fun Conversation.hasThreadProfile(): Boolean = kind == "email_thread" || isGitHubThread()

internal fun Conversation.channelProfilePerson(nearbyPerson: Long?): Long? =
    if (isNearbyDeviceThread()) nearbyPerson else threadPersonId.takeIf { kind == "dm" }

@Composable
internal fun ChannelProfileTitle(
    personId: Long?,
    onOpenProfile: (Long) -> Unit,
    onOpenGroup: (() -> Unit)? = null,
    content: @Composable () -> Unit,
) {
    Column(when {
        personId != null -> Modifier.clickable(onClickLabel = "Open contact profile") { onOpenProfile(personId) }
        onOpenGroup != null -> Modifier.clickable(onClickLabel = "Open group profile", onClick = onOpenGroup)
        else -> Modifier
    }) { content() }
}

internal fun channelUsesChatHeader(c: Conversation): Boolean =
    (c.kind == "dm" || c.kind == "group") && c.threadKind != "marketplace" && c.network != TrackingNetwork

internal fun channelHeaderSourceLabel(c: Conversation, accounts: List<Account>): String? =
    if (channelUsesChatHeader(c)) accountLabel(accounts, c.accountId)
    else networkWithAccount(accounts, c.network, c.accountId)

@Composable
private fun ChannelSourceSubtitle(api: Api, c: Conversation, sourceOnAvatar: Boolean) {
    val label = channelHeaderSourceLabel(c, LocalAccounts.current)
    val nearby = c.network == "bitchat"
    if (label != null || nearby) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            if (!sourceOnAvatar) NetworkIcon(c.network, 12)
            if (label != null) Text(label, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (nearby) BitchatNearbyChip(api)
        }
    }
}

/** Tracking uses its hub picture or the same fallback avatar. */
fun chatHeaderPicture(c: Conversation): String? = if (c.network == TrackingNetwork) c.avatar else null
