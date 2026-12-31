package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.material3.SnackbarResult
import androidx.compose.runtime.key
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.produceState
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.FilledTonalIconToggleButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.conflate
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.launch

/**
 * One row of the contact profile: the identities of one network that are the same account. A
 * WhatsApp phone JID and the LID paired with it share a phone key, so they are one row (views.md).
 */
data class IdentityRow(val network: String, val identities: List<IdentityInfo>) {
    val name: String get() = identities.firstNotNullOfOrNull { it.displayName.ifBlank { null } } ?: handles.firstOrNull() ?: ""
    val handles: List<String> get() = identities.flatMap { it.phones + it.emails }.distinct()
        .ifEmpty { if (network.isFinderNetwork()) emptyList() else identities.map { it.nativeId.removePrefix("lid-") }.take(1) }
}

/** Groups a person's identities per network, joining identities on one network that share a phone. */
fun identityRows(all: List<IdentityInfo>): List<IdentityRow> {
    // The address books first, then every network in NetworkSpecs' order.
    val order = listOf("androidcontacts", "maccontacts") + NetworkSpecs.map { it.id }
    val out = mutableListOf<IdentityRow>()
    for ((network, idents) in all.groupBy { it.network }) {
        val rows = mutableListOf<MutableList<IdentityInfo>>()
        val linkedInAccount = if (network == "linkedin") {
            idents.singleOrNull { !it.nativeId.startsWith("owner/") }
        } else null
        for (ii in idents.sortedBy { it != linkedInAccount }) {
            val imported = linkedInAccount != null && ii.nativeId.startsWith("owner/")
            val joined = rows.filter { row ->
                (imported && linkedInAccount in row) || row.any { o -> o.phones.any { it in ii.phones } }
            }
            if (joined.isEmpty()) rows += mutableListOf(ii)
            else {
                val first = joined.first()
                first += ii
                for (other in joined.drop(1)) { first += other; rows.remove(other) }
            }
        }
        rows.forEach { out += IdentityRow(network, it) }
    }
    return out.sortedBy { r -> order.indexOf(r.network).let { if (it < 0) order.size else it } }
}

/** The plain-language link of a row: manual wins over contact cards, which win over automatic. */
private fun rowLinkLabel(all: List<IdentityInfo>, row: IdentityRow): String? {
    if (identityRows(all).size <= 1) return null
    val labels = row.identities.mapNotNull { ident -> linkLabel(all.filter { o -> o.id == ident.id || row.identities.none { it.id == o.id } }, ident) }
    val visible = labels.filterNot { it == "Linked by you" }
    return visible.firstOrNull { it.endsWith("in your contacts") || it == "In your contacts" || it == "Linked by a contact card" } ?: visible.firstOrNull()
}

/** Copy details (views.md "Profile menu"): the name, then every phone number and address, one per line. */
fun profileCopyText(name: String, rows: List<IdentityRow>): String =
    (listOf(name) + rows.flatMap { it.handles }).filter { it.isNotBlank() }.distinct().joinToString("\n")

/**
 * The contact profile (views.md "Contact profile"): header actions, the ⋮ menu, and the sections
 * in their fixed order, each a collapsible card.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ProfileScreen(
    api: Api,
    personId: Long,
    onBack: () -> Unit,
    /** The mux assistant's person (People search finds it) opens the mux profile instead. */
    onOpenMuxProfile: () -> Unit = {},
    onMessage: (Long) -> Unit,
    onMessageSteam: (Long, NewChatOption) -> Unit,
    onAllActivity: (Long) -> Unit,
    onEdit: (Long) -> Unit,
    onOpenConversation: (Long, String) -> Unit,
    /** Opens Connect in share mode with this person's codes (views.md "Connect"). */
    onShare: ((Long) -> Unit)? = null,
    /** Opens another person's profile, from Graph's Connections (graph.md "On the profile"). */
    onOpenProfile: (Long) -> Unit = {},
    /** Opens Graph's map at a city, from About's On the map (graph.md "Map"). */
    onOpenMap: (String) -> Unit = {},
    onOpenFinderMap: (Long) -> Unit = {},
    onOpenAddressMap: (PersonMapFocus, PersonMapPlace) -> Unit = { _, _ -> },
    onOpenEmail: (Long, String) -> Unit = { _, _ -> },
    onOpenDate: (Long) -> Unit = {},
    onOpenPersonMap: (ProfileMapOpening) -> Unit = {},
    onOpenPersonGraph: (Long) -> Unit = {},
    /** Custom → Pick on the map in the location picker (graph.md "Where people live"). */
    onPickLocation: (Long) -> Unit = {},
    onOpenPhotoMap: (city: String, personId: Long, name: String) -> Unit = { c, _, _ -> onOpenMap(c) },
    /** Opens the person's photo timeline (google-photos.md "Photos with a person"). */
    onOpenPhotos: (personId: Long, name: String) -> Unit = { _, _ -> },
    onCompare: ((Long) -> Unit)? = null,
    onDeviceOwnerChanged: (Long) -> Unit = {},
    onPersonRegrouped: (Long) -> Unit = {},
    onVerifyLocalSend: (Long, String) -> Unit = { _, _ -> },
    /** Opens the person's Voice clone page (talk-mode.md "The Voice clone page"). */
    onVoiceClone: (Long) -> Unit = {},
) {
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    val lookupProfileId = LocalProfiles.current?.active ?: GlobalProfileId
    var person by remember(personId, profileId) { mutableStateOf<PersonDetail?>(null) }
    var devices by remember(personId, profileId) { mutableStateOf<List<NearbyDeviceProfile>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    var gone by remember(personId, profileId) { mutableStateOf(false) }
    var loadFailed by remember(personId, profileId) { mutableStateOf(false) }
    var movingDevice by remember(personId, profileId) { mutableStateOf(false) }
    var choosingName by remember(personId, profileId) { mutableStateOf(false) }
    var editingPhoneName by remember(personId, profileId) { mutableStateOf(false) }
    val saveContact = LocalSaveContact.current
    val photoTarget = "$profileId:$personId"
    var photoPickerTarget by rememberSaveable { mutableStateOf<String?>(null) }
    val choosingPhoto = photoPickerTarget == photoTarget
    var translating by remember(personId) { mutableStateOf(false) }
    var showingRemoteImages by remember { mutableStateOf(false) }
    var loadsRemoteImages by remember(personId) { mutableStateOf(false) }
    var discovery by remember(personId) { mutableStateOf(DiscoveryPreference()) }
    val snackbar = remember { SnackbarHostState() }
    val graphOn = LocalGraph.current?.state == "on"
    var keep by remember(personId, graphOn) { mutableStateOf<GraphKeep?>(null) }
    var changingKeep by remember(personId, graphOn) { mutableStateOf(false) }
    // The person's scoped email addresses for the Message action.
    var emails by remember(personId, profileId) { mutableStateOf<List<EmailAddressOption>>(emptyList()) }
    // The hub thread's state and whether every chat is muted, for the ⋮ menu.
    var thread by remember { mutableStateOf<ThreadState?>(null) }
    var muted by remember { mutableStateOf(false) }
    // Graph's facts, for the summary line and which sections can show.
    var facts by remember(personId, profileId) { mutableStateOf<List<GraphFact>>(emptyList()) }
    val scope = rememberCoroutineScope()
    // Hide, Block in mux and Forget (views.md "Person actions").
    val personActions = remember(api, scope) {
        PersonActions(api, scope, notify = { message, undo ->
            scope.launch {
                val result = snackbar.showSnackbar(message, actionLabel = if (undo != null) "Undo" else null)
                if (result == SnackbarResult.ActionPerformed) undo?.invoke()
            }
        }, onForgotten = { onBack() })
    }
    val marks by produceState<PersonMarks?>(null, personId, personActions.revision) {
        value = try { api.personMarks(personId) } catch (e: Exception) { e.rethrowCancellation(); null }
    }

    suspend fun load() {
        val p = try { api.person(personId, profileId) } catch (e: Exception) {
            e.rethrowCancellation()
            // Only a person merged away or deleted closes the profile; any other failure, from the
            // core or the connection to it, keeps it open with Retry.
            if (!e.isNoSuchPerson()) { error = e.message; loadFailed = true }
            else if (!movingDevice) gone = true
            return
        }
        if (loadFailed) { error = null; loadFailed = false }
        if (isMuxAssistantPerson(p)) {
            onOpenMuxProfile()
            return
        }
        person = p
        devices = if (p.identities.any { it.isNearbyDeviceIdentity() }) {
            try { api.nearbyDevices(personId, profileId) } catch (e: Exception) { e.rethrowCancellation(); devices }
        } else emptyList()
        discovery = if (p.identities.any { it.network == "androidcalllog" }) {
            try { api.discoveryPreference(personId) } catch (e: Exception) { e.rethrowCancellation(); discovery }
        } else DiscoveryPreference()
        emails = try { api.emailAddresses(personId, profileId) } catch (e: Exception) { e.rethrowCancellation(); emails }
        thread = if (p.isSelf || p.threadId.isBlank()) null
        else try { api.threadState(p.threadId) } catch (e: Exception) { e.rethrowCancellation(); thread }
        val chats = p.channels.filter { it.network !in EmailNetworks }
        muted = chats.isNotEmpty() && chats.all { c ->
            try { api.conversation(c.id)?.muted == true } catch (e: Exception) { e.rethrowCancellation(); false }
        }

    }
    suspend fun loadFacts() {
        facts = try { api.graphFacts(personId, profileId) } catch (e: Exception) { e.rethrowCancellation(); facts }
    }
    LaunchedEffect(personId, profileId) {
        load()
        loadFacts()
        // Events that arrive during a read share the one read after it, so a burst costs two reads. In the
        // background no change is read until the app is on screen again.
        launch {
            api.client.events.filter {
                it.isNearbyProfileEvent() || it.type() == "account.changed" ||
                    it.type() == "steam.presence.changed" || personId in it.changedAvatarPeople()
            }.conflate().collect {
                AppForeground.await()
                load()
            }
        }
        api.client.events.filter {
            it.type() in setOf("graph.changed", "gphotos.changed", "profiles.changed", "directory.changed", "people.changed")
        }.conflate().collect {
            AppForeground.await()
            loadFacts()
        }
    }
    val active = LocalScreenActive.current
    val connections = rememberProfileConnections(api, personId, profileId, person?.avatar.orEmpty(),
        enabled = graphOn && person?.isSelf == false, active = active)
    LaunchedEffect(photoTarget, active, gone) {
        if (!active || gone || photoPickerTarget != photoTarget) photoPickerTarget = null
    }
    val canCheckLinkedProfiles = active && person?.let { it.id == personId && !it.isSelf } == true
    var checkingLinkedProfiles by remember(api, personId, lookupProfileId) { mutableStateOf(false) }
    var linkedInResolved by remember(api, personId, lookupProfileId) { mutableStateOf(false) }
    LaunchedEffect(api, personId, lookupProfileId, canCheckLinkedProfiles) {
        if (!canCheckLinkedProfiles) return@LaunchedEffect
        checkingLinkedProfiles = true
        try {
            val checked = api.openPersonProfile(personId, lookupProfileId)
            linkedInResolved = checked.linkedInResolved
            if (checked.personId > 0 && checked.personId != personId) onPersonRegrouped(checked.personId)
            else {
                load()
                loadFacts()
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
        } finally {
            checkingLinkedProfiles = false
        }
    }
    fun act(block: suspend () -> Unit) {
        scope.launch { try { block(); error = null; load() } catch (e: Exception) { e.rethrowCancellation(); error = e.message } }
    }
    val threadActions = rememberThreadActions(api) { scope.launch { load() } }
    val contactChannels = person?.takeUnless { it.isSelf }?.channels.orEmpty()
    val directChats = contactChannels.filter { it.network !in EmailNetworks }.map { it.id }.toSet()
    val contactIdentities = person?.identities.orEmpty().map { it.id }.toSet()
    val translation = LanguageTools.translation
    var inferredLanguage by remember(api, personId, profileId, directChats, contactIdentities) {
        mutableStateOf<ContactLanguage?>(null)
    }
    var identifyingLanguage by remember(api, personId, profileId, directChats, contactIdentities) {
        mutableStateOf(directChats.isNotEmpty() && translation.available)
    }
    val contactConversationIds = contactChannels.map { it.id }
    LaunchedEffect(api, contactConversationIds) {
        contactConversationIds.mapNotNull(api.itemTextState::loadConversation).joinAll()
    }
    val chosenLanguage = contactConversationIds.firstNotNullOfOrNull {
        api.itemTextState.conversationPrefs[it]?.let(ContactTranslationSettings::from)?.theirLanguage
    }
    LaunchedEffect(api, personId, profileId, directChats, contactIdentities, translation) {
        if (!identifyingLanguage) return@LaunchedEffect
        try {
            val entries = api.timeline(personId, TimelineQuery(limit = 60), profileId)
            inferredLanguage = inferContactLanguage(entries, directChats, contactIdentities, nowMillis(), translation::identify)
        } catch (e: Exception) {
            e.rethrowCancellation()
        } finally {
            identifyingLanguage = false
        }
    }

    if (gone) {
        LaunchedEffect(Unit) { onBack() }
        return
    }
    val p = person
    LaunchedEffect(api, p?.id) {
        if (p != null) {
            loadsRemoteImages = try { api.emailRemoteImagesPerson(p.id).alwaysRemote } catch (e: Exception) {
                e.rethrowCancellation()
                false
            }
        }
    }
    LaunchedEffect(api, p?.id, graphOn) {
        if (p == null || p.isSelf || !graphOn) return@LaunchedEffect
        suspend fun refreshKeep() {
            keep = try { api.graphKeep(p.id) } catch (e: Exception) {
                e.rethrowCancellation()
                keep
            }
        }
        refreshKeep()
        api.client.events.collect { if (it.type() == "discovery.changed") refreshKeep() }
    }
    fun changeKeep(change: suspend () -> GraphKeep) {
        if (changingKeep) return
        changingKeep = true
        scope.launch {
            try {
                keep = change()
                error = null
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message
            } finally {
                changingKeep = false
            }
        }
    }
    val rows = remember(p?.identities) { identityRows(p?.identities.orEmpty()) }
    val deviceIDs = devices.map { it.identityId }.toSet()
    val otherSelfMarks = p?.selfMarked.orEmpty().filterNot { id ->
        p?.identities?.any { it.id == id && it.isNearbyDeviceIdentity() } == true
    }
    val clipboard = LocalClipboardManager.current
    Scaffold(snackbarHost = { SnackbarHost(snackbar) }, floatingActionButton = {
        ReportMuxPageSelection(muxAIPersonPage(p, MuxAIPage.PersonProfile))
    }, topBar = {
        TopAppBar(
            title = { Text(if (p?.isSelf == true) "My profile" else "Contact") },
            navigationIcon = { BackIconButton(onBack) },
            actions = {
                if (p != null) {
                    val menu = profileMenu(ProfileMenuState(
                        isSelf = p.isSelf, hasThread = p.threadId.isNotBlank(), pinned = p.pinned,
                        chats = p.channels.count { it.network !in EmailNetworks }, muted = muted,
                        archived = thread?.archived == true, reminder = thread?.reminder,
                        identityRows = rows.size, canShare = onShare != null, canCompare = onCompare != null,
                        canTranslate = p.channels.isNotEmpty() && LanguageTools.translation.available,
                        canVoiceClone = VoiceCloning.engine.available,
                        loadsRemoteImages = loadsRemoteImages, discovery = discovery,
                        canMarkSelf = p.identities.any { !it.isNearbyDeviceIdentity() && !it.network.isFinderNetwork() },
                        selfMarked = otherSelfMarks.size, selfFromAccounts = p.isSelf && p.identities.any { it.id !in p.selfMarked },
                        phoneContact = phoneContactState(canSavePhoneContacts, p.identities, p.isSelf),
                    ))
                    ProfileMenuButton(menu, extra = if (p.isSelf) null else { dismiss ->
                        personActions.MenuItems(p.id, p.displayName, p.networks, dismiss)
                    }) { a ->
                        val chatIds = p.channels.filter { it.network !in EmailNetworks }.map { it.id }
                        when (a) {
                            ProfileAction.Pin -> act { api.pin(p.threadId, profileId) }
                            ProfileAction.Unpin -> act { api.unpin(p.threadId, profileId) }
                            ProfileAction.AllActivity -> onAllActivity(p.id)
                            ProfileAction.ChooseName -> choosingName = true
                            ProfileAction.SaveToPhone -> saveContact?.invoke(SaveContactRequest(
                                phone = p.identities.firstNotNullOfOrNull { it.phones.firstOrNull() }.orEmpty(),
                                email = p.identities.firstNotNullOfOrNull { it.emails.firstOrNull() }.orEmpty(), name = p.displayName))
                            ProfileAction.AddToPhoneContact -> saveContact?.invoke(SaveContactRequest(
                                phone = p.identities.firstNotNullOfOrNull { it.phones.firstOrNull() }.orEmpty(),
                                email = p.identities.firstNotNullOfOrNull { it.emails.firstOrNull() }.orEmpty(), existing = true))
                            ProfileAction.EditPhoneName -> editingPhoneName = true
                            ProfileAction.ChoosePhoto -> photoPickerTarget = photoTarget
                            // Linking and unlinking happen on the Edit screen (views.md "Edit screen").
                            ProfileAction.Merge -> onEdit(p.id)
                            ProfileAction.Compare -> onCompare?.invoke(p.id)
                            ProfileAction.Mute -> act { api.muteChats(chatIds, true) }
                            ProfileAction.Unmute -> act { api.muteChats(chatIds, false) }
                            ProfileAction.Snooze -> threadActions.dialog = p.threadId to (0L to ThreadDialog.Snooze)
                            ProfileAction.Unsnooze, ProfileAction.ClearSnooze -> act { api.clearReminder(p.threadId) }
                            ProfileAction.Archive -> act {
                                thread = api.archive(p.threadId)
                                scope.launch { snackbar.showSnackbar("Conversation moved to Archived in the hub.") }
                            }
                            ProfileAction.Unarchive -> act { thread = api.unarchive(p.threadId) }
                            ProfileAction.Labels -> threadActions.dialog = p.threadId to (0L to ThreadDialog.Labels)
                            ProfileAction.Translation -> translating = true
                            ProfileAction.RemoteImages -> showingRemoteImages = true
                            ProfileAction.VoiceClone -> onVoiceClone(p.id)
                            ProfileAction.AlwaysShow, ProfileAction.AutomaticVisibility -> act {
                                discovery = api.setDiscoveryPreference(p.id, a == ProfileAction.AlwaysShow)
                            }
                            // This is me (people.md "Marking yourself"): the person's identities become the user's own.
                            ProfileAction.ThisIsMe -> act {
                                api.markSelf(identityIds = p.identities.filterNot { it.isNearbyDeviceIdentity() || it.network.isFinderNetwork() }.map { it.id })
                            }
                            // This isn't me removes the user's own marks; marks from accounts stay.
                            ProfileAction.ThisIsntMe -> act { api.unmarkSelf(otherSelfMarks) }
                            ProfileAction.FromAccounts -> {}
                            ProfileAction.Share -> onShare?.invoke(p.id)
                            ProfileAction.Copy -> clipboard.setText(AnnotatedString(profileCopyText(p.displayName, rows)))
                        }
                    }
                }
            },
        )
    }) { padding ->
        if (p == null) {
            if (loadFailed) {
                Row(Modifier.padding(padding).padding(16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(error ?: "Couldn’t load this profile.", color = MaterialTheme.colorScheme.error,
                        modifier = Modifier.weight(1f, fill = false))
                    TextButton(onClick = { scope.launch { load() } }) { Text("Retry") }
                }
            } else Text("Loading…", modifier = Modifier.padding(padding).padding(16.dp))
            return@Scaffold
        }
        if (choosingPhoto && active && !gone) {
            key(photoTarget) {
                ProfileChoosePhoto(api, p, onReload = {
                    try {
                        person = api.person(personId, profileId)
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        scope.launch { load() }
                    }
                }, onDismiss = { photoPickerTarget = null })
            }
        }
        if (choosingName) {
            ChooseNameDialog(p, onSave = { choice -> api.setPersonName(p.id, choice); load() },
                onDismiss = { choosingName = false })
        }
        if (editingPhoneName) {
            EditPhoneContactNameDialog(phoneContactKeys(p.identities), p.displayName, onDismiss = { editingPhoneName = false },
                onSaved = { editingPhoneName = false; scope.launch { load() } })
        }
        // Graph's stories and statuses (graph.md "Stories and statuses"): a ring on the picture and a strip.
        val stories = rememberPersonStories(api, p.id)
        var storyAt by remember(p.id) { mutableStateOf<String?>(null) }
        storyAt?.let { key -> StoryViewer(api, p.id, p.displayName, stories,
            stories.indexOfFirst { it.key == key }.coerceAtLeast(0), onDismiss = { storyAt = null },
            onOpenChat = onMessage) }
        ContactDetailsPresentation(api, p.id, profileId, onProfileChanged = { scope.launch { load() } }) { details ->
            val mapEnabled = graphOn && !IncognitoState.on
            val showCombinedMap = mapEnabled && details.combinedSourcesVisible
            val showMap = mapEnabled
            val profileMap = rememberProfileMap(api, p.id, showCombinedMap && !p.isSelf)
            val mapPreview = profileMap.focus
            val fieldActions = ProfileFieldActions(
                email = { address -> scope.launch {
                    try {
                        val eligible = api.contactFieldEmailOption(p.id, profileId, address)
                        if (eligible?.canCompose == true) onOpenEmail(p.id, eligible.address)
                        else snackbar.showSnackbar("This address has no available email route.")
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        snackbar.showSnackbar(e.message ?: "This address has no available email route.")
                    }
                } },
                calendar = onOpenDate,
                city = onOpenMap.takeIf { graphOn },
                map = mapPreview,
                address = onOpenAddressMap,
                discordProfile = { nativeId -> scope.launch {
                    val identity = p.identities.singleOrNull { it.network == "discord" && it.nativeId == nativeId }
                    val url = try {
                        identity?.let { exact -> api.connectOptions(p.id, profileId).singleOrNull {
                            it.network == "discord" && it.identityId == exact.id && it.url.isNotBlank()
                        }?.url }
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        null
                    }
                    if (url == null) snackbar.showSnackbar("An exact Discord chat link is unavailable.")
                    else Links.tap(url)
                } },
            )
            val shownDetails = details.copy(fields = details.fields.filterNot {
                it.kind == "name" && it.value.trim().equals(p.displayName.trim(), ignoreCase = true)
            })
            val factsBySection = facts.groupBy { profileFactSection(it.predicate) }
            val aboutFacts = factsBySection[ProfileSection.About].orEmpty()
            val workFacts = factsBySection[ProfileSection.Work].orEmpty()
            val channelFacts = factsBySection[ProfileSection.Channels].orEmpty()
            val photoFacts = factsBySection[ProfileSection.Photos].orEmpty()
            val placeFacts = factsBySection[ProfileSection.Places].orEmpty()
            val hasFinderAccount = LocalAccounts.current.any { it.network.isFinderNetwork() }
            val finderRead = rememberFinderDevices(api, lookupProfileId,
                enabled = !IncognitoState.on && (showMap && hasFinderAccount || p.identities.any { it.network.isFinderNetwork() }),
                personId = p.id,
                withMapContact = showMap)
            val finderDevices = finderRead.devices
            val mapDevices = if (showMap) finderRead.visibleOnMap(mineOnly = false) else emptyList()
            val liveRead = rememberLivePositions(api, enabled = showMap && !p.isSelf && LocalScreenActive.current)
            val mapLive = liveRead.positions.filter { it.personId == p.id }
            val mapFocus = mapPreview ?: PersonMapFocus(p.id, p.displayName, p.avatar)
            val scopedPresence = LocalPersonPresence.current?.takeIf { it.profile == profileId }
            val selfLocation = scopedPresence?.foregroundSelf?.takeIf { p.isSelf && showMap && LocalScreenActive.current }
            ObserveRecentSelfLocation(api, selfLocation, profileId, enabled = selfLocation != null, expectedPersonId = p.id)
            val selfFix = selfLocation?.location?.takeIf { it.marker.id == p.id }
            val hasMapPoints = mapFocus.points.isNotEmpty() || mapDevices.isNotEmpty() || mapLive.isNotEmpty() || selfFix != null
            val content = ProfileContent(
                isSelf = p.isSelf, identityRows = rows.size,
                reachable = p.newChats.count { it.available || it.network == "steam" }, graphOn = graphOn,
                aboutFacts = aboutFacts.size, showContactLanguage = !p.isSelf,
                contactFields = shownDetails.fields.mapTo(mutableSetOf()) { detailSection(it.kind) },
                places = placeFacts.size + if (graphOn && details.combinedSourcesVisible) 1 else 0,
                github = graphOn && p.identities.any { it.network == "github" },
                workFacts = workFacts.isNotEmpty(), channelFacts = channelFacts.isNotEmpty(),
                googlePhotos = details.hasPhotos,
                hasMap = showMap,
            )
            val sections = profileSections(content)
            val summary = if (p.isSelf) "You · Settings › People & contacts › My addresses" else ""
            // One column, edge to edge on a phone and at most 720 dp wide, centred, on a wide window.
            LazyColumn(Modifier.padding(padding).fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally) {
                item(key = "header") {
                    Column(Modifier.widthIn(max = 720.dp).fillMaxWidth()) {
                        ProfileHeader(
                            api, p, emails, summary, stories, onStory = { storyAt = stories.getOrNull(it)?.key },
                            onName = { choosingName = true },
                            onPhoto = {
                                if (p.avatar.isBlank()) photoPickerTarget = photoTarget
                                else scope.launch {
                                    val path = api.mediaPath(p.avatar)
                                    if (path.isNullOrBlank()) snackbar.showSnackbar("Photo unavailable")
                                    else MediaViewerState.openFile(path, "image/*", "Profile photo", sender = p.displayName)
                                }
                            },
                            onMessage = { onMessage(p.id) }, starred = keep?.starred, starEnabled = !changingKeep,
                            onStar = { on -> changeKeep { api.graphStar(p.id, on) } },
                        )
                        if (!p.isSelf) {
                            // The Connect row (people.md "Connect and add").
                            androidx.compose.runtime.key(linkedInResolved) {
                                ConnectRow(api, p.id, p.displayName, profileId,
                                    onError = { msg -> scope.launch { snackbar.showSnackbar(msg) } },
                                    onDone = { msg -> scope.launch { snackbar.showSnackbar(msg) } },
                                    onOpenConversation = { conv -> onOpenConversation(conv, p.displayName) },
                                    onOpenSavedContact = details.onOpenSavedContact)
                            }
                        }
                        if (checkingLinkedProfiles) {
                            LinearProgressIndicator(Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 4.dp))
                        }
                        if (details.canEdit) {
                            Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp), horizontalArrangement = Arrangement.End) {
                                TextButton(onClick = details.onEdit) { Text("Edit details") }
                            }
                        }
                        marks?.takeIf { (it.hidden || it.blocked) && !p.isSelf }?.let { m ->
                            // A hidden or blocked person says so under the header, with its undo (views.md "Profile menu").
                            Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 2.dp),
                                horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
                                Text(if (m.blocked) "Blocked in mux" else "Hidden", style = MaterialTheme.typography.bodyMedium,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                                TextButton(onClick = { if (m.blocked) personActions.unblock(p.id) else personActions.unhide(p.id) }) {
                                    Text(if (m.blocked) "Unblock" else "Unhide")
                                }
                            }
                        }
                        error?.let {
                            Row(Modifier.padding(horizontal = 16.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.weight(1f, fill = false))
                                if (loadFailed) TextButton(onClick = { scope.launch { load() } }) { Text("Retry") }
                            }
                        }
                        Spacer(Modifier.height(8.dp))
                    }
                }
                for (section in sections) {
                    item(key = section.name) {
                        Box(Modifier.widthIn(max = 720.dp).fillMaxWidth()) {
                            when (section) {
                                ProfileSection.Channels -> ProfileCard(section) {
                                    ContactFieldRows(shownDetails, section, fieldActions)
                                    ProfileGraphFacts(api, p.id, channelFacts, onOpenDate = onOpenDate)
                                    devices.forEach { device ->
                                        androidx.compose.runtime.key(device.identityId, device.conversationId) {
                                            NearbyDeviceIdentity(api, device, profileId,
                                                onVerify = { onVerifyLocalSend(device.conversationId, profileId) },
                                                onChangeOwner = { mine ->
                                                    movingDevice = true
                                                    try {
                                                        val updated = api.setNearbyDeviceOwner(device, profileId, mine)
                                                        if (updated.personId != p.id) onDeviceOwnerChanged(updated.personId)
                                                        else load()
                                                    } finally {
                                                        movingDevice = false
                                                    }
                                                },
                                                onChanged = { load() })
                                        }
                                    }
                                    val ordinaryRows = rows.mapNotNull { row ->
                                        val remaining = row.identities.filterNot { it.id in deviceIDs }
                                        if (remaining.isEmpty()) null else row.copy(identities = remaining)
                                    }
                                    ChannelsAndIdentities(api, p, profileId, ordinaryRows, finderDevices, shownDetails.fields, onOpenConversation, onMessageSteam, onMarkMine = { ids ->
                                        act { api.markSelf(identityIds = ids) }
                                    }, onCopy = { clipboard.setText(AnnotatedString(it)) }, act = ::act)
                                }
                                ProfileSection.About -> ProfileCard(section) {
                                    details.error?.let { Text(it, modifier = Modifier.padding(horizontal = 16.dp),
                                        color = MaterialTheme.colorScheme.error) }
                                    ContactFieldRows(shownDetails, section, fieldActions)
                                    if (!p.isSelf) ProfileLanguage(chosenLanguage, inferredLanguage, identifyingLanguage)
                                    ProfileGraphFacts(api, p.id, aboutFacts, onOpenDate = onOpenDate)
                                    if (!p.isSelf) SignatureSuggestions(api, p.id, profileId)
                                    if (details.combinedSourcesVisible) GraphLifeEvents(api, p.id, onOpenConversation)
                                    keep?.let { current ->
                                        GraphKeepRow(current, enabled = !changingKeep, onAction = { action, lastTs ->
                                            changeKeep {
                                                api.graphAct(current.key, action, lastTs)
                                                api.graphKeep(p.id)
                                            }
                                        }, onCadence = { days -> changeKeep { api.graphCadence(p.id, days) } })
                                    }
                                }
                                ProfileSection.Contact -> ProfileCard(section) { ContactFieldRows(shownDetails, section, fieldActions) }
                                ProfileSection.Work -> ProfileCard(section) {
                                    ContactFieldRows(shownDetails, section, fieldActions)
                                    ProfileGraphFacts(api, p.id, workFacts)
                                    GraphGitHub(api, p.id, profileId)
                                }
                                // Photos with <name> (google-photos.md "Photos with a person").
                                ProfileSection.Photos -> ProfileCard(section, action = {
                                    TextButton(onClick = { onOpenPhotos(p.id, p.displayName) }) { Text("See all") }
                                }) {
                                    ProfileGraphFacts(api, p.id, photoFacts)
                                    GPhotosPersonStrip(api, p.id, p.displayName, showSummary = photoFacts.none { it.predicate == "photos" },
                                        showInlineAll = false)
                                    // Phone photos that may show them (google-photos.md "May be in this photo").
                                    GPhotosNearStrip(api, p.id, p.displayName)
                                }
                                ProfileSection.Places -> ProfileCard(section) {
                                    ContactFieldRows(shownDetails, section, fieldActions)
                                    ProfileGraphFacts(api, p.id, placeFacts.filter { it.predicate != "lives_at" ||
                                        shownDetails.fields.none { field -> field.kind == "postal" && field.value == it.text } }.map { fact ->
                                            if (fact.predicate == "photo_place") fact.copy(label = "From photos") else fact
                                        },
                                        onMap = onOpenMap, location = graphOn && details.combinedSourcesVisible, onPickOnMap = onPickLocation,
                                        onPhotoMap = { city -> onOpenPhotoMap(city, p.id, p.displayName) })
                                }
                                ProfileSection.Map -> ProfileCard(section) {
                                    if (hasMapPoints) {
                                        ProfileMapPreview(api, mapFocus, mapDevices, mapLive, selfFix, onOpenFinderMap) {
                                            onOpenPersonMap(ProfileMapOpening(
                                                MapPersonCard(p.id, p.displayName, p.avatar, "", MapsTarget()),
                                                showCombinedMap, mapPreview.takeIf { showCombinedMap },
                                            ))
                                        }
                                    } else {
                                        Text(when {
                                            profileMap.loading || finderRead.loading || liveRead.loading -> "Loading locations…"
                                            profileMap.failed || finderRead.failed -> "Couldn’t load locations"
                                            else -> "No locations available"
                                        }, Modifier.padding(horizontal = 12.dp), style = MaterialTheme.typography.bodyMedium)
                                    }
                                }
                                ProfileSection.Connections -> Column {
                                    ProfileCard(section) {
                                        GraphConnectionsGraph(api, p.id, p.displayName, p.avatar, connections, onOpenProfile) { onOpenPersonGraph(p.id) }
                                    }
                                }
                            }
                        }
                    }
                }
                item(key = "end") { Spacer(Modifier.height(24.dp)) }
            }
        }
    }
    threadActions.Dialogs()
    personActions.Dialog()

    if (p != null && translating && p.channels.isNotEmpty()) {
        ContactTranslationDialog(api, p.channels.map { it.id }, inferredLanguage?.code, onDismiss = { translating = false })
    }
    if (p != null && showingRemoteImages) {
        AlertDialog(
            onDismissRequest = { showingRemoteImages = false },
            title = { Text("Remote images") },
            text = { Text("Remote images: always load") },
            confirmButton = {
                TextButton(onClick = {
                    showingRemoteImages = false
                    act {
                        loadsRemoteImages = api.emailRemoteImagesPerson(p.id, revoke = true).alwaysRemote
                        EmailRenderCache.clearPrepared()
                    }
                }) { Text("Revoke") }
            },
            dismissButton = { TextButton(onClick = { showingRemoteImages = false }) { Text("Cancel") } },
        )
    }
}

/** The header's ⋮ menu: the [groups] of [profileMenu], between dividers, every item with its icon. */
@Composable
private fun ProfileMenuButton(
    groups: List<List<ProfileAction>>,
    /** The person actions, last, under their own titles (views.md "Person actions"). */
    extra: (@Composable (dismiss: () -> Unit) -> Unit)? = null,
    onAction: (ProfileAction) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) { Icon(Glyphs.More, contentDescription = "More", modifier = Modifier.size(22.dp)) }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            groups.forEachIndexed { i, group ->
                if (i > 0) HorizontalDivider()
                for (a in group) MenuItem(a.label, profileActionIcon(a), onClick = { open = false; onAction(a) }, enabled = profileActionEnabled(a))
            }
            if (extra != null) {
                HorizontalDivider()
                extra { open = false }
            }
        }
    }
}

/** The header (views.md "Header"): picture, name, summary line, then actions. */
@Composable
private fun ProfileHeader(
    api: Api,
    p: PersonDetail,
    emails: List<EmailAddressOption>,
    summary: String,
    stories: List<GraphStory>,
    onStory: (Int) -> Unit,
    onName: () -> Unit,
    onPhoto: () -> Unit,
    onMessage: () -> Unit,
    starred: Boolean?,
    starEnabled: Boolean,
    onStar: (Boolean) -> Unit,
) {
    val story = contactStoryRing(p.id)
    val storyAction = if (stories.isEmpty()) Modifier
        else Modifier.clickable(onClickLabel = "View stories") { onStory(firstNewStory(stories)) }
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Box(storyAction.contactStoryRing(story ?: stories.takeIf { it.isNotEmpty() }?.any { !it.viewed })) {
            val photoAction = if (p.avatar.isBlank()) "Choose photo" else "View profile photo"
            Box(Modifier.clickable(onClickLabel = photoAction, onClick = onPhoto),
                contentAlignment = Alignment.BottomEnd) {
                if (p.avatar.isBlank()) PrioritizeAvatar(api, p.id)
                Avatar(p.displayName, "", p.avatar, api, size = 88, presence = contactPresence(p.id)?.label)
                if (p.logoVerified) VerifiedBadge(24)
            }
        }
        Spacer(Modifier.height(10.dp))
        Text(p.displayName.ifBlank { "Unknown" }, style = MaterialTheme.typography.headlineSmall, maxLines = 2,
            overflow = TextOverflow.Ellipsis, textAlign = TextAlign.Center,
            modifier = Modifier.clickable(onClickLabel = "Choose name", onClick = onName))
        if (!p.isSelf) ProfileAboutLine(api, personId = p.id, centered = true)
        GraphStoriesStrip(api, stories, onStory)
        val steamActivity = p.newChats.filter { it.network == "steam" && it.steamStatus.isNotBlank() }
        for (friend in steamActivity) {
            val label = if (steamActivity.size == 1) "Steam"
                else networkWithAccount(LocalAccounts.current, friend.network, friend.accountId)
            Text("$label · ${friend.steamActivityLabel()}", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.padding(top = 4.dp))
        }
        if (summary.isNotBlank()) {
            Text(summary, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 2.dp))
        }
        Spacer(Modifier.height(14.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(28.dp), verticalAlignment = Alignment.Top) {
            // No Message without a way to write: a person known only from Google Photos has none.
            val message = profileMessageLabel(p, emails, LocalAccounts.current)
            if (message != null) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    FilledTonalIconButton(onClick = onMessage, modifier = Modifier.size(48.dp)) {
                        Icon(Glyphs.Chat, contentDescription = message, modifier = Modifier.size(22.dp))
                    }
                    ProfileActionLabel(message)
                }
            }
            val options = remember(p.identities) { callOptions(p.identities) }
            val dial = rememberContactCaller()
            if (options.any { it.link.isNotBlank() || (it.dial.isNotBlank() && dial != null) }) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    // CallButton draws a plain icon; the tonal circle matches Message.
                    Box(Modifier.size(48.dp).clip(CircleShape).background(MaterialTheme.colorScheme.secondaryContainer),
                        contentAlignment = Alignment.Center) {
                        CompositionLocalProvider(LocalContentColor provides MaterialTheme.colorScheme.onSecondaryContainer) {
                            CallButton(p.displayName, options)
                        }
                    }
                    ProfileActionLabel("Call")
                }
            }
            if (starred != null) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    FilledTonalIconToggleButton(checked = starred, onCheckedChange = onStar, enabled = starEnabled,
                        modifier = Modifier.size(48.dp)) {
                        Icon(ProfileIcons.Star, contentDescription = if (starred) "Unstar" else "Star",
                            modifier = Modifier.size(22.dp))
                    }
                    ProfileActionLabel(if (starred) "Starred" else "Star")
                }
            }
        }
    }
}

/** Choose photo for the person (views.md "Choose photo"), with their sender logos and Google Photos. */
@Composable
private fun ProfileChoosePhoto(api: Api, p: PersonDetail, onReload: suspend () -> Unit, onDismiss: () -> Unit) {
    // The person's sender logos: read at once, then the website icon is fetched while the picker is open.
    var logoOptions by remember(p.id) { mutableStateOf<PersonLogoOptions?>(null) }
    LaunchedEffect(p.id) {
        logoOptions = try { api.personLogos(p.id, fetch = false) } catch (e: Exception) { e.rethrowCancellation(); null }
        if (needsWebsiteIconFetch(logoOptions)) {
            logoOptions = try { api.personLogos(p.id, fetch = true) } catch (e: Exception) {
                e.rethrowCancellation(); logoOptions?.let { it.copy(favicon = it.favicon?.copy(status = "none")) }
            }
        }
    }
    var googlePhotos by remember(p.id) { mutableStateOf<List<GPhotosLocalPhoto>>(emptyList()) }
    LaunchedEffect(p.id) {
        googlePhotos = try { api.gphotosAvatars(p.id) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    ChoosePhotoDialog(api, p.displayName, personPhotoCandidates(p.identities),
        current = photoKey(p.photo, group = false), ownPhoto = p.photo?.blob.orEmpty(),
        onPick = { key ->
            val logo = logoKind(key)
            if (logo != null) api.setPersonPhoto(p.id, logo = logo) else api.setPersonPhoto(p.id, identity = key)
            onReload()
        },
        onOwn = { path -> api.setPersonPhoto(p.id, path = path); onReload() },
        onDismiss = onDismiss,
        logoTiles = personLogoTiles(logoOptions), riskNote = showsWebsiteIconRisk(logoOptions),
        brandLogoNote = showsBrandLogoNote(logoOptions),
        onShuffle = automaticAvatar(p.avatar, chosen = p.photo != null, identities = p.identities).let { auto ->
            val facesNow = GPhotosHook.facesNow
            if (facesNow != null && canShuffleGooglePhotosFace(auto, p.identities)) {
                { if (api.gphotosShuffleFace(p.id)) facesNow(); onReload() }
            } else null
        },
        googlePhotos = googlePhotos, automatic = automaticAvatar(p.avatar, chosen = p.photo != null, identities = p.identities))
}

/** Channels and identities (views.md "Sections"): identity rows, the default send channel, networks with no chat yet. */
@Composable
private fun ChannelsAndIdentities(
    api: Api,
    p: PersonDetail,
    profileId: String,
    rows: List<IdentityRow>,
    finderDevices: List<FinderDeviceSummary>,
    contactFields: List<ContactField>,
    onOpenConversation: (Long, String) -> Unit,
    onMessageSteam: (Long, NewChatOption) -> Unit,
    onMarkMine: (List<Long>) -> Unit,
    onCopy: (String) -> Unit,
    act: (suspend () -> Unit) -> Unit,
) {
    var detaching by remember(p.id, profileId) { mutableStateOf<IdentityRow?>(null) }
    fun detachable(row: IdentityRow): Boolean {
        val ids = row.identities.map { it.id }.toSet()
        return ids.isNotEmpty() && ids.size < p.identities.size && ids.all { it in p.unlinkableIdentityIds } &&
            (ids.size == 1 || p.defaultRoutes.any { it.identityIds.toSet() == ids })
    }
    fun rowRoutes(row: IdentityRow): List<PersonDefaultRoute> {
        val ids = row.identities.map { it.id }.toSet()
        return p.defaultRoutes.filter { it.identityIds.isNotEmpty() && it.identityIds.toSet() == ids }
    }
    fun changeDefault(route: PersonDefaultRoute) =
        act { api.setDefaultChannel(p.id, profileId, if (p.defaultChannel == route.channel) null else route.channel) }

    Column(Modifier.fillMaxWidth()) {
        for (row in rows) {
            val routes = rowRoutes(row)
            val inline = routes.singleOrNull()
            val remove: (() -> Unit)? = if (detachable(row)) ({ detaching = row }) else null
            val finder = finderDevices.singleOrNull { device ->
                device.provider == row.network && row.identities.singleOrNull()?.id == device.identityId
            }
            IdentityRowItem(p, row, profileIdentityHandles(row, contactFields), onMarkMine, onCopy, remove, inline, inline?.channel == p.defaultChannel,
                onSetDefault = inline?.let { route -> { changeDefault(route) } }, finder = finder,
                onOpenDevice = finder?.let { device -> { onOpenConversation(device.conversationId, device.name) } })
            if (inline == null) {
                for (route in routes) ProfileDefaultRouteRow(route, p.defaultChannel == route.channel, { changeDefault(route) }, remove)
            }
        }
        val shown = rows.flatMap(::rowRoutes).toSet()
        for (route in p.defaultRoutes.filterNot { it in shown }) {
            ProfileDefaultRouteRow(route, p.defaultChannel == route.channel, { changeDefault(route) }, null)
        }
        ProfileReachableChannels(api, p, onOpenConversation, onMessageSteam)
    }
    detaching?.let { row ->
        val destination = row.handles.joinToString(", ").ifBlank { row.name }
        AlertDialog(
            onDismissRequest = { detaching = null },
            title = { Text("Unlink") },
            text = { Text("$destination will become a separate contact. Its chats and accounts stay available.") },
            confirmButton = {
                TextButton(onClick = {
                    detaching = null
                    act { api.unlinkProfileIdentities(p.id, profileId, row.identities.map { it.id }) }
                }) { Text("Unlink") }
            },
            dismissButton = { TextButton(onClick = { detaching = null }) { Text("Cancel") } },
        )
    }
}

/** A compact identity row: glyph, name, handles and how it is linked, with its own ⋮. */
@Composable
private fun IdentityRowItem(
    p: PersonDetail, row: IdentityRow, visibleHandles: List<String>, onMarkMine: (List<Long>) -> Unit,
    onCopy: (String) -> Unit, onRemove: (() -> Unit)?,
    route: PersonDefaultRoute?, isDefault: Boolean, onSetDefault: (() -> Unit)?,
    finder: FinderDeviceSummary?,
    onOpenDevice: (() -> Unit)?,
) {
    var menu by remember { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth().padding(start = ProfileCardInset, end = 4.dp, top = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        NetworkIcon(row.network, 20)
        Spacer(Modifier.width(12.dp))
        val openDevice = if (onOpenDevice == null) Modifier
            else Modifier.clickable(onClickLabel = "Open device chat", onClick = onOpenDevice).padding(vertical = 4.dp)
        Column(Modifier.weight(1f).then(openDevice)) {
            Text(row.name, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val handles = visibleHandles.joinToString(", ").takeIf { it.isNotBlank() && it != row.name }
            val source = finder?.let { networkWithAccount(LocalAccounts.current, row.network, it.accountId) } ?: networkLabel(row.network)
            Text(listOfNotNull(source, handles, finder?.let { finderReportedStatus(it.status) }).joinToString(" · "), style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (route != null) {
                Text("From ${defaultRouteSender(LocalAccounts.current, route)}",
                    style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (route != null && isDefault) Text("Default", style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
            // Why the row belongs to the person, and how the identity is known (directory.md "Provenance").
            val notes = listOfNotNull(rowLinkLabel(p.identities, row), provenanceText(row.identities.flatMap { it.sources }, row.network))
            if (notes.isNotEmpty()) {
                Text(notes.joinToString(" · "), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
        if (!row.network.isFinderNetwork() || onOpenDevice != null || onRemove != null) Box {
            IconButton(onClick = { menu = true }) { Icon(Glyphs.More, contentDescription = "More for ${row.name}", modifier = Modifier.size(20.dp)) }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                if (onOpenDevice != null) MenuItem("Open device chat", Glyphs.Chat, onClick = { menu = false; onOpenDevice() })
                if (!row.network.isFinderNetwork()) MenuItem("Copy", MenuGlyphs.Copy, onClick = { menu = false; onCopy(row.handles.joinToString("\n")) })
                // This address is mine: only this row's identities become the user's own.
                if (!p.isSelf && row.identities.none { it.isNearbyDeviceIdentity() || it.network.isFinderNetwork() }) {
                    MenuItem("This address is mine", Glyphs.Contact, onClick = { menu = false; onMarkMine(row.identities.map { it.id }) })
                }
                if (onSetDefault != null) MenuItem(if (isDefault) "Clear default" else "Make default", Glyphs.Contact,
                    onClick = { menu = false; onSetDefault() })
                if (onRemove != null) MenuItem("Unlink", MenuGlyphs.Delete, onClick = { menu = false; onRemove() })
            }
        }
    }
}

@Composable
private fun ProfileDefaultRouteRow(route: PersonDefaultRoute, selected: Boolean, onSet: () -> Unit, onRemove: (() -> Unit)?) {
    var menu by remember(route) { mutableStateOf(false) }
    val sender = defaultRouteSender(LocalAccounts.current, route)
    Row(Modifier.fillMaxWidth().padding(start = ProfileCardInset, end = 4.dp, top = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        NetworkIcon(route.network, 20)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(route.recipient, fontWeight = FontWeight.Medium)
            Text("${networkLabel(route.network)} · $sender", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (selected) Text("Default", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Box {
            IconButton(onClick = { menu = true }) {
                Icon(Glyphs.More, contentDescription = "More for ${route.recipient}", modifier = Modifier.size(20.dp))
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                MenuItem(if (selected) "Clear default" else "Make default", Glyphs.Contact,
                    onClick = { menu = false; onSet() })
                if (onRemove != null) MenuItem("Unlink", MenuGlyphs.Delete,
                    onClick = { menu = false; onRemove() })
            }
        }
    }
}

private fun defaultRouteSender(accounts: List<Account>, route: PersonDefaultRoute): String =
    accounts.firstOrNull { it.id == route.accountId }?.let { it.remoteName.ifBlank { it.loginId } }
        ?.ifBlank { route.accountId } ?: route.accountId
