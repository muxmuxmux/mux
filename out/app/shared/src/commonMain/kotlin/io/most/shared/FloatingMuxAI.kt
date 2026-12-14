package io.most.shared

import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FloatingActionButton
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

class FloatingMuxAIState {
    var expanded by mutableStateOf(false)
        private set
    var chatOpen by mutableStateOf(false)
        private set
    var wantsFocus by mutableStateOf(false)
        private set

    fun open() { expanded = true }
    fun collapse() {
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
    var talkStatus by mutableStateOf<String?>(null)
        private set
    internal val talkPending: Boolean get() = talkStartedOutsideMux != null && !showingTalk
    internal val mayUsePageContext: Boolean get() = talkStartedOutsideMux != true

    internal fun prepareTalk(): Boolean {
        if (!expanded || talkStartedOutsideMux != null) return false
        talkStartedOutsideMux = FloatingMuxAIPage.current.value == null
        talkStatus = null
        showChat()
        return true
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
        talkStatus = null
    }
    internal fun takeTalk(): Boolean {
        val requested = talkRequest > 0
        talkRequest = 0
        return requested
    }

    fun requestFocus() { if (expanded) wantsFocus = true }
    internal fun showChat() { if (expanded) chatOpen = true }
}

internal class FloatingMuxAIContent(
    val state: FloatingMuxAIState,
    val profileId: String,
) {
    fun talk() {
        if (!FloatingMuxAIPage.foreground.value || !state.prepareTalk()) return
        state.resumeTalk()
    }

    suspend fun send(api: Api, conversationId: Long, text: String): Item? {
        check(FloatingMuxAIPage.foreground.value && FloatingMuxAIPage.profile.value == profileId && !IncognitoState.on) {
            "The active Mux profile changed. Review the message and try again."
        }
        val page = FloatingMuxAIPage.current.value
        val selection = page?.takeIf { state.mayUsePageContext && it.profileId == profileId }?.reference()
        if (selection != null) {
            api.askMuxAIFromPage(profileId, selection, text)
            return null
        }
        return api.sendMessage(conversationId, text, profileId = profileId)
    }
}

internal val LocalFloatingMuxAI = compositionLocalOf<FloatingMuxAIContent?> { null }

@Composable
internal fun FloatingMuxAI(
    api: Api,
    state: FloatingMuxAIState,
    onClose: () -> Unit,
    handleModifier: Modifier = Modifier,
) {
    if (!state.expanded) {
        FloatingActionButton(onClick = state::open, modifier = handleModifier.semantics {
            contentDescription = "Open Mux AI"
        }) { MuxAssistantAvatar(api, size = 40, badge = false) }
        return
    }
    val openAnalyzerActivity = LocalOpenAnalyzerActivity.current
    val profile by FloatingMuxAIPage.profile.collectAsState()
    val profiles by FloatingMuxAIPage.profileState.collectAsState()
    val focus = LocalFocusManager.current
    val close = {
        focus.clearFocus()
        state.collapse()
        onClose()
    }
    Surface(Modifier.fillMaxSize(), shape = MaterialTheme.shapes.large) {
        val current = profile
        if (IncognitoState.on || current == null) {
            FloatingMuxAIStatus(if (IncognitoState.on) "Mux AI is paused in Incognito." else "Waiting for Mux…", close)
        } else androidx.compose.runtime.key(api, current) {
            var id by remember { mutableStateOf<Long?>(null) }
            var failed by remember { mutableStateOf(false) }
            LaunchedEffect(api) {
                try { id = api.muxAIOpen().takeIf { it > 0 }; failed = id == null }
                catch (e: Exception) { e.rethrowCancellation(); failed = true }
            }
            val conversation = id
            when {
                conversation != null -> CompositionLocalProvider(
                    LocalFloatingMuxAI provides FloatingMuxAIContent(state, current),
                    LocalProfiles provides profiles,
                    LocalOpenAnalyzerActivity provides openAnalyzerActivity?.let { open ->
                        { close(); open() }
                    },
                    LocalCalendarOpenEvent provides { event ->
                        val scopeId = profiles?.scopeId
                        close()
                        AppNavigation.request(NavRequest.CalendarReceipt(event, current, scopeId))
                    },
                    LocalOpenMuxAIToolSource provides { link, destination, sourceProfile ->
                        close()
                        AppNavigation.request(NavRequest.MuxLink(link, destination, current, sourceProfile))
                    },
                ) {
                    ChannelScreen(api, conversation, MuxAIName, onBack = close,
                        onOpenMuxSettings = {
                            close()
                            AppNavigation.request(NavRequest.Settings("mux-ai"))
                        },
                        onOpenMuxLink = { link, destination ->
                            close()
                            AppNavigation.request(NavRequest.MuxLink(link, destination, current))
                        })
                }
                failed -> FloatingMuxAIStatus("Mux AI chat is unavailable.", close)
                else -> Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    CircularProgressIndicator()
                    Button(onClick = close, modifier = Modifier.align(Alignment.CenterEnd).padding(8.dp)) { Text("Close") }
                }
            }
        }
    }
}

@Composable
private fun FloatingMuxAIStatus(message: String, onClose: () -> Unit) {
    androidx.compose.foundation.layout.Row(
        Modifier.fillMaxSize().padding(8.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(message, Modifier.weight(1f))
        Button(onClick = onClose) { Text("Close") }
    }
}

internal fun Modifier.floatingMuxAIInput(state: FloatingMuxAIState?): Modifier =
    if (state == null) this else pointerInput(state) {
        awaitEachGesture {
            awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            state.requestFocus()
        }
    }
