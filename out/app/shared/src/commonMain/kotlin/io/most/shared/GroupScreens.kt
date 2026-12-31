package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.Channel.Factory.CONFLATED
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject

/**
 * A merged group (views.md "Merged groups"): one timeline interleaving every member conversation,
 * with source badges and sender names, and a Send button whose dropdown picks the conversation.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun GroupScreen(
    api: Api,
    conversationId: Long,
    onBack: () -> Unit,
    onOpenProfile: (Long) -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
    initialNetworks: List<String> = emptyList(),
    initialAccountIds: List<String> = emptyList(),
) {
    // The networks shown: a filtered hub passes the networks of the row it opened (views.md).
    val nets = initialNetworks
    val network = nets.singleOrNull()
    val profileId = LocalProfiles.current?.scopeId
    val netsNow by rememberUpdatedState(nets)
    val chatSearch = rememberChatSearch(conversationId)
    var highlight by remember { mutableStateOf<Long?>(null) }
    var group by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf<GroupDetail?>(null) }
    var entries by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf<List<TimelineEntry>>(emptyList()) }
    var loadingLatest by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf(true) }
    var latestLoadError by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf<String?>(null) }
    var hasOlder by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf(true) }
    var loadingOlder by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf(false) }
    var olderFailed by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf(false) }
    var requestedEarlier by remember(api, conversationId, profileId, nets, initialAccountIds) { mutableStateOf(false) }
    var reply by remember { mutableStateOf<ReplyTarget?>(null) }
    var sending by remember { mutableStateOf(false) }
    val draftState = rememberDraft(api, threadId = "c:$conversationId")
    var draft by draftState
    var error by remember { mutableStateOf<String?>(null) }
    var emailReport by remember { mutableStateOf<EmailReportTarget?>(null) }
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    // The rows' keys, so jumps find a row by key, never by counting positions.
    val rowKeys = remember { RowKeys() }
    // Message bubbles, actions and media (views.md "Message bubbles"), shared with the channel view.
    val timeline = rememberTimelineActions(api) { error = it }
    val reveal = rememberTimeReveal()
    val refresh = remember { Channel<Unit>(CONFLATED) }
    val opener = rememberUnreadOpener(conversationId, scope)
    val reading = rememberReadOpening()
    val active = LocalScreenActive.current
    val activeNow by rememberUpdatedState(active)
    val profileNow by rememberUpdatedState(profileId)
    LaunchedEffect(active) { if (active) refresh.trySend(Unit) }

    suspend fun reload() {
        val g = api.group(conversationId, profileId, nets, initialAccountIds)
        group = g
        val cur = reply
        reply = g.conversations.firstOrNull { cur is ReplyTarget.Existing && it.id == cur.channel.id }?.let { ReplyTarget.Existing(it) }
            ?: g.conversations.firstOrNull { it.id == g.replyConversationId }?.let { ReplyTarget.Existing(it) }
            ?: g.conversations.firstOrNull()?.let { ReplyTarget.Existing(it) }
        val page = api.groupTimeline(conversationId, TimelineQuery(accountIds = initialAccountIds,
            networks = nets, limit = MergedHistoryPage + 1))
        val latest = page.historyPage(MergedHistoryPage)
        val oldest = latest.firstOrNull()
        val latestIDs = latest.mapTo(HashSet()) { it.item?.id }
        entries = if (requestedEarlier) entries.filter {
            it.item?.id !in latestIDs && (oldest == null || it.ts < oldest.ts ||
                it.ts == oldest.ts && it.personCursor() < oldest.personCursor())
        } + latest else latest
        if (!requestedEarlier) hasOlder = page.size > MergedHistoryPage
        loadingLatest = false
        // Open at the unread divider before marking read (views.md "Message bubbles").
        val counts = g.conversations.associate { it.id to it.unreadCount }
        opener.onLoaded(listState, counts, { entries.mapNotNull { it.item } },
            loadAnchors = { api.loadUnreadAnchors(counts) },
            rowOf = { rowKeys.indexOf(UnreadDividerRowKey) })
        for (c in g.conversations) if (c.unreadCount > 0) {
            // The app may have left the screen during the read; what arrives then stays unread until it is back.
            AppForeground.await()
            if (activeNow) reading.read(api, c.id) { activeNow }
        }
    }

    LaunchedEffect(api, conversationId, nets, initialAccountIds, profileId) {
        launch {
            api.client.events.collect { evt ->
                val t = evt.type()
                if (t == "core.ready" || t == "hub.changed" || t == "people.changed") refresh.trySend(Unit)
                if (t == "item.added" || t == "item.changed" || t == "conversation.changed") {
                    val conv = evt.long("conversation_id") ?: (evt["conversation"] as? JsonObject)?.long("id")
                    val g = group
                    if (conv == null || g == null || g.conversations.any { it.id == conv }) refresh.trySend(Unit)
                }
            }
        }
        refresh.trySend(Unit)
        refresh.receiveAsFlow().collect {
            AppForeground.await() // no core reads while the app is in the background; one refresh on return
            refresh.tryReceive() // this read also covers a change that arrived during the wait
            loadingLatest = true
            latestLoadError = null
            try { reload(); error = null } catch (e: Exception) {
                e.rethrowCancellation()
                if (loadingLatest) latestLoadError = e.message?.takeIf { it.isNotBlank() } ?: "Could not load messages."
                else error = e.message
            } finally {
                loadingLatest = false
            }
            delay(400)
        }
    }
    fun loadEarlier(manual: Boolean) {
        val first = entries.firstOrNull() ?: return
        if (!activeNow || !hasOlder || loadingOlder || olderFailed && !manual) return
        val asked = netsNow
        loadingOlder = true
        requestedEarlier = true
        scope.launch {
            try {
                val older = api.groupTimeline(conversationId, TimelineQuery(accountIds = initialAccountIds,
                    networks = asked, beforeTs = first.ts, beforeId = first.personCursor(), limit = MergedHistoryPage + 1))
                if (activeNow && profileNow == profileId &&
                    entries.firstOrNull()?.let(::personTimelineKey) == personTimelineKey(first)) {
                    prependOlder(entries, older.historyPage(MergedHistoryPage), asked, netsNow)?.let { merged ->
                        hasOlder = older.size > MergedHistoryPage && merged.size > entries.size
                        entries = merged
                        olderFailed = false
                    }
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                olderFailed = true
            } finally {
                loadingOlder = false
            }
        }
    }

    val g = group
    val aiPage = muxAIGroupPage(g, MuxAIPage.GroupChat, nets, initialAccountIds)
    ReportMuxPageSelection(aiPage) {
        aiPage?.context?.visibleMessageIds(listState.visibleMuxMessageRows(),
            entries.asReversed().asSequence().mapNotNull { it.item }, { personRowKey(it.id) }).orEmpty()
    }
    val instructionTarget = aiPage?.context?.let { context ->
        if (g?.merged == true) ConversationInstructionTarget(groupId = context.groupId)
        else context.conversationIds?.singleOrNull()?.let { ConversationInstructionTarget(conversationId = it) }
    }
    val instructionEditor = rememberConversationInstructionEditor(api, instructionTarget)
    instructionEditor?.Dialog()
    val accounts = LocalAccounts.current
    val accountsNow by rememberUpdatedState(accounts)
    // Pending scheduled messages of the group's conversations (views.md "Pending scheduled messages").
    val senderAvatars = rememberGroupSenderAvatars(api, remember(entries) { entries.mapNotNull { it.item } })
    val seenPositions = rememberChatReadPositions(
        api, groupId = conversationId.takeIf { g != null }, groupSources = g?.conversations.orEmpty().map { it.id }.toSet(),
        exactGroup = false, networks = nets, accountIds = initialAccountIds,
    )
    val pendingSends = rememberPendingSends(api, g?.conversations?.map { it.id }?.toSet().orEmpty())
    // Open in <Network>, for the member chats that have a link (views.md "Open in app"). A call row
    // opens its chat in the network's app with the same links (views.md "Bubbles").
    val openInApp = rememberOpenInApp(api, g?.conversations.orEmpty())
    val callRowContext = remember(openInApp) { CallRowContext(openInApp = openInApp) }
    fun badgeChannel(item: Item): PersonChannel? {
        if (sending || pendingSends.editing != null || timeline.editing?.let { it.conversationId != item.conversationId } == true) return null
        return group?.conversations?.singleOrNull { channel ->
            channel.id == item.conversationId && channel.accountId == item.accountId &&
                (initialAccountIds.isEmpty() || channel.accountId in initialAccountIds) &&
                (netsNow.isEmpty() || channel.network in netsNow) && channel.canUseComposer(accountsNow)
        }
    }
    Scaffold(topBar = {
        TopAppBar(
            title = {
                Row(Modifier.clickable { onOpenProfile(conversationId) }, verticalAlignment = Alignment.CenterVertically) {
                    if (g != null) {
                        val members = remember(g.members) { g.members.map { it.avatarMember() } }
                        GroupPicture(g.title, g.avatar, members, api, size = 34)
                    }
                    Spacer(Modifier.width(8.dp))
                    Column {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(g?.title?.ifBlank { null } ?: "Group", maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                            TimelineFilterMark(nets)
                        }
                        if (g != null) NetworkBadges(g.conversations.map { it.network }.distinct())
                    }
                }
            },
            navigationIcon = { if (LocalConversationBackVisible.current) IconButton(onClick = onBack) { Icon(Glyphs.Back, contentDescription = "Back", modifier = Modifier.size(22.dp)) } },
            actions = {
                val openUrl = rememberUrlOpener { error = it }
                ChatSearchButton(chatSearch)
                ThreadMenuButton(api, conversationId = conversationId, extra = { dismiss ->
                    ThreadPinMenuItem(api, scope, conversationId = conversationId, dismiss = dismiss)
                    instructionEditor?.MenuItem(dismiss)
                    OpenInAppMenuItems(openInApp, dismiss, openUrl)
                })
            },
        )
    }, snackbarHost = { androidx.compose.material3.SnackbarHost(pendingSends.snackbar) }) { padding ->
        ChatThreadBody(padding) {
            val emailImages = rememberRemoteImages("group:$conversationId")
            EmailImagesBanner(api, emailImages)
            if (chatSearch.open && ChatSearchPanel(
                    api, chatSearch, "Search this group", g?.conversations.orEmpty().filter { initialAccountIds.isEmpty() || it.accountId in initialAccountIds }
                        .map { it.network }, nets, accountIds = initialAccountIds,
                    conversationIds = g?.conversations?.mapTo(mutableSetOf()) { it.id },
                    modifier = Modifier.weight(1f).fillMaxWidth(), fetch = { q -> api.groupTimeline(conversationId, q) },
                ) { result ->
                    val hit = result.item ?: return@ChatSearchPanel
                    val isCurrent = chatSearch.claimPick()
                    scope.launch {
                        try {
                            val since = rowKeys.version
                            val page = entries.takeIf { rows -> rows.any { it.item?.id == hit.id } } ?: jumpPage(hit, { q -> api.groupTimeline(conversationId, q) }, nets, initialAccountIds)
                            if (!isCurrent() || page.none { it.item?.let { item -> item.id == hit.id && !item.redacted } == true }) return@launch
                            entries = page
                            requestedEarlier = true
                            hasOlder = true
                            val target = groupAlbums(page.mapNotNull { it.item }).visibleRowId(hit)
                            highlight = target
                            chatSearch.close()
                            opener.keepUserPosition()
                            rowKeys.awaitIndex(personRowKey(target), since)?.let { listState.scrollToItem(it) }
                        } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                    }
                }) return@ChatThreadBody
            ConversationMatterBar(g?.conversations.orEmpty()
                .filter { (nets.isEmpty() || it.network in nets) && (initialAccountIds.isEmpty() || it.accountId in initialAccountIds) }
                .map { it.id }, pendingSends.snackbar)
            if (active && loadingLatest) ChatHistoryProgress()
            Box(Modifier.weight(1f).fillMaxWidth()) {
            ChatMessageTimeline(
                state = listState, reveal = reveal, rowKeys = rowKeys, opener = opener,
                outgoing = immediateChatPreviews(api, g?.conversations.orEmpty()
                    .filter { (nets.isEmpty() || it.network in nets) && (initialAccountIds.isEmpty() || it.accountId in initialAccountIds) }
                    .map { ImmediateChatRoute(it.id, it.accountId, profileId ?: EverythingProfileId) },
                    entries.mapNotNull { it.item }),
                dismissOutgoing = api.immediateChatSends::remove,
                modifier = Modifier.fillMaxSize().loadEarlierOnScroll(listState) { loadEarlier(manual = false) },
            ) {
                val reversed = entries.asReversed()
                val items = entries.mapNotNull { it.item }
                val albums = groupAlbums(items) // views.md "Albums"
                val unread = opener.mark
                val unreadRowId = unread?.firstUnreadId?.let(albums::visibleRowId)
                val unreadIndex = reversed.indexOfFirst { it.item != null && it.item.id == unreadRowId }
                val dayStarts = chatDayStarts(entries, { it.item?.id }, { e ->
                    e.ts.takeIf { e.item?.let { item -> !albums.hides(item) } == true }
                })
                val runs = timelineMessageRuns(entries, albums, opener.mark?.firstUnreadId)
                val deliveryTail = chatMessageTail(entries)?.item
                val readers = visibleChatReadPositions(seenPositions, items, albums)
                val shownGroupChannels = g?.conversations.orEmpty().filter { nets.isEmpty() || it.network in nets }
                val showSources = showTimelineSources(shownGroupChannels.map { it.id }, entries)
                if (pendingSends.list.isNotEmpty()) item(key = "pending-sends") {
                    val convs = g?.conversations.orEmpty()
                    PendingSendBubbles(pendingSends, convs.associate { it.id to it.network }) { m ->
                        convs.firstOrNull { it.id == m.conversationId }?.let { reply = ReplyTarget.Existing(it) }
                        draft = m.text
                        pendingSends.startEdit(m)
                    }
                }
                itemsAroundUnreadDivider(reversed.size, { i -> personRowKey(reversed[i].item?.id) },
                    unread, unreadIndex, dayStarts[unreadRowId]) { i ->
                    val e = reversed[i]
                    val item = e.item ?: return@itemsAroundUnreadDivider
                    if (albums.hides(item)) return@itemsAroundUnreadDivider
                    val sourceNetwork = e.network.ifBlank { item.accountId.substringBefore(':') }
                    val sourceAccount = accountLabel(accounts, item.accountId)
                    val selectSource = if (badgeChannel(item) != null) {
                        {
                            badgeChannel(item)?.let { channel ->
                                if (timeline.replyingTo?.conversationId != channel.id) timeline.replyingTo = null
                                reply = ReplyTarget.Existing(channel)
                            }
                            Unit
                        }
                    } else null
                    val onSender = { ident: Long -> scope.launch { try { onOpenPerson(api.personOfIdentity(ident)) } catch (ex: Exception) { ex.rethrowCancellation(); error = ex.message } }; Unit }
                    Column {
                    if (item.id != unreadRowId) ChatDayDivider(dayStarts[item.id])
                    Box(if (item.id == highlight) Modifier.clip(RoundedCornerShape(16.dp))
                        .background(MaterialTheme.colorScheme.tertiaryContainer.copy(alpha = 0.5f)).padding(4.dp) else Modifier) {
                        val system = item.systemLine()
                        if (system != null) {
                            SystemLine(system)
                        } else if (item.kind == "message") {
                            MessageRow(api, item, isGroup = true, reveal = reveal, album = albums.albumOf(item),
                                actions = timeline.actionsFor(item,
                                    onReply = { r -> g?.conversations?.firstOrNull { it.id == r.conversationId }?.let { reply = ReplyTarget.Existing(it) } },
                                    onEdit = { draft = it.editableText().orEmpty() },
                                    onMarkedUnread = { it, n -> opener.moveTo(it.id, n) },
                                    onSender = onSender),
                                network = sourceNetwork, account = sourceAccount, onSelectSource = selectSource,
                                senderAvatar = item.senderIdentityId?.let(senderAvatars::get), canRevealDeleted = true,
                                run = runs[item.id] ?: MessageRunPosition.Single,
                                deliveryItem = chatDeliveryItem(deliveryTail, item, albums),
                                readers = readers[item.id].orEmpty())
                        } else if (item.kind == "email") {
                            EmailBubble(api, item, reveal, images = emailImages,
                                onReport = { emailReport = item.reportTarget() }, onSelectSource = selectSource,
                                onMarkedUnread = opener::apply)
                        } else if (item.kind == "event") {
                            CalendarEventCard(api, item)
                        } else if (item.kind == "call") {
                            CompositionLocalProvider(LocalCallRowContext provides callRowContext) { CallRow(item, e.network) }
                        } else RevealRow(reveal, item.ts) {
                            GroupBubble(api, item, sourceNetwork.takeIf { showSources }.orEmpty(), sourceAccount, selectSource, onSender)
                        }
                    }
                    }
                }
                if (hasOlder && entries.isNotEmpty()) item(key = "earlier-history") {
                    EarlierMessagesButton(loadingOlder, olderFailed) { loadEarlier(manual = true) }
                }
                if (!loadingLatest && latestLoadError == null && g != null && entries.isEmpty() && pendingSends.list.isEmpty()) {
                    item(key = "empty-history") { Text("No messages yet.", Modifier.padding(16.dp)) }
                }
            }
            }
            latestLoadError?.let {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = 12.dp)) {
                    Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.weight(1f, fill = false))
                    TextButton(onClick = { refresh.trySend(Unit) }) { Text("Retry") }
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
            val target = (reply as? ReplyTarget.Existing)?.takeIf { it.channel.canUseComposer(accounts) }
            val toNewest = rememberScrollToNewest(listState, entries.lastOrNull()?.item?.id, opener)
            val translateSend = rememberTranslateSend(api, target?.channel?.id, draft, { draft = it }) { text ->
                target?.let { t ->
                    timeline.send(t.channel.id, text).also { refresh.trySend(Unit); toNewest() }
                }
            }
            translateSend.Sheet()
            if (g != null && target != null) {
                ReplyComposer(g.conversations, emptyList(), target, sending, onPick = { reply = it }, draft = draft, onDraft = { draft = it },
                    draftMentions = draftState.mentionContext, onMentionDraft = draftState::setComposerText,
                    allowMentions = timeline.editing == null,
                    leading = {
                        ComposerMediaButtons(api, target.channel.id, composerMedia(target, timeline::featuresFor), onInsertText = { draft += it },
                            replyTo = { timeline.replyingTo?.takeIf { it.conversationId == target.channel.id }?.nativeId },
                            onSent = { timeline.replyingTo = null; refresh.trySend(Unit) }, onError = { error = it },
                            talkGroup = true, mediaKnown = timeline.featuresFor(target.channel.id).known,
                            supportsSeparateText = timeline.featuresFor(target.channel.id).chat,
                            immediatePreview = timeline.featuresFor(target.channel.id).composerPreview,
                            immediateQuote = { timeline.replyingTo },
                            onImmediatePreview = { quoted ->
                                if (timeline.replyingTo?.nativeId == quoted) timeline.replyingTo = null
                                toNewest()
                            },
                            restoreImmediateQuote = { native ->
                                if (timeline.replyingTo == null && native != null) timeline.replyingTo = entries
                                    .firstNotNullOfOrNull { row -> row.item?.takeIf { it.nativeId == native && it.conversationId == target.channel.id } }
                            },
                            onAttachmentSent = { quoted, _ ->
                                if (timeline.replyingTo?.nativeId == quoted) timeline.replyingTo = null
                                refresh.trySend(Unit)
                                toNewest()
                            })
                    },
                    onSchedule = { text, due, original -> pendingSends.schedule(target.channel.id, text, due, original) },
                    pending = pendingSends,
                    messageExpiryAvailable = active,
                    translate = translateSend, api = api, onSentInMode = { toNewest(); refresh.trySend(Unit) },
                    contextBar = {
                        // Suggested replies for the chat the Send dropdown targets (views.md "Composer").
                        TargetReplyChips(api, target, conversationId, profileId, entries.mapNotNull { it.item }, draft,
                            timeline.replyingTo != null, timeline.editing != null,
                            idle = !sending && pendingSends.editing == null,
                            current = {
                                val selected = (reply as? ReplyTarget.Existing)?.channel
                                activeNow && profileNow == profileId && !sending && draft.isBlank() &&
                                    timeline.replyingTo == null && timeline.editing == null && pendingSends.editing == null &&
                                    selected?.id == target.channel.id && selected.accountId == target.channel.accountId &&
                                    selected.network == target.channel.network &&
                                    (initialAccountIds.isEmpty() || selected.accountId in initialAccountIds) &&
                                    (netsNow.isEmpty() || selected.network in netsNow)
                            }, onPick = { draft = it }, normalSend = { conv, text -> api.sendMessage(conv, text, profileId = profileId, muxAIReadOnly = true) },
                            accepted = { error = null; refresh.trySend(Unit); toNewest() }, onError = { error = it })
                        timeline.ContextBar(onCancelEdit = { draft = "" }, receiptChats = g.conversations.filter {
                            (nets.isEmpty() || it.network in nets) && (initialAccountIds.isEmpty() || it.accountId in initialAccountIds)
                        }.map { it.id }) },
                    talkTextLimit = timeline.featuresFor(target.channel.id).maxTextLength,
                    onTalkSend = { text, mentions ->
                        check(activeNow && profileNow == profileId && !sending) { "The selected chat is no longer ready to send" }
                        timeline.send(target.channel.id, text, mentions)
                        error = null
                        refresh.trySend(Unit)
                        toNewest()
                    },
                    onSend = { mentions ->
                    if (mentions == null && translateSend.interceptSend()) return@ReplyComposer
                    val original = draft
                    val originalMentions = draftState.mentionContext
                    val text = original.trim()
                    val channel = target.channel
                    val immediateRoute = channel.takeIf {
                        mentions == null && timeline.editing == null && timeline.featuresFor(it.id).composerPreview
                    }?.let { ImmediateChatRoute(it.id, it.accountId, profileId ?: EverythingProfileId) }
                    val quote = immediateRoute?.let { route -> timeline.replyingTo?.takeIf { it.conversationId == route.conversationId } }
                    draft = ""
                    if (immediateRoute == null) sending = true else timeline.replyingTo = null
                    scope.launch {
                        try {
                            if (immediateRoute == null) timeline.send(channel.id, text, mentions)
                            else {
                                toNewest()
                                api.sendImmediateComposerText(immediateRoute, text, quote)
                            }
                            error = null
                            refresh.trySend(Unit)
                            toNewest()
                        } catch (e: Exception) {
                            e.rethrowCancellation()
                            error = e.message
                            if ((immediateRoute == null || (e as? CoreError)?.code == NotQueued) &&
                                profileNow == profileId && draft.isEmpty() && timeline.replyingTo == null
                            ) {
                                draftState.setComposerText(original, originalMentions)
                                if (immediateRoute != null) timeline.replyingTo = quote
                            }
                        } finally {
                            if (immediateRoute == null) sending = false
                        }
                    }
                })
            }
        }
    }
    // A group view closes when the reported thread was its only conversation on any network.
    val viewIds = g?.conversations?.map { it.id }?.toSet().orEmpty()
    emailReport?.let { target ->
        EmailReportDialog(api, target, onDismiss = { emailReport = null }, showSubject = true,
            viewConversationIds = viewIds.takeIf { it.isNotEmpty() }, onCloseView = onBack)
    }
    ScreenNotices(pendingSends.snackbar, viewIds)
}

@Composable
private fun GroupBubble(
    api: Api, item: Item, source: String, account: String?, onSelectSource: (() -> Unit)?, onSender: (Long) -> Unit,
) {
    val mine = item.fromMe
    Column(Modifier.fillMaxWidth(), horizontalAlignment = if (mine) Alignment.End else Alignment.Start) {
        MessageWithStatus(item, source, account, onSelectSource = onSelectSource) {
            Column(
                Modifier.sizeIn(maxWidth = 320.dp).clip(RoundedCornerShape(14.dp))
                    .background(if (mine) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant)
                    .padding(horizontal = 10.dp, vertical = 6.dp),
            ) {
                val sender = item.senderIdentityId
                if (!mine && item.senderName.isNotBlank()) {
                    Text(item.senderName, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
                        color = MaterialTheme.colorScheme.primary,
                        modifier = if (sender != null) Modifier.clickable { onSender(sender) } else Modifier)
                }
                when {
                    item.redacted -> Text("Message deleted", fontStyle = FontStyle.Italic)
                    item.summary.isNotBlank() -> MessageText(api, item)
                    item.blobRef.isNotBlank() -> Text("(media)", fontStyle = FontStyle.Italic)
                    else -> Text("(unsupported message)", fontStyle = FontStyle.Italic)
                }
                if (item.isArrival() && !item.redacted) ArrivalActions(item)
            }
        }
    }
}

/** The same profile for an original group and a linked group. */
@Composable
fun GroupProfileScreen(
    api: Api,
    conversationId: Long,
    onBack: () -> Unit,
    onMerge: (Long) -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    onOpenPerson: (Long) -> Unit,
) {
    val profileId = LocalProfiles.current?.scopeId
    var group by remember(conversationId, profileId) { mutableStateOf<GroupDetail?>(null) }
    var error by remember(conversationId, profileId) { mutableStateOf<String?>(null) }
    var loadError by remember(conversationId, profileId) { mutableStateOf<String?>(null) }
    var choosingPhoto by remember(conversationId, profileId) { mutableStateOf(false) }
    var nameDraft by remember(conversationId, profileId) { mutableStateOf<String?>(null) }
    var nameError by remember(conversationId, profileId) { mutableStateOf<String?>(null) }
    var savingName by remember(conversationId, profileId) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    // A failed read keeps the group it already shows, with the reason above it until a read works.
    suspend fun load() {
        try { group = api.group(conversationId, profileId); loadError = null }
        catch (e: Exception) { e.rethrowCancellation(); loadError = e.message }
    }
    LaunchedEffect(conversationId, profileId) {
        readNowAndOnEvents(api, { event ->
            val changed = (event["conversation"] as? JsonObject)?.long("id")
            event.isPeopleEvent() || event.type() == "conversation.changed" && changed != null &&
                (changed == conversationId || group?.conversations?.any { it.id == changed } == true)
        }) { load() }
    }
    fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; load() } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    fun saveName(id: Long, name: String) {
        savingName = true
        nameError = null
        scope.launch {
            try {
                api.setGroupName(id, name)
                nameDraft = null
                load()
            } catch (e: Exception) {
                e.rethrowCancellation()
                nameError = e.message ?: "Couldn't rename the group."
            } finally {
                savingName = false
            }
        }
    }
    val g = group
    val avatarMembers = remember(g?.members) { g?.members.orEmpty().map { it.avatarMember() } }
    val actions = groupProfileActions(g,
        onEditName = { nameError = null; nameDraft = g?.title },
        onChoosePhoto = { choosingPhoto = true },
        onMerge = { if (g != null) onMerge(g.id) },
        onPin = { if (g != null) act { if (g.pinned) api.unpin(g.threadId) else api.pin(g.threadId) } },
    )
    ConversationProfilePage(
        onBack = onBack,
        status = if (g == null) error ?: loadError ?: "Loading…" else null,
        actions = actions,
        floatingActionButton = { ReportMuxPageSelection(muxAIGroupPage(g, MuxAIPage.GroupProfile)) },
    ) {
        if (g == null) return@ConversationProfilePage
        item {
            ConversationProfileHeading(g.title.ifBlank { "Unnamed group" }, g.conversations.map { it.network }.distinct()) {
                val choosePhoto = Modifier.clip(androidx.compose.foundation.shape.CircleShape)
                Box(if (actions.isEmpty()) choosePhoto else choosePhoto.clickable(onClickLabel = "Choose photo") { choosingPhoto = true }) {
                    GroupPicture(g.title, g.avatar, avatarMembers, api, size = 84)
                }
            }
            (error ?: loadError)?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp)) }
            if (actions.isNotEmpty()) TranslationSettingsSection(api, g.conversations.map { it.id })
            HorizontalDivider()
            SectionLabel("Conversations")
        }
        items(g.conversations, key = { "c${it.id}" }) { c ->
            Row(Modifier.fillMaxWidth().clickable { onOpenConversation(c.id, c.title) }.padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically) {
                NetworkIcon(c.network, 20)
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(networkLabel(c.network), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(c.title.ifBlank { "Unnamed group" }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (g.merged) Text("Linked by you", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
        val roster = g.roster
        val count = roster?.members?.size ?: g.members.size
        val limited = roster?.incomplete == true ||
            roster == null && g.conversations.singleOrNull()?.network == "whatsapp"
        item {
            HorizontalDivider()
            val member = if (count == 1) "member" else "members"
            SectionLabel(if (limited) "$count known $member" else "$count $member")
        }
        if (roster == null) {
            items(g.members, key = { "p${it.id}" }) { p ->
                PersonRow(p, api, onClick = { onOpenPerson(p.id) })
            }
        } else {
            items(roster.members, key = { "member:${it.id}" }) { member ->
                val name = member.name.ifBlank { "Unknown member" }
                Row(
                    Modifier.fillMaxWidth().clickable(enabled = member.personId > 0 && !member.isSelf) {
                        onOpenPerson(member.personId)
                    }.padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Avatar(name, "whatsapp", member.avatar, api, size = 40)
                    Spacer(Modifier.width(12.dp))
                    Text(name, maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
    if (g != null && choosingPhoto && actions.isNotEmpty()) {
        ChoosePhotoDialog(api, g.title, groupPhotoCandidates(g.conversations),
            current = photoKey(g.photo, group = true), ownPhoto = g.photo?.blob.orEmpty(),
            onPick = { key ->
                if (key == PhotoOption.Members.key) api.setGroupPhoto(conversationId, members = true)
                else api.setGroupPhoto(conversationId, conversation = key)
                load()
            },
            onOwn = { path -> api.setGroupPhoto(conversationId, path = path); load() },
            onDismiss = { choosingPhoto = false },
            automatic = g.conversations.firstOrNull { it.id == g.id }?.avatar.orEmpty()
                .ifBlank { g.conversations.firstOrNull { it.kind == "group" && it.avatar.isNotBlank() }?.avatar.orEmpty() },
            groupMembers = avatarMembers)
    }
    val name = nameDraft
    if (g != null && name != null && actions.isNotEmpty()) {
        AlertDialog(
            onDismissRequest = { if (!savingName) nameDraft = null },
            title = { Text("Edit group name") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    OutlinedTextField(value = name, onValueChange = { nameDraft = it }, singleLine = true,
                        enabled = !savingName, label = { Text("Group name") })
                    Text("This name is shown only in mux.", style = MaterialTheme.typography.bodySmall)
                    nameError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            confirmButton = {
                TextButton(enabled = !savingName && name.isNotBlank() && name.trim() != g.title,
                    onClick = { saveName(g.id, name.trim()) }) { Text("Save") }
            },
            dismissButton = {
                Row {
                    if (g.customName.isNotEmpty()) {
                        TextButton(enabled = !savingName, onClick = { saveName(g.id, "") }) { Text("Use network name") }
                    }
                    TextButton(enabled = !savingName, onClick = { nameDraft = null }) { Text("Cancel") }
                }
            },
        )
    }
}
