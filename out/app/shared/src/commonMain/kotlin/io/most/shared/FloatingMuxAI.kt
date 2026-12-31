package io.most.shared

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.StateFlow
import kotlin.time.Duration.Companion.seconds
import kotlin.time.TimeMark
import kotlin.time.TimeSource

/** Voice activation applies only to the interaction that is currently opening. */
class SystemVoiceRequest(
    invokedAt: TimeMark = TimeSource.Monotonic.markNow(),
    internal val sourcePage: MuxPageContext? = null,
) {
    private val expires = invokedAt + 15.seconds
    val isFresh: Boolean get() = !expires.hasPassedNow()
    internal val remainingMs: Long get() = (-expires.elapsedNow()).inWholeMilliseconds.coerceAtLeast(0)

    internal fun stillAllowsPage(profile: String): Boolean = sourcePage?.let {
        it.profileId == profile && FloatingMuxAIPage.stillShowsSystemAssistantPage(it)
    } ?: true

    companion object {
        /** Called by the system assistant only while Android designates Mux the top activity. */
        fun fromVisibleMuxChat(): SystemVoiceRequest =
            SystemVoiceRequest(sourcePage = FloatingMuxAIPage.currentChatForSystemAssistant())
    }
}

internal class FloatingMuxAIHost(
    val foreground: StateFlow<Boolean>,
    val profile: StateFlow<String?>,
    val profiles: StateFlow<ProfileState?>,
    val page: StateFlow<MuxPageContext?>,
    val incognito: () -> Boolean,
    val requestTalkPermission: (() -> Unit)? = null,
    val revalidate: (suspend (String) -> Boolean)? = null,
    val allowVisibleChatExcerpts: Boolean = false,
)

private val InAppFloatingMuxAIHost = FloatingMuxAIHost(
    FloatingMuxAIPage.foreground, FloatingMuxAIPage.profile, FloatingMuxAIPage.profileState,
    FloatingMuxAIPage.current, { IncognitoState.on },
    allowVisibleChatExcerpts = true,
)

class FloatingMuxAIState {
    var expanded by mutableStateOf(false)
        private set
    var chatOpen by mutableStateOf(false)
        private set
    var wantsFocus by mutableStateOf(false)
        private set

    internal var navigationConversation by mutableStateOf<Long?>(null)
        private set

    internal fun openFromNavigation(conversationId: Long) {
        navigationConversation = conversationId
        open()
    }

    fun open() {
        expanded = true
        chatOpen = true
    }
    fun collapse() {
        navigationConversation = null
        wantsFocus = false
        stopTalk()
        chatOpen = false
        expanded = false
    }

    var showingTalk by mutableStateOf(false)
        private set
    internal var talkRequest by mutableStateOf(0)
        private set
    private var talkStartedOutsideMux by mutableStateOf<Boolean?>(null)
    private var systemVoice: Pair<String, SystemVoiceRequest>? = null
    var talkStatus by mutableStateOf<String?>(null)
        private set
    internal val talkPending: Boolean get() = talkStartedOutsideMux != null && !showingTalk
    internal val mayUsePageContext: Boolean get() = talkStartedOutsideMux != true

    internal fun openSystemTalk(profileId: String, request: SystemVoiceRequest) {
        if (!request.isFresh) return
        open()
        if (!prepareTalk(contextFree = request.sourcePage == null)) return
        systemVoice = profileId to request
        resumeTalk()
    }

    internal fun prepareTalk(contextFree: Boolean = FloatingMuxAIPage.current.value == null): Boolean {
        if (!expanded || talkStartedOutsideMux != null) return false
        talkStartedOutsideMux = contextFree
        talkStatus = null
        showChat()
        return true
    }

    internal fun finishTalkWithError(message: String) {
        stopTalk()
        talkStatus = message
    }

    fun resumeTalk() {
        if (!expanded || !talkPending) return
        showingTalk = true
        talkRequest = 1
    }

    fun cancelTalkHandoff() {
        if (talkPending) talkStartedOutsideMux = null
    }

    fun reportTalkUnavailable(message: String) {
        if (!talkPending) return
        cancelTalkHandoff()
        talkStatus = message
    }

    internal fun stopTalk() {
        talkRequest = 0
        showingTalk = false
        talkStartedOutsideMux = null
        systemVoice = null
        talkStatus = null
    }
    internal fun takeTalk(profileId: String? = null): Boolean {
        if (talkRequest == 0) return false
        talkRequest = 0
        val bound = systemVoice
        systemVoice = null
        if (bound != null && (bound.first != profileId || !bound.second.isFresh)) {
            finishTalkWithError("Tap Talk to start listening.")
            return false
        }
        return true
    }

    fun requestFocus() { if (expanded) wantsFocus = true }
    internal fun showChat() { if (expanded) chatOpen = true }
}

internal class FloatingMuxAIContent(
    val state: FloatingMuxAIState,
    val profileId: String,
    private val host: FloatingMuxAIHost = InAppFloatingMuxAIHost,
) {
    fun activeTalkProfile(): String? = profileId.takeIf {
        host.foreground.value && host.profile.value == it && !host.incognito()
    }

    fun talk() {
        if (activeTalkProfile() == null) return
        val requestPermission = host.requestTalkPermission
        if (requestPermission != null) requestPermission()
        else if (state.prepareTalk(contextFree = host.page.value == null)) state.resumeTalk()
    }

    suspend fun send(api: Api, conversationId: Long, text: String): Item? {
        check(activeTalkProfile() != null && host.revalidate?.invoke(profileId) != false && activeTalkProfile() != null) {
            "The active Mux conversation or profile changed. Review the message and try again."
        }
        val page = host.page.value?.takeIf { state.mayUsePageContext && it.profileId == profileId }
        if (page != null) {
            val capture = page.mapCapture
            val reference = if (host.allowVisibleChatExcerpts) page.submittedReference() else page.reference()
            if (capture == null) {
                api.askMuxAIFromPage(profileId, reference, text)
            } else {
                val map = capture.snapshot() ?: error("The map view isn't ready. Wait for the map and try again.")
                check(host.foreground.value && host.page.value === page &&
                    host.profile.value == profileId && !host.incognito()) {
                    "The map changed while capturing it. Check the visible map and try again."
                }
                val selection = reference.takeIf { it.page == MuxAIPage.Map } ?: MuxAIPageContext(MuxAIPage.Map)
                api.askMuxAIFromPage(profileId, selection.copy(viewport = map.viewport), text, image = map)
            }
            return null
        }
        return api.sendMessage(conversationId, text, profileId = profileId)
    }
}

internal val LocalFloatingMuxAI = compositionLocalOf<FloatingMuxAIContent?> { null }

@Composable
internal fun FloatingMuxAIButton(expanded: Boolean, action: () -> Unit, modifier: Modifier = Modifier) {
    FloatingActionButton(
        onClick = action,
        modifier = modifier.semantics { contentDescription = if (expanded) "Close Mux AI" else "Open Mux AI" },
        shape = CircleShape,
        containerColor = MaterialTheme.colorScheme.primaryContainer,
        contentColor = MaterialTheme.colorScheme.onPrimaryContainer,
    ) {
        Icon(if (expanded) Glyphs.Close else MuxNetworkMark, contentDescription = null, modifier = Modifier.size(24.dp))
    }
}

@Composable
internal fun FloatingMuxAI(
    api: Api,
    state: FloatingMuxAIState,
    onClose: () -> Unit,
    host: FloatingMuxAIHost = InAppFloatingMuxAIHost,
    onNavigate: (NavRequest) -> Unit = AppNavigation::request,
) {
    val profile by host.profile.collectAsState()
    val page by host.page.collectAsState()
    val profiles by host.profiles.collectAsState()
    val focus = LocalFocusManager.current
    val close = {
        focus.clearFocus()
        state.collapse()
        onClose()
    }
    Surface(
        Modifier.fillMaxSize(), shape = MaterialTheme.shapes.extraLarge,
        color = MaterialTheme.colorScheme.surface, shadowElevation = 12.dp,
        border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
    ) {
        val current = profile
        if (host.incognito() || current == null) {
            FloatingMuxAIStatus(if (host.incognito()) "Mux AI is paused in Incognito." else "Waiting for Mux…")
        } else androidx.compose.runtime.key(api, current) {
            var id by remember { mutableStateOf<Long?>(null) }
            var failed by remember { mutableStateOf(false) }
            val carried = state.navigationConversation
            LaunchedEffect(api, carried) {
                if (carried == null) {
                    try { id = api.muxAIOpen().takeIf { it > 0 }; failed = id == null }
                    catch (e: Exception) { e.rethrowCancellation(); failed = true }
                }
            }
            val conversation = carried ?: id
            when {
                conversation != null -> CompositionLocalProvider(
                    LocalFloatingMuxAI provides FloatingMuxAIContent(state, current, host),
                    LocalProfiles provides profiles,
                    LocalCalendarOpenEvent provides { event ->
                        val scopeId = profiles?.scopeId
                        close()
                        onNavigate(NavRequest.CalendarReceipt(event, current, scopeId))
                    },
                    LocalOpenMuxAIToolSource provides { link, destination, sourceProfile ->
                        close()
                        onNavigate(NavRequest.MuxLink(link, destination, current, sourceProfile))
                    },
                ) {
                    Column(Modifier.fillMaxSize()) {
                        if (page?.profileId == current && page?.mapCapture != null && state.mayUsePageContext) {
                            Text("Sending includes the visible map", Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 6.dp),
                                style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Box(Modifier.weight(1f)) {
                            ChannelScreen(
                                api, conversation, MuxAIName, onBack = close,
                                onOpenMuxSettings = {
                                    close()
                                    onNavigate(NavRequest.Settings("mux-ai"))
                                },
                                onOpenMuxLink = { link, destination ->
                                    close()
                                    onNavigate(NavRequest.MuxLink(link, destination, current))
                                },
                            )
                        }
                    }
                }
                failed -> FloatingMuxAIStatus("Mux AI chat is unavailable.")
                else -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator()
                }
            }
        }
    }
}

@Composable
internal fun FloatingMuxAIStatus(message: String) {
    Box(Modifier.fillMaxSize().padding(16.dp), contentAlignment = Alignment.Center) {
        Text(message)
    }
}

internal fun Modifier.floatingMuxAIInput(state: FloatingMuxAIState?): Modifier =
    if (state == null) this else pointerInput(state) {
        awaitEachGesture {
            awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            state.requestFocus()
        }
    }
