package io.most.shared

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable

@Serializable
sealed interface Screen {
    @Serializable
    data object Hub : Screen
    @Serializable
    data class HubChannel(
        val channel: RailChannel?,
        val selectBlastAudience: Boolean = false,
        val openSearchOnEntry: Boolean = false,
    ) : Screen
    @Serializable
    data class FollowUpDetail(val id: Long) : Screen
    // These variants decode saved stacks from builds with a separate activity screen.
    @Serializable
    data class FollowUpReview(val profile: String, val itemId: Long, val revision: String) : Screen
    @Serializable
    data object MuxAIActivity : Screen
    @Serializable
    data class Channel(
        val conversationId: Long,
        val title: String,
        val blastReply: BlastReply? = null,
        val scheduledId: Long? = null,
        val muxLink: String? = null,
        val muxLinkProfile: String? = null,
    ) : Screen
    @Serializable
    data object Accounts : Screen
    @Serializable
    data object Browser : Screen
    @Serializable
    data class EmailExportImport(val itemId: Long) : Screen

    @Serializable
    data object EmailReader : Screen
    @Serializable
    data object MuxAccount : Screen
    @Serializable
    data object MuxImport : Screen
    @Serializable
    data class ImportedArchive(val conversationId: Long? = null, val title: String? = null) : Screen
    @Serializable
    data class Login(val network: String, val flowId: String, val flowName: String, val reconnectAccountId: String = "") : Screen
    @Serializable
    data object TelegramSetup : Screen
    @Serializable
    data class TelegramAddSetup(val hasAccount: Boolean) : Screen
    @Serializable
    data class Person(val personId: Long, val networks: List<String> = emptyList(), val accountIds: List<String> = emptyList(),
        val steamAccount: String = "", val steamIdentity: Long = 0, val preferredEmail: String = "", val typedEmail: String = "") : Screen
    @Serializable
    data class Profile(val personId: Long) : Screen
    @Serializable
    data class DialContactProfile(val number: String) : Screen
    @Serializable
    data class ComparePeople(val personIds: List<Long>, val openPicker: Boolean = false) : Screen
    @Serializable
    data class Activity(val personId: Long) : Screen
    @Serializable
    data class VoiceClone(val personId: Long, val forMux: Boolean = false) : Screen
    @Serializable
    @kotlinx.serialization.SerialName("io.most.shared.Screen.NewConversation")
    data object RetiredNewConversation : Screen
    @Serializable
    data class CalendarDate(val day: Long) : Screen
    @Serializable
    data class CalendarEventDetails(val profileId: String?, val event: CalendarEventReference) : Screen
    @Serializable
    data class CalendarEventForm(
        val profileId: String?, val date: Long, val zone: String, val target: CalendarEventTarget? = null,
        val gridDraft: CalendarGridDraft? = null,
    ) : Screen {
        @kotlinx.serialization.Transient
        internal var initialSettings: CalendarWorkspace? = null
        @kotlinx.serialization.Transient
        internal var initialEdit: CalendarEditOption? = null
    }
    @Serializable
    data class Group(val conversationId: Long, val networks: List<String> = emptyList(), val accountIds: List<String> = emptyList()) : Screen
    @Serializable
    data class GroupProfile(val conversationId: Long) : Screen
    @Serializable
    data class LocalSendVerification(val conversationId: Long, val profileId: String) : Screen
    data class ThreadProfile(val conversationId: Long, val title: String) : Screen
    @Serializable
    data class EditGroup(val conversationId: Long) : Screen
    @Serializable
    data class EditPerson(val personId: Long) : Screen
    @Serializable
    data class Merge(val preselect: List<Long> = emptyList()) : Screen
    @Serializable
    data object Suggestions : Screen
    @Serializable
    data object Logs : Screen
    @Serializable
    data object LiveShares : Screen
    data object Diagnostics : Screen
    @Serializable
    data object McpServer : Screen
    @Serializable
    data object McpActivityLog : Screen
    @Serializable
    data class McpClient(val clientId: String) : Screen
    /** The mux assistant's profile (mux-ai.md "Profile"). */
    @Serializable
    data object MuxAssistantProfile : Screen
    @Serializable
    data class AccountSettings(val accountId: String) : Screen
    @Serializable
    data object Labels : Screen
    @Serializable
    data object Broadcasts : Screen
    @Serializable
    @kotlinx.serialization.SerialName("io.most.shared.Screen.NewBroadcast")
    data object RetiredNewBroadcast : Screen
    @Serializable
    data class Broadcast(val broadcastId: Long) : Screen
    @Serializable
    data class Blast(val id: Long, val firstItemId: Long = 0) : Screen
    @Serializable
    data class EditBlast(val id: Long) : Screen
    @Serializable
    data object VoiceSettings : Screen
    @Serializable
    data object TalkSettings : Screen
    @Serializable
    data object People : Screen
    /** Search everyone: the People directory on its own page (views.md "People directory"). */
    @Serializable
    data object PeopleDirectory : Screen
    @Serializable
    data object GraphSettings : Screen
    /** Graph's world map, centred on [query] (a city) when given (graph.md "Map"). */
    @Serializable
    /** The Map; with [photos] its Photos layer is on, filtered to [photoPerson] when set (google-photos.md). */
    data class GraphMap(val query: String? = null, val photos: Boolean = false, val photoPerson: Long = 0, val photoPersonName: String = "",
        /** Picking a place for this person's location (graph.md "Where people live"). */
        val pickFor: Long = 0, val focusPerson: Long = 0, val focusPlace: String = "", val finderConversation: Long = 0,
        val fromProfileMap: Boolean = false, val profilePlacesAllowed: Boolean = true, val originProfile: String? = null) : Screen {
        @kotlinx.serialization.Transient
        internal var preview: PersonMapFocus? = null
        @kotlinx.serialization.Transient
        internal var previewProfile: String? = null
        @kotlinx.serialization.Transient
        internal var profileContact: MapPersonCard? = null
    }
    @Serializable
    data class GraphNetwork(val focusPerson: Long = 0) : Screen


    /** A person's photo timeline (google-photos.md "Photos with a person"). */
    data class GPhotosTimeline(val personId: Long, val name: String) : Screen
    @Serializable
    data object Profiles : Screen
    @Serializable
    data class ProfileEdit(val profileId: String) : Screen
    /** Only decoded to drop the retired entry from a saved back stack. */
    @Serializable
    @kotlinx.serialization.SerialName("io.most.shared.Screen.Qa")
    data object RetiredBuildChecks : Screen
    @Serializable
    data class Changelog(val openedThrough: String?) : Screen
    @Serializable
    data object Settings : Screen
    /** A page of Settings by itself; route keys map to it through settingsRoute (SettingsRoutes.kt). */
    @Serializable
    data class SettingsPage(val section: SettingsSection) : Screen
    /** Open-source licences (views.md "About"). */
    @Serializable
    data object Licences : Screen
    /** One component's licence by its index in the list, or -1 for most's own GNU AGPL-3.0. */
    @Serializable
    data class LicenceText(val component: Int) : Screen
    /** Connect (views.md "Connect"): the user's codes and the scanner, or a contact's codes to share. */
    @Serializable
    data class Connect(val sharePersonId: Long? = null) : Screen
}

@Serializable
internal data class SearchAudienceReview(val profileId: String, val mode: NewChatMode, val picks: List<ChatPick>) : Screen

/** The app root: a back stack of screens over the hub (views.md "Opening screens"). */
@Composable
fun App(
    client: CoreClient,
    startScreen: Screen? = null,
    floatingMuxAIPreviouslyEnabled: Boolean = false,
    releaseHistoryProgress: ReleaseHistoryProgress? = null,
    copyOneTimeCode: (suspend (OneTimeCode) -> Boolean)? = null,
) {
    val api = remember(client) { Api(client) }
    val floatingMuxAI = rememberFloatingMuxAIPreference(api, floatingMuxAIPreviouslyEnabled)
    val floatingMuxAIState = remember(api) { FloatingMuxAIState() }
    MinuteClock.Run() // keeps every friendly time current (views.md "Times")
    // Feedback (login-and-health.md "Feedback"): the sheet, and on Android the shake that opens it.
    androidx.compose.runtime.LaunchedEffect(api) { FeedbackSettings.load(api) }
    androidx.compose.runtime.LaunchedEffect(api) { api.typingStore.run(api.client.events) }
    androidx.compose.runtime.LaunchedEffect(api) { api.observeSuggestionReads() }
    androidx.compose.runtime.LaunchedEffect(api) { api.serveMuxAICalendarWrites() }
    ShakeToFeedback(FeedbackSettings.shake)
    val diagnosticsSource = remember(api) { coreDiagnosticsSnapshot(api) }
    FeedbackSheetHost(api, diagnostics = { diagnosticsSource.snapshot() })
    DocumentViewerHost() // the PDF and text viewers
    AlbumGridHost(api) // the album grid (views.md "Albums")
    val stack = rememberBackStack(*listOfNotNull(Screen.Hub, startScreen?.takeIf { it != Screen.Hub }).toTypedArray())
    var home by rememberSaveable(stateSaver = HomePagerState.Saver) { mutableStateOf(HomePagerState.create()) }
    var desktopRailExpanded by rememberSaveable { mutableStateOf(true) }
    fun changeHome(next: HomePagerState) { home = next }
    fun push(s: Screen) { stack.push(s) }
    fun pop() { stack.pop() }
    fun replace(s: Screen) {
        if (stack.size == 1) push(s) else stack.replace(s)
    }
    val changelogProgress = remember(releaseHistoryProgress) {
        releaseHistoryProgress ?: ReleaseHistoryProgress(read = { null }, save = {})
    }
    val accounts = rememberAccounts(api)
    // The hub's query, filters, channel, rail and search area outlive the hub screen (views.md).
    val hubChrome = rememberHubChrome(api, restoreSelection = false)
    fun openHomeChannel(channel: RailChannel?) = push(Screen.HubChannel(channel))
    fun selectHubRail(channel: RailChannel) = openHomeChannel(channel)
    fun pickDesktopChannel(channel: RailChannel?) {
        val page = channel?.key ?: HomePagerPage.Inbox
        if (page in home.permanentOrder) {
            stack.popToRoot()
            changeHome(home.open(page))
        } else {
            stack.openWorkspaceDetail(stack.entries.first().id, Screen.HubChannel(channel))
        }
    }
    // The active profile scopes the hub; the switcher sits in the rail (views.md "Profiles").
    val profiles = rememberProfileState(api)
    val conversationMatters = rememberConversationMatters(api, profiles.active, profiles.loaded)
    val muxChat = remember(api, profiles.active, profiles.switches, IncognitoState.on) { MuxAIChatState() }
    LoadMuxAIChatProviders(api, muxChat)
    BindMuxAIAppNavigation(api, profiles, stack, muxChat, floatingMuxAIState)
    fun browserVisible() = stack.top.screen == Screen.Browser ||
        stack.top.screen == Screen.Hub && home.selected == RailView.Browser.layoutKey
    var openedBrowser by remember(api) { mutableStateOf(false) }
    val browserLinks = remember(api, profiles.active, profiles.switches, IncognitoState.revision) {
        androidx.compose.runtime.mutableStateListOf<BrowserLinkOpen>()
    }
    val nextBrowserLink = browserLinks.firstOrNull()
    val browserFactory = if (openedBrowser || browserVisible() || nextBrowserLink != null) rememberBrowserEngineFactory() else null
    androidx.compose.runtime.SideEffect { if (browserVisible()) openedBrowser = true }
    val browser = remember(api, profiles.active, profiles.switches, IncognitoState.revision) {
        BrowserWorkspace(browserFactory)
    }
    androidx.compose.runtime.SideEffect { browser.engineFactory = browserFactory }
    androidx.compose.runtime.DisposableEffect(browser) { onDispose { browser.close() } }
    androidx.compose.runtime.LaunchedEffect(browser, browserFactory, nextBrowserLink) {
        val request = nextBrowserLink ?: return@LaunchedEffect
        if (browserLinks.firstOrNull() != request) return@LaunchedEffect
        browserLinks.removeAt(0)
        browser.engineFactory = browserFactory
        if (browser.openLink(request.url)) {
            openedBrowser = true
            if (!browserVisible()) push(Screen.Browser)
        } else request.fallback()
    }
    BindMuxAIBrowser(api, profiles, browser, ::browserVisible)
    // The full-screen media viewer (views.md "Media viewer"); its Forward is scoped to the active profile.
    MediaViewerHost(api, profiles.scopeId)
    profiles.onEditProfiles = { id -> push(if (id == null) Screen.Profiles else Screen.ProfileEdit(id)) }
    // Opening a person: their person view while there is a way to message them in the active
    // profile, else their profile, so a person known only from Google Photos never lands on an
    // empty chat (views.md).
    val navScope = androidx.compose.runtime.rememberCoroutineScope()
    fun stopPublicBrowser(turn: String) {
        val profile = profiles.active
        navScope.launch {
            try {
                api.stopPublicBrowser(profile, turn)
            } catch (e: Exception) {
                e.rethrowCancellation()
            }
        }
    }
    fun takeOverPublicBrowser(tab: BrowserTab) {
        val turn = browser.publicTurn
        val source = tab.page.url
        val profile = profiles.active
        val switches = profiles.switches
        val privacy = IncognitoState.revision
        navScope.launch {
            try {
                if (turn != null) api.stopPublicBrowser(profile, turn)
                if (profiles.active == profile && profiles.switches == switches && IncognitoState.revision == privacy) {
                    browser.takeOverPublicTab(tab, source, turn)
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
            }
        }
    }
    val homeChromes = remember(api, profiles.active) { mutableMapOf<String, HubChrome>() }
    androidx.compose.runtime.LaunchedEffect(api) { api.hubThreadUpdates.observe(api.client.events, AppForeground.visible) }
    fun openPerson(id: Long, replaceTop: Boolean = false, workspaceSource: Long? = null) {
        val profileId = profiles.scopeId ?: EverythingProfileId
        val origin = home.selected
        val originEntry = stack.top.id
        navScope.launch {
            val screen = try {
                personEntryScreen(api.person(id, profileId), try { api.emailAddresses(id, profileId) } catch (e: Exception) { e.rethrowCancellation(); emptyList() })
            } catch (e: Exception) { e.rethrowCancellation(); Screen.Person(id) }
            if (home.selected == origin && stack.top.id == originEntry &&
                (profiles.scopeId ?: EverythingProfileId) == profileId) {
                if (workspaceSource != null) stack.openWorkspaceDetail(workspaceSource, screen)
                else if (replaceTop) replace(screen) else push(screen)
            }
        }
    }
    // Graph (graph.md): its rail entry and settings show only while the core says it is on.
    val graph = rememberGraphState(api, profiles.scopeId) { profiles.loaded }
    // The colour or one-colour network icons, as last chosen (views.md "Network branding").
    androidx.compose.runtime.LaunchedEffect(api) { NetworkLogos.observe(api) }
    // Google Photos exports: the hub chips, the import bars and Settings share one status.
    GPhotosStatusSync(api)
    // The mux assistant's live status on its hub row (views.md "Hub list").
    MuxAIStatusSync(api)
    // The Direct Share targets follow the active profile and its chats (apps.md "Sharing to mux").
    ShareShortcutsSync(api, profiles.scopeId)
    // The viewer's Show on map: the Map's Photos layer centred on the photo's place.
    androidx.compose.runtime.DisposableEffect(Unit) {
        GPhotosHook.showOnMap = { photo -> AppNavigation.request(NavRequest.PhotoMap(photo.city)) }
        onDispose { GPhotosHook.showOnMap = null }
    }
    // Which screen slow frames belong to (diagnostics.md).
    androidx.compose.runtime.LaunchedEffect(stack) {
        androidx.compose.runtime.snapshotFlow { stack.top.screen }.collect {
            DiagnosticsScreen.shown(it)
            // Opening a chat or person counts towards its Direct Share rank (apps.md "Sharing to mux").
            shareUsageKey(it)?.let { key -> ShareHook.recordUse?.invoke(key) }
        }
    }
    var correctionItemId by remember { mutableStateOf<Long?>(null) }
    // Notification taps arrive here whether the app was open, in the background or starting.
    androidx.compose.runtime.LaunchedEffect(profiles.loaded) {
        AppNavigation.requests.collect { r ->
            if (r == null) return@collect
            if (r is NavRequest.MatterNotification) {
                if (!profiles.loaded) return@collect
                val profile = profiles.active
                val destination = if (IncognitoState.on) null else try {
                    api.resolveMuxAILink(r.link, profile)
                } catch (error: Exception) {
                    error.rethrowCancellation()
                    null
                }
                if (destination != null && destination.followUpId > 0 && profiles.active == profile &&
                    !IncognitoState.on && AppNavigation.requests.value == r &&
                    stack.top.screen != Screen.FollowUpDetail(destination.followUpId)) {
                    applyNavRequest(stack, NavRequest.MuxLink(r.link, destination, profile))
                }
                AppNavigation.consumed(r)
                return@collect
            }
            if (r is NavRequest.Person && r.profileId != null) {
                if (!profiles.loaded) return@collect
                if (r.profileId != GlobalProfileId && r.profileId != EverythingProfileId && profiles.profile(r.profileId) == null) {
                    AppNavigation.consumed(r)
                    return@collect
                }
                if (profiles.active != r.profileId) {
                    stack.popToRoot()
                    profiles.select(r.profileId)
                    changeHome(home.configure(home.permanentOrder, profiles.active))
                }
            }
            val overlayProfile = when (r) {
                is NavRequest.MuxLink -> r.profileId
                is NavRequest.CalendarReceipt -> r.profileId
                else -> null
            }
            if (overlayProfile != null && (!profiles.loaded || profiles.active != overlayProfile || IncognitoState.on)) {
                AppNavigation.consumed(r)
                return@collect
            }
            applyNavRequest(stack, r, onCodeCorrection = { correctionItemId = it }, onHubRail = ::selectHubRail)
            if (r is NavRequest.Hub) {
                changeHome(home.backToHome())
                profiles.select(r.profileId)
            }
            // A request's notification: the hub on the Requests filter (requests.md "Notifications").
            if (r is NavRequest.Requests) openHomeChannel(RequestsChannel)
            AppNavigation.consumed(r)
        }
    }
    val pageRoute = remember(stack.top.id, stack.top.screen, home.selected, profiles.active, IncognitoState.revision) {
        MuxPageRoute()
    }
    val pageId = if (browserVisible()) Screen.Browser.muxPageId() else pageRoute.nestedPages.values.singleOrNull() ?: when {
        stack.top.screen == Screen.EmailReader -> stack.entries.getOrNull(stack.size - 2)?.screen?.muxPageId()
            ?: "channel"
        stack.top.screen == Screen.Hub && home.selected != HomePagerPage.Inbox -> when (home.selected) {
            HomePagerPage.Calendar -> "calendar"
            HomePagerPage.LeftRail -> "left-rail"
            HomePagerPage.RightRail -> "right-rail"
            else -> "home-page"
        }
        (stack.top.screen as? Screen.HubChannel)?.channel?.calendar == true -> "calendar"
        else -> stack.top.screen.muxPageId()
    }
    val pageSelection = pageRoute.selection().takeUnless { IncognitoState.on || browserVisible() }
    val mapCapture = if (stack.top.screen is Screen.GraphMap && !IncognitoState.on) pageRoute.mapCaptures.lastOrNull() else null
    val publishedPage = remember(pageId, profiles.active, pageSelection, mapCapture) {
        MuxPageContext(pageId, profiles.active, pageSelection?.context, mapCapture, pageSelection?.visibleMessages)
    }
    androidx.compose.runtime.SideEffect {
        FloatingMuxAIPage.publish(
            publishedPage.takeIf { profiles.loaded && !IncognitoState.on },
            profiles.active.takeIf { profiles.loaded && !IncognitoState.on },
            profiles.takeIf { it.loaded && !IncognitoState.on },
        )
    }
    androidx.compose.runtime.DisposableEffect(api) { onDispose { FloatingMuxAIPage.publish(null, null) } }
    val messageSpeech = androidx.compose.runtime.remember(api) { MessageSpeechState() }
    val floatingFootprint = remember { FloatingMuxAIFootprint() }
    val showFloatingMuxAI = floatingMuxAI.enabled || floatingMuxAIState.expanded ||
        floatingMuxAIState.navigationConversation != null || browser.sharing
    val presenceScreen = when (stack.top.screen) {
        Screen.Hub, is Screen.HubChannel, is Screen.GraphMap, is Screen.Profile, is Screen.Person,
        is Screen.Channel -> true
        else -> false
    }
    val presenceProfile = profiles.scopeId ?: EverythingProfileId
    val presenceEnabled = profiles.loaded && presenceScreen
    val presenceAccess = rememberMapLocationAccess(api, presenceEnabled, protectSources = true)
    var finderPresenceRetry by remember(api, presenceProfile) { mutableIntStateOf(0) }
    val retryFinderPresence: () -> Unit = remember(api, presenceProfile) { { finderPresenceRetry++ } }
    val presence = rememberScopedPersonPresence(api, presenceProfile, presenceEnabled,
        locations = graph.state == "on", finderAccounts = accounts.any { it.network.isFinderNetwork() },
        pollLive = stack.top.screen is Screen.GraphMap || stack.top.screen == Screen.Hub && home.selected == RailView.Map.layoutKey,
        access = presenceAccess, finderRetry = finderPresenceRetry, retryFinder = retryFinderPresence)
    val storyRings = rememberMapStoryRings(presenceEnabled && !IncognitoState.on, graph, profiles)
    val contactStoryRings = remember(profiles.scopeId, storyRings) { ContactStoryRings(profiles.scopeId, storyRings) }
    MostTheme { androidx.compose.runtime.CompositionLocalProvider(
        LocalMessageSpeech provides messageSpeech,
        LocalMuxPageRoute provides pageRoute,
        LocalFloatingMuxAIPreference provides floatingMuxAI,
        LocalHubMuxAIDock provides remember(api) { HubMuxAIDock() }.takeIf { showFloatingMuxAI },
        LocalInboxChrome provides hubChrome,
        LocalMuxAIChat provides muxChat,
        LocalConversationMatters provides conversationMatters,
        LocalOpenConversationMatter provides { id -> push(Screen.FollowUpDetail(id)) },
        LocalFloatingMuxAIFootprint provides floatingFootprint,
        LocalAccounts provides accounts, LocalProfiles provides profiles, LocalGraph provides graph,
        LocalPersonPresence provides presence,
        LocalContactStoryRings provides contactStoryRings,
        LocalDiagnosticsSnapshot provides remember(api) { coreDiagnosticsSnapshot(api) },
        LocalCalendarEventEditor provides { form -> push(form) },
        LocalOpenTalkSettings provides { push(Screen.TalkSettings) },
        LocalCalendarOpenEvent provides { event -> push(Screen.CalendarEventDetails(profiles.scopeId, event)) },
        LocalCalendarOpenSource provides { source -> push(Screen.Channel(source.conversationId, source.title)) },
        LocalOpenMuxAIToolSource provides { link, destination, profile -> push(destination.toScreen(link, profile)) },
    ) { SaveContactHost(api, onOpenPerson = {
        val profile = Screen.Profile(it)
        if (stack.top.screen is Screen.DialContactProfile) replace(profile) else push(profile)
    }) {
        Surface {
            LinkSheetHost(api) { url, fallback -> browserLinks += BrowserLinkOpen(url, fallback) }
            // Each stack entry gets its own state, so two person views in a row never share a filter.
            // One screen by its stack entry; Settings also draws its sections' screens beside its tabs.
            lateinit var render: @Composable (Screen) -> Unit
            val settingsNav = SettingsNav(open = { push(it) }, openHubRail = ::selectHubRail)
            render = { screen ->
            val hostedHome = LocalHostedHubPage.current
            val screenActive = LocalScreenActive.current
            val desktopWorkspace = LocalDesktopWorkspace.current
            val workspaceSource = LocalWorkspaceSource.current
            val desktopHomePage = home.selected.takeUnless(HomePagerPage::isRail) ?: home.permanentOrder.first()
            fun openHubConversation(destination: Screen) {
                if (workspaceSource == null) push(destination)
                else stack.openWorkspaceDetail(workspaceSource.id, destination)
            }
            fun openHomeView(view: RailView) {
                when (view) {
                    RailView.Map -> push(Screen.GraphMap())
                    RailView.Network -> push(Screen.GraphNetwork())
                    RailView.Browser -> push(Screen.Browser)
                    else -> Unit
                }
            }
            when (val s = screen) {
                is Screen.HubChannel -> {
                    val owner = LocalTemporaryHubSearch.current
                    if (owner == null || profiles.loaded) {
                        val session = owner?.session(TemporaryHubSearchAccess(
                            api, profiles.scopeId ?: EverythingProfileId, profiles.switches,
                            IncognitoState.on, IncognitoState.revision,
                        ))
                        val page = remember(api, s, profiles.active, session) {
                            HubChrome(api, navScope, session ?: SearchSession()).also { it.pick(s.channel, rememberChannel = false) }
                        }
                        androidx.compose.runtime.LaunchedEffect(page) { page.load(restoreSelection = false) }
                        androidx.compose.runtime.key(session) {
                            androidx.compose.runtime.CompositionLocalProvider(
                                LocalHostedHubPage provides HostedHubPage(
                                    s.channel?.key ?: HomePagerPage.Inbox, page, destination = true, searchOnly = s.openSearchOnEntry,
                                ),
                            ) { render(Screen.Hub) }
                        }
                    }
                }
                is Screen.CalendarDate -> ProfileCalendarDate(api, profiles.scopeId, s.day, onBack = { pop() })
                is Screen.CalendarEventForm -> CalendarEventPage(api, s, onBack = { pop() })
                is Screen.CalendarEventDetails -> CalendarEventDetailsPage(api, s, onBack = { pop() })
                Screen.Hub -> HubScreen(api,
                    onOpenThread = { t, networks, accounts -> openHubConversation(threadScreen(t, networks, accounts, profiles.scopeId)) },
                    onOpenConversation = { conversation ->
                        openHubConversation(if (conversation.kind == "event")
                            Screen.CalendarEventDetails(profiles.scopeId, CalendarEventReference.Timeline(conversation.id))
                        else Screen.Channel(conversation.id, conversation.title))
                    },
                    onOpenScheduled = { conversation, id -> openHubConversation(Screen.Channel(conversation.id, conversation.title, scheduledId = id)) },
                    onOpenPerson = { openPerson(it, workspaceSource = workspaceSource?.id) },
                    onOpenContactChat = { id -> openHubConversation(Screen.Person(id)) },
                    onOpenProfile = { openHubConversation(Screen.Profile(it)) },
                    onAccounts = { push(Screen.Accounts) },
                    onLabels = { push(Screen.Labels) },
                    onEditPerson = { push(Screen.EditPerson(it)) },
                    onOpenSearchChat = ::openHubConversation,
                    onOpenInboxSearch = { push(it) },
                    onDismissInboxSearch = if (hostedHome?.searchOnly == true) ::pop else null,
                    onReviewSearchAudience = { audience, mode ->
                        val review = SearchAudienceReview(audience.scope.profileId, mode, audience.picks)
                        if (stack.top.screen != review) push(review)
                    },
                    onOpenFollowUp = { openHubConversation(Screen.FollowUpDetail(it)) },
                    onOpenChannel = { id, title -> openHubConversation(Screen.Channel(id, title)) },
                    onEditGroup = { push(Screen.EditGroup(it)) },
                    onSettings = { push(Screen.Settings) },
                    onOpenPinSettings = { push(settingsRouteScreen("pin-settings")) },
                    onOpenSearchDestination = settingsNav::go,
                    onChangelog = { push(Screen.Changelog(changelogProgress.readThrough)) },
                    onSuggestions = { push(Screen.Suggestions) },
                    onConnect = { push(Screen.Connect()) },
                    onOpenMe = {
                        navScope.launch {
                            val id = try { api.primarySelfPersonId() }
                                catch (e: Exception) { e.rethrowCancellation(); null }
                            openHubConversation(id?.let { Screen.Profile(it) } ?: settingsRouteScreen("my-addresses"))
                        }
                    },
                    chrome = hostedHome?.chrome ?: hubChrome,
                    railChrome = if (desktopWorkspace) hubChrome else hostedHome?.chrome ?: hubChrome,
                    onOpenHomeSidebar = if (hostedHome?.destination == true || desktopWorkspace) null else {
                        { changeHome(home.open(HomePagerPage.LeftRail)) }
                    },
                    onBackFromPage = if (hostedHome?.destination == true && !desktopWorkspace) ::pop else null,
                    homeShell = if (hostedHome?.destination == true && desktopWorkspace) HubHomeShell(
                        selected = hostedHome.key,
                        active = screenActive || workspaceSource != null,
                        onPickChannel = ::pickDesktopChannel,
                        onPickView = ::openHomeView,
                    ) { _, rail, inbox ->
                        DesktopWorkspaceRail(desktopRailExpanded, hubChrome.railEdit.editing,
                            onToggle = { desktopRailExpanded = !desktopRailExpanded }, rail = rail, content = inbox)
                    } else if (hostedHome != null) null else HubHomeShell(
                        selected = if (desktopWorkspace) desktopHomePage else home.selected,
                        active = (screenActive || workspaceSource != null) &&
                            (if (desktopWorkspace) desktopHomePage else home.selected) == HomePagerPage.Inbox,
                        onPickChannel = if (desktopWorkspace) ::pickDesktopChannel else ::openHomeChannel,
                        onPickView = ::openHomeView,
                    ) { sections, rail, inbox ->
                        androidx.compose.runtime.SideEffect {
                            if (profiles.loaded) {
                                val configured = home.configure(sections.homeRows.map { it.key }, profiles.active)
                                if (home.profileId != null && configured.profileId != home.profileId) stack.popToRoot()
                                changeHome(configured)
                            }
                        }
                        @Composable
                        fun hubPage(key: String, channel: RailChannel?) {
                            val page = homeChromes.getOrPut(key) {
                                HubChrome(api, navScope).also { it.pick(channel, rememberChannel = false) }
                            }
                            androidx.compose.runtime.LaunchedEffect(page) { page.load(restoreSelection = false) }
                            androidx.compose.runtime.LaunchedEffect(page, channel) {
                                if (page.channel?.key == channel?.key) page.refreshSelected(listOfNotNull(channel))
                                else page.pick(channel, rememberChannel = false)
                            }
                            androidx.compose.runtime.CompositionLocalProvider(LocalHostedHubPage provides HostedHubPage(key, page)) {
                                render(Screen.Hub)
                            }
                        }
                        PlatformBackHandler(enabled = screenActive &&
                            (home.selected != home.permanentOrder.first() || hubChrome.railEdit.editing)) {
                            if (hubChrome.railEdit.editing) hubChrome.railEdit = RailEdit()
                            else changeHome(home.backToHome())
                        }
                        val pageState = if (platformCapabilities.resizableRail) rememberSaveableStateHolder() else null
                        @Composable
                        fun homePage(key: String, active: Boolean) {
                            androidx.compose.runtime.CompositionLocalProvider(
                                LocalScreenActive provides (active && screenActive),
                                LocalWorkspaceSource provides workspaceSource.takeIf { active },
                            ) {
                                when {
                                    HomePagerPage.isRail(key) -> rail()
                                    key == HomePagerPage.Inbox -> inbox()
                                    else -> {
                                        val row = sections.page(key)
                                        when (row?.view) {
                                            RailView.Map -> {
                                                ReportMuxPageId(Screen.GraphMap().muxPageId())
                                                render(Screen.GraphMap())
                                            }
                                            RailView.Browser -> {
                                                ReportMuxPageId(Screen.Browser.muxPageId())
                                                render(Screen.Browser)
                                            }
                                            RailView.Network -> {
                                                ReportMuxPageId(Screen.GraphNetwork().muxPageId())
                                                render(Screen.GraphNetwork())
                                            }
                                            else -> if (row != null) hubPage(key, row.channel)
                                        }
                                    }
                                }
                            }
                        }
                        val pageContent: @Composable (String, Boolean) -> Unit = { key, active ->
                            if (pageState == null) homePage(key, active)
                            else pageState.SaveableStateProvider(key) { homePage(key, active) }
                        }
                        if (desktopWorkspace) {
                            val index = home.permanentOrder.indexOf(desktopHomePage)
                            fun pageAction(offset: Int): (() -> Unit)? = home.permanentOrder.getOrNull(index + offset)
                                ?.let { page -> { stack.popToRoot(); changeHome(home.open(page)) } }
                            DesktopWorkspaceRail(desktopRailExpanded, hubChrome.railEdit.editing,
                                onToggle = { desktopRailExpanded = !desktopRailExpanded },
                                rail = { pageContent(HomePagerPage.LeftRail, false) },
                                previousPage = pageAction(-1), nextPage = pageAction(1),
                                content = { pageContent(desktopHomePage, true) })
                        } else {
                            HomePager(home, ::changeHome, swipeEnabled = screenActive && !hubChrome.railEdit.editing,
                                editing = hubChrome.railEdit.editing, content = pageContent)
                        }
                    },
                    railBottomContent = {
                        ProfileSwitcher(profiles) { id ->
                            if (id != profiles.active) {
                                if (workspaceSource != null) {
                                    stack.popToRoot()
                                    changeHome(home.backToHome())
                                }
                                profiles.select(id)
                                if (hubChrome.channel?.calendar != true) hubChrome.pick(null)
                            }
                        }
                    },
                    onRailView = { v ->
                        when (v) {
                            RailView.Map -> push(Screen.GraphMap())
                            RailView.Network -> push(Screen.GraphNetwork())
                            RailView.Browser -> push(Screen.Browser)
                            else -> {} // Inbox and the rail filters narrow the hub in place
                        }
                    },
                    onOpenPhotos = { id, name -> push(Screen.GPhotosTimeline(id, name)) },
                    onOpenBlast = { openHubConversation(Screen.Blast(it)) })
                is Screen.Group -> GroupScreen(api, s.conversationId, onBack = { pop() }, initialNetworks = s.networks, initialAccountIds = s.accountIds,
                    onOpenProfile = { push(Screen.GroupProfile(it)) },
                    onOpenConversation = { id, title -> push(Screen.Channel(id, title)) },
                    onOpenPerson = { push(Screen.Profile(it)) })
                is Screen.GroupProfile -> GroupProfileScreen(api, s.conversationId, onBack = { pop() },
                    onMerge = { push(Screen.EditGroup(it)) },
                    onOpenConversation = { id, title -> push(Screen.Channel(id, title)) },
                    onOpenPerson = { push(Screen.Profile(it)) })
                is Screen.ThreadProfile -> ThreadProfileScreen(api, s.conversationId, s.title,
                    onBack = { pop() }, onOpenPerson = { push(Screen.Profile(it)) })
                is Screen.LocalSendVerification -> LocalSendVerificationSheet(api, s.conversationId, s.profileId, onDismiss = { pop() })
                is Screen.EditGroup -> EditGroupScreen(api, s.conversationId, onBack = { pop() },
                    onDone = { pop() })
                is Screen.EditPerson -> EditPersonScreen(api, s.personId, onBack = { pop() },
                    onDone = { pop() })
                is Screen.Person -> androidx.compose.runtime.key(s.typedEmail.takeIf { it.isNotEmpty() }?.let { profiles.scopeId }) {
                    PersonScreen(api, s.personId, onBack = { pop() },
                        preferredSteamAccount = s.steamAccount, preferredSteamIdentity = s.steamIdentity,
                        preferredEmail = s.preferredEmail, typedEmail = s.typedEmail,
                        onOpenConversation = { id, title -> push(Screen.Channel(id, title)) },
                        onOpenProfile = { push(Screen.Profile(it)) },
                        onOpenFinderMap = { push(Screen.GraphMap(finderConversation = it)) })
                }
                is Screen.DialContactProfile -> DialContactProfileScreen(api, s.number, onBack = { pop() },
                    onResolved = { replace(Screen.Profile(it)) })
                is Screen.Profile -> ProfileScreen(api, s.personId, onBack = { pop() },
                    onOpenMuxProfile = { replace(Screen.MuxAssistantProfile) },
                    onDeviceOwnerChanged = { replace(Screen.Profile(it)) },
                    onPersonRegrouped = { replace(Screen.Profile(it)) },
                    onVerifyLocalSend = { id, profile -> push(Screen.LocalSendVerification(id, profile)) },
                    onMessage = { id -> stack.openChatFromProfile(id) },
                    onMessageSteam = { id, option -> push(Screen.Person(id, steamAccount = option.accountId, steamIdentity = option.identityId)) },
                    onAllActivity = { push(Screen.Activity(it)) },
                    onVoiceClone = { push(Screen.VoiceClone(it)) },
                    onEdit = { push(Screen.EditPerson(it)) },
                    onShare = { push(Screen.Connect(sharePersonId = it)) },
                    onOpenProfile = { push(Screen.Profile(it)) },
                    onOpenMap = { push(Screen.GraphMap(it)) },
                    onOpenFinderMap = { push(Screen.GraphMap(finderConversation = it)) },
                    onOpenAddressMap = { focus, place ->
                        push(Screen.GraphMap(focusPerson = focus.personId, focusPlace = place.id).also {
                            it.preview = focus.onlyPlace(place.id)
                            it.previewProfile = profiles.active
                        })
                    },
                    onOpenEmail = { id, address -> push(Screen.Person(id, preferredEmail = address)) },
                    onOpenDate = { push(Screen.CalendarDate(it)) },
                    onPickLocation = { push(Screen.GraphMap(pickFor = it)) },
                    onOpenPersonMap = { opening ->
                        push(Screen.GraphMap(focusPerson = opening.person.personId, fromProfileMap = true,
                            profilePlacesAllowed = opening.combinedAllowed, originProfile = profiles.active).also {
                            it.preview = opening.preview
                            it.previewProfile = profiles.active
                            it.profileContact = opening.person
                        })
                    },
                    onOpenPersonGraph = { push(Screen.GraphNetwork(focusPerson = it)) },
                    onOpenPhotoMap = { city, id, name -> push(Screen.GraphMap(city, photos = true, photoPerson = id, photoPersonName = name)) },
                    onOpenPhotos = { id, name -> push(Screen.GPhotosTimeline(id, name)) },
                    onOpenConversation = { id, title -> push(Screen.Channel(id, title)) },
                    onCompare = { push(Screen.ComparePeople(listOf(it), openPicker = true)) })
                is Screen.ComparePeople -> androidx.compose.runtime.key(api, profiles.activeProfile.id) {
                    ComparePeopleScreen(api, s.personIds, s.openPicker, profiles.activeProfile.id, onBack = { pop() },
                        onOpenProfile = { push(Screen.Profile(it)) },
                        onOpenGroup = { id, title -> push(Screen.Channel(id, title)) })
                }
                is Screen.VoiceClone -> VoiceClonePage(api, s.personId, onBack = { pop() }, forMux = s.forMux)
                is Screen.Activity -> ActivityScreen(api, s.personId, onBack = { pop() },
                    onOpenConversation = { id, title -> push(Screen.Channel(id, title)) })
                is SearchAudienceReview -> androidx.compose.runtime.key(profiles.active, s) {
                    val eligible = s.profileId == (profiles.scopeId ?: EverythingProfileId) && !IncognitoState.on &&
                        s.mode != NewChatMode.Conversation && s.picks.isNotEmpty() && chatSelectionProblem(s.mode, s.picks) == null
                    if (profiles.loaded && eligible) {
                        SearchAudienceReviewScreen(api, s.mode, s.picks, s.profileId, onBack = { pop() },
                            onOpenConversation = { id, title -> replace(Screen.Channel(id, title)) },
                            onOpenBlast = { replace(Screen.Blast(it)) },
                        )
                    } else androidx.compose.runtime.LaunchedEffect(screenActive, profiles.loaded, eligible) {
                        if (screenActive && profiles.loaded && !eligible) pop()
                    }
                }
                is Screen.Merge -> MergeScreen(api, s.preselect, onBack = { pop() },
                    onDone = { openPerson(it, replaceTop = true) })
                Screen.Suggestions -> SuggestionsScreen(api, onBack = { pop() },
                    onOpenPerson = { push(suggestionCandidateScreen(it)) },
                    onOpenGroup = { push(Screen.Channel(it, "")) })
                Screen.MuxAIActivity, is Screen.FollowUpReview -> Unit // Removed routes are filtered from saved stacks.
                is Screen.FollowUpDetail -> androidx.compose.runtime.key(profiles.active, s.id) {
                    if (profiles.loaded) FollowUpPage(api, profiles.active, s.id, onBack = { pop() },
                        onSource = { link, destination ->
                            val target = destination.toScreen(link, profiles.scopeId)
                            push(if (target is Screen.Channel) target.copy(muxLinkProfile = profiles.active) else target)
                        })
                }
                is Screen.Channel -> ChannelScreen(api, s.conversationId, s.title, onBack = { pop() }, blastReply = s.blastReply, scheduledId = s.scheduledId,
                    muxLink = s.muxLink, muxLinkProfile = s.muxLinkProfile, onOpenMuxLink = { link, dest -> push(dest.toScreen(link, profiles.scopeId)) },
                    onOpenProfile = { push(Screen.Profile(it)) },
                    onOpenGroup = { push(Screen.GroupProfile(it)) },
                    onOpenThreadProfile = { id, title -> push(Screen.ThreadProfile(id, title)) },
                    onOpenConversation = { push(Screen.Channel(it, "")) },
                    onVerifyLocalSend = { id, profile -> push(Screen.LocalSendVerification(id, profile)) },
                    onOpenMuxProfile = { push(Screen.MuxAssistantProfile) },
                    onOpenMuxSettings = { push(settingsRouteScreen("mux-ai")) },
                    onOpenFinderAccount = { push(Screen.AccountSettings(it)) },
                    onOpenFinderMap = { push(Screen.GraphMap(finderConversation = it)) })
                Screen.MuxAssistantProfile -> MuxAssistantProfileScreen(api, onBack = { pop() },
                    onConfiguration = { push(settingsRouteScreen("mux-ai")) },
                    onVoiceClone = { navScope.launch { push(api.myVoiceDestination(forMux = true)) } },
                    onOpenMatter = { push(Screen.FollowUpDetail(it)) })
                Screen.MuxAccount, Screen.MuxImport, is Screen.ImportedArchive ->
                    MuxArchiveScreen(api.client, onBack = { pop() })
                is Screen.EmailExportImport -> EmailExportImportScreen(api, s.itemId, onBack = { pop() })
                Screen.EmailReader -> Unit // NavHost renders the transient reader entry.
                Screen.Accounts -> AccountsScreen(api,
                    onBack = { pop() },
                    onLogin = { network, flow -> push(Screen.Login(network, flow.id, flow.name)) },
                    onTelegramSetup = { hasAccount -> push(Screen.TelegramAddSetup(hasAccount)) },
                    onAccount = { push(Screen.AccountSettings(it)) },
                    onGlobalSettings = { settingsNav.go(SettingsSection.AccountsGlobal.target) },
                    onMuxAccount = { push(Screen.MuxAccount) })
                is Screen.AccountSettings -> AccountSettingsScreen(api, s.accountId, onBack = { pop() },
                    onLogin = { network, flow -> push(Screen.Login(network, flow.id, flow.name)) },
                    onTrackingSettings = { push(settingsRouteScreen("tracking")) },
                    onTelegramSetup = { push(Screen.TelegramSetup) },
                    onOpen = { push(it) })
                is Screen.Login -> LoginScreen(api, s.network, s.flowId, s.flowName, onDone = { pop() },
                    onSwitchFlow = { replace(Screen.Login(s.network, it.id, it.name, s.reconnectAccountId)) },
                    reconnectAccountId = s.reconnectAccountId)
                Screen.TelegramSetup -> TelegramSetupScreen(api, onDone = { pop() })
                is Screen.TelegramAddSetup -> TelegramSetupScreen(api, onDone = { pop() }, hasAccount = s.hasAccount,
                    onSignIn = { flow -> replace(Screen.Login("telegram", flow.id, flow.name)) })
                Screen.Logs -> LogsScreen(api, onBack = { pop() })
                Screen.LiveShares -> LiveSharesScreen(api, onBack = { pop() })
                Screen.Diagnostics -> DiagnosticsScreen(onBack = { pop() }, onLogs = { push(Screen.Logs) },
                    onPerformance = { push(Screen.SettingsPage(SettingsSection.Performance)) })
                Screen.McpServer -> McpServerScreen(api, onBack = { pop() },
                    onOpenClient = { push(Screen.McpClient(it.id)) }, onOpenActivityLog = { push(Screen.McpActivityLog) })
                Screen.McpActivityLog -> McpActivityLogScreen(api, onBack = { pop() })
                is Screen.McpClient -> McpClientScreen(api, s.clientId, onBack = { pop() })
                Screen.Labels -> LabelsScreen(api, onBack = { pop() })
                Screen.Broadcasts -> BroadcastsScreen(api, onBack = { pop() },
                    onNew = { push(Screen.HubChannel(null, selectBlastAudience = true)) },
                    onOpen = { push(Screen.Broadcast(it)) }, onOpenBlast = { push(Screen.Blast(it)) })
                is Screen.EditBlast -> BlastAudienceScreen(api, s.id, onBack = { pop() }, onSaved = { pop() })
                is Screen.Blast -> BlastScreen(api, s.id, s.firstItemId, onBack = { pop() }, onEdit = { push(Screen.EditBlast(s.id)) },
                    onOpenSource = { id, title, reply -> push(Screen.Channel(id, title, blastReply = reply)) })
                is Screen.Broadcast -> BroadcastScreen(api, s.broadcastId, onBack = { pop() }, onOpenConversation = { id, title -> push(Screen.Channel(id, title)) })
                Screen.VoiceSettings -> VoiceSettingsScreen(api, onBack = { pop() })
                Screen.TalkSettings -> TalkSettingsScreen(api, onBack = { pop() },
                    onMyVoice = { navScope.launch { push(api.myVoiceDestination()) } })
                Screen.People -> PeoplePage(api, onBack = { pop() },
                    onOpenPerson = { push(suggestionCandidateScreen(it)) },
                    onOpenGroup = { push(Screen.Channel(it, "")) })
                Screen.PeopleDirectory -> PeopleDirectoryScreen(api, onBack = { pop() },
                    onOpenPerson = { push(Screen.Profile(it)) },
                    onOpenChannel = { id, title -> push(Screen.Channel(id, title)) },
                    onAccounts = { push(Screen.Accounts) },
                    onAddTo = { push(Screen.Merge(preselect = listOf(it))) },
                    onMerged = { openPerson(it) })
                Screen.Browser -> BrowserScreen(browser, screenActive, onBack = {
                    if (stack.top.screen == Screen.Browser) pop() else changeHome(home.backToHome())
                }, onShare = floatingMuxAIState::open, onStopPublic = ::stopPublicBrowser,
                    onTakeOverPublic = ::takeOverPublicBrowser)
                is Screen.GraphNetwork -> androidx.compose.runtime.key(api, profiles.active) {
                    GraphNetworkScreen(api, onBack = { pop() }, onOpenProfile = { push(Screen.Profile(it)) },
                        onOpenNameGroup = { id, title, merged ->
                            push(if (merged) Screen.Group(id) else Screen.Channel(id, title))
                        }, focusPerson = s.focusPerson, profileScope = profiles.scopeId,
                        onCompare = { push(Screen.ComparePeople(it)) })
                }
                is Screen.GPhotosTimeline -> GPhotosTimelineScreen(api, s.personId, s.name, onBack = { pop() },
                    onOpenProfile = { push(Screen.Profile(it)) })
                is Screen.GraphMap -> androidx.compose.runtime.key(api, profiles.active) {
                    val scopeMatches = s.originProfile == null || s.originProfile == profiles.active
                    val preview = remember(s) { s.preview.takeIf { s.previewProfile == profiles.active } }
                    val profileContact = remember(s) { s.profileContact.takeIf { s.previewProfile == profiles.active } }
                    androidx.compose.runtime.SideEffect { s.preview = null; s.profileContact = null }
                    WorldMapScreen(api, onBack = { pop() }, onOpenProfile = { push(Screen.Profile(it)) }, query = s.query,
                        photosOn = s.photos, photoPerson = s.photoPerson, photoPersonName = s.photoPersonName, pickFor = s.pickFor,
                        focusPerson = if (scopeMatches) s.focusPerson else 0L, focusPlace = s.focusPlace, preview = preview,
                        onOpenPhotos = { id, name -> push(Screen.GPhotosTimeline(id, name)) },
                        onOpenActivitySource = { push(Screen.Channel(it.conversationId, "")) },
                        finderConversation = s.finderConversation,
                        fromProfileMap = s.fromProfileMap && scopeMatches, profilePlacesAllowed = s.profilePlacesAllowed,
                        profileContact = profileContact,
                        onOpenDevice = { id, title -> push(Screen.Channel(id, title)) })
                }
                Screen.GraphSettings -> GraphSettingsScreen(api, onBack = { pop() },
                    onNotifications = { push(settingsRouteScreen("notifications")) },
                    onStorage = { push(settingsRouteScreen("storage")) })
                Screen.Profiles -> ProfilesScreen(api, onBack = { pop() }, onOpen = { push(Screen.ProfileEdit(it)) },
                    onQuietHours = { push(settingsRouteScreen("quiet-hours")) })
                is Screen.Connect -> ConnectScreen(api, s.sharePersonId, onBack = { pop() },
                    onOpenConversation = { id, title -> replace(Screen.Channel(id, title)) },
                    onOpenPerson = { push(Screen.Profile(it)) })
                is Screen.ProfileEdit -> ProfileEditScreen(api, s.profileId, onBack = { pop() },
                    onOpenThread = { push(threadScreen(it, profileId = profiles.scopeId)) })
                is Screen.Changelog -> ReleaseHistoryScreen(muxReleaseHistory, s.openedThrough, changelogProgress, onBack = { pop() })
                Screen.RetiredBuildChecks, Screen.RetiredNewConversation, Screen.RetiredNewBroadcast -> Unit
                Screen.Settings -> SettingsScreen(api, settingsNav, onBack = { pop() }, embed = { render(it) })
                is Screen.SettingsPage -> SettingsPage(api, s.section, settingsNav, onBack = { pop() })
                Screen.Licences -> OpenSourceLicencesScreen(onBack = { pop() }, onOpen = { push(Screen.LicenceText(it)) })
                is Screen.LicenceText -> LicenceTextScreen(s.component, onBack = { pop() })
            } }
            androidx.compose.foundation.layout.Box(androidx.compose.ui.Modifier.fillMaxSize()) {
                // Back pops; the screens slide, and the hub stays alive under the others.
                BrowserWorkspaceHost(browser, browserVisible(), onOpen = {
                    browser.select(it)
                    push(Screen.Browser)
                }, onStopPublic = ::stopPublicBrowser) { modifier ->
                    NavHost(stack, modifier = modifier, singlePane = true, desktopWorkspace = true, content = render)
                }
                MessageSpeechPlayback(api, messageSpeech, profiles.scopeId)
                if (!platformCapabilities.nativeCodeNotifications) {
                    OneTimeCodeBanner(api, copyOneTimeCode, onOpen = { id, title -> push(Screen.Channel(id, title)) })
                }
                correctionItemId?.let { OneTimeCodeCorrectionDialog(api, it, onDismiss = { correctionItemId = null }) }
                // LocalSend's explicit share-sheet entry point (localsend.md).
                LocalSendHost(api) { id, title -> push(Screen.Channel(id, title)) }
                // What another app shared: the Share to chooser, or straight to a Direct Share target.
                ShareHost(api)
                AppFloatingMuxAI(api, showFloatingMuxAI, floatingMuxAIState)
            }
        }
    } } }
}

@Composable
fun MostTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = mostColorScheme(isSystemInDarkTheme()), content = content)
}

/** The app's colours, light or [dark]; notifications draw their letter avatars from it too. */
fun mostColorScheme(dark: Boolean) = if (dark) {
    darkColorScheme(primary = Color(0xFF7FC8B6), secondary = Color(0xFF9CCFC2))
} else {
    lightColorScheme(primary = Color(0xFF2E6B5E), secondary = Color(0xFF4A7A70))
}

/** A network's accent colour (NetworkSpecs.kt), grey for a source that is not a network. */
fun networkColor(network: String): Color = networkSpec(network)?.colour ?: Color(0xFF888888)

/** The screen a hub row opens: the person view, a merged group, or the channel view. */
fun threadScreen(
    t: Thread, networks: List<String> = emptyList(), accountIds: List<String> = emptyList(), profileId: String? = null,
): Screen {
    val person = t.personId
    val finderConversation = t.singleFinderConversation()
    return when {
        // An MCP client's activity chat (mcp-server.md "Client activity chats").
        t.kind == McpClientThreadKind -> Screen.McpClient(t.id.removePrefix("mcp:"))
        t.archiveReadOnly -> Screen.Channel(t.conversationId, t.title)
        finderConversation != null && !t.finderUsesPersonChat -> Screen.Channel(finderConversation, t.title)
        t.kind == "person" && person != null -> Screen.Person(person)
        t.groupId != 0L -> Screen.Group(t.groupId, networks, accountIds)
        t.conversationKind == "event" && t.conversationId > 0 -> {
            val preview = t.previewEvent
            val reference = CalendarEventReference.Timeline(t.conversationId, preview?.itemId ?: 0, preview?.start ?: 0)
            Screen.CalendarEventDetails(profileId, reference)
        }
        else -> Screen.Channel(t.conversationId, t.title)
    }
}
