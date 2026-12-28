package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonPrimitive

/** Floating Mux AI in the Android assistant layer. This host has its own foreground and may inherit the Mux chat at invocation. */
@Composable
fun SystemFloatingMuxAI(
    client: CoreClient,
    coreReady: Boolean,
    startupError: String?,
    request: SystemVoiceRequest,
    foreground: StateFlow<Boolean>,
    requestMicrophone: suspend () -> Boolean,
    onDismiss: () -> Unit,
    onNavigate: (NavRequest) -> Unit,
) {
    val api = remember(client) { Api(client) }
    val scope = rememberCoroutineScope()
    val profiles = remember(api) { ProfileState(api, scope) }
    val activeProfile = remember(api) { MutableStateFlow<String?>(null) }
    var incognito by remember(api) { mutableStateOf(true) }
    var loadError by remember(api) { mutableStateOf<String?>(null) }
    var manualTalk by remember { mutableIntStateOf(0) }
    val host = remember(api, foreground, request) {
        FloatingMuxAIHost(
            foreground, activeProfile, MutableStateFlow(profiles), MutableStateFlow(request.sourcePage), { incognito },
            requestTalkPermission = { manualTalk++ },
            revalidate = { profile -> api.voiceContextStillAllows(profile) && request.stillAllowsPage(profile) },
        )
    }
    val state = remember(api, request) { FloatingMuxAIState().apply { open() } }
    val visible by foreground.collectAsState()
    val selected by activeProfile.collectAsState()
    val accounts = if (coreReady) rememberAccounts(api) else emptyList()

    LaunchedEffect(visible) { if (!visible) state.stopTalk() }

    LaunchedEffect(api, coreReady) {
        if (!coreReady) return@LaunchedEffect
        try {
            coroutineScope {
                val changes = Channel<Unit>(Channel.CONFLATED)
                val watcher = launch(start = CoroutineStart.UNDISPATCHED) {
                    api.client.events.collect { event ->
                        if ((event.type() == "settings.changed" || event.type() == "profiles.changed") ||
                            (event.type() == "prefs.changed" && event["key"] == JsonPrimitive(ActiveProfilePref))) {
                            changes.trySend(Unit)
                        }
                    }
                }
                profiles.load()
                val profile = profiles.active
                if (api.systemVoiceProfile() != profile) {
                    loadError = "Mux couldn’t verify the active profile. Close the assistant and try again."
                    watcher.cancel()
                    return@coroutineScope
                }
                incognito = api.privacy().incognito
                activeProfile.value = profile
                for (change in changes) {
                    if (api.systemVoiceProfile() != profile) {
                        activeProfile.value = null
                        onDismiss()
                        break
                    }
                    profiles.load()
                    if (profiles.active != profile) {
                        activeProfile.value = null
                        onDismiss()
                        break
                    }
                    incognito = api.privacy().incognito
                }
                watcher.cancel()
            }
        } catch (error: Exception) {
            error.rethrowCancellation()
            activeProfile.value = null
            loadError = "Mux couldn’t open the active profile. Close the assistant and try again."
        }
    }

    // One automatic capture belongs to the initial system invocation. A permission activity can
    // pause this window. Do not mount Talk until the system has returned focus to the overlay.
    LaunchedEffect(api, selected, request) {
        val profile = selected ?: return@LaunchedEffect
        if (incognito || !request.isFresh) return@LaunchedEffect
        val microphone = try {
            withTimeoutOrNull(request.remainingMs) {
                foreground.first { it }
                if (incognito || selected != profile || !request.isFresh) return@withTimeoutOrNull null
                api.itemTextState.prepareTalkAudio()
                if (api.muxAIProviders().current?.ready != true || !api.voiceContextStillAllows(profile)) return@withTimeoutOrNull null
                val granted = requestMicrophone()
                foreground.first { it }
                granted.takeIf { api.voiceContextStillAllows(profile) }
            }
        } catch (error: Exception) {
            error.rethrowCancellation()
            null
        }
        if (selected != profile || incognito || !foreground.value || !request.isFresh || !request.stillAllowsPage(profile)) return@LaunchedEffect
        if (microphone == true) state.openSystemTalk(profile, request)
        else if (microphone == false) state.finishTalkWithError("mux needs the microphone to record")
    }

    LaunchedEffect(api, selected, manualTalk) {
        if (manualTalk == 0) return@LaunchedEffect
        val profile = selected ?: return@LaunchedEffect
        if (!foreground.value || incognito) return@LaunchedEffect
        try {
            api.itemTextState.prepareTalkAudio()
            if (!api.voiceContextStillAllows(profile)) return@LaunchedEffect
            val granted = requestMicrophone()
            foreground.first { it }
            if (selected != profile || incognito || !api.voiceContextStillAllows(profile) || !request.stillAllowsPage(profile)) return@LaunchedEffect
            if (!granted) state.finishTalkWithError("mux needs the microphone to record")
            else if (state.prepareTalk(contextFree = request.sourcePage == null)) state.resumeTalk()
        } catch (error: Exception) {
            error.rethrowCancellation()
            state.finishTalkWithError("Tap Talk to start listening again.")
        }
    }

    MostTheme {
        Box(Modifier.fillMaxSize()) {
            Box(Modifier.matchParentSize().background(Color.Black.copy(alpha = .16f))
                .clickable(remember { MutableInteractionSource() }, indication = null, onClick = onDismiss)
                .semantics { contentDescription = "Dismiss Mux AI" })
            Column(Modifier.align(Alignment.BottomCenter).safeDrawingPadding().imePadding().padding(12.dp)
                .widthIn(max = 520.dp).fillMaxWidth()) {
                FloatingMuxAIButton(expanded = true, action = onDismiss, modifier = Modifier.align(Alignment.End))
                Spacer(Modifier.height(8.dp))
                Box(Modifier.fillMaxWidth().heightIn(max = 580.dp).fillMaxHeight(.72f)) {
                    val message = startupError ?: loadError
                    if (!visible || message != null || selected == null) {
                        Surface(Modifier.fillMaxSize(), shape = MaterialTheme.shapes.extraLarge) {
                            if (message == null) FloatingMuxAIStatus("Opening Mux AI…")
                            else Column(Modifier.padding(16.dp)) {
                                Text(message)
                                if (startupError != null) TextButton(onClick = {
                                    onNavigate(NavRequest.Settings("mux-ai"))
                                }) { Text("Open Mux") }
                            }
                        }
                    } else {
                        CompositionLocalProvider(
                            LocalAccounts provides accounts,
                            LocalOpenTalkSettings provides { onNavigate(NavRequest.Settings("talk")) },
                        ) {
                            FloatingMuxAI(api, state, onClose = onDismiss, host = host, onNavigate = onNavigate)
                        }
                    }
                }
            }
        }
    }
}

private suspend fun Api.systemVoiceProfile(): String =
    prefs()[ActiveProfilePref].orEmpty().ifBlank { GlobalProfileId }

private suspend fun Api.voiceContextStillAllows(profile: String): Boolean =
    systemVoiceProfile() == profile && !privacy().incognito
