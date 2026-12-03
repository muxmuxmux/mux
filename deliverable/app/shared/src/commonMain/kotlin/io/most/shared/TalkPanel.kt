package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * The talk area (talk-mode.md "The talk area"): the whole composer as one hold-to-talk button,
 * with replies read aloud. [sendVoice] sends a voice note and returns an error or null; text goes
 * through the composer's own Send ([host]), or [sendText] where there is no composer draft.
 */
@Composable
internal fun TalkPanel(
    api: Api,
    conversationId: Long?,
    group: Boolean,
    mux: Boolean,
    recorder: VoiceRecorder,
    host: ComposerVoiceHost?,
    sendability: VoiceSendability,
    maxDurationMs: Long,
    sendVoice: suspend (PickedFile) -> String?,
    sendText: suspend (String) -> String?,
    onExit: () -> Unit,
    onSettings: () -> Unit,
) {
    val st = api.itemTextState
    LaunchedEffect(Unit) { if (st.globalPrefs == null) st.loadGlobal() }
    val settings = TalkSettings.from(st.globalPrefs)
    val current by rememberUpdatedState(settings)
    val scope = rememberCoroutineScope()
    val systemOutput = rememberSpeechOutput()
    // One queue for the system voice and friends' synthetic voices (talk-mode.md "Reading in a cloned voice").
    val output = remember(systemOutput) {
        TalkVoiceRouter(systemOutput, VoiceCloning.engine, scope, identify = { LanguageTools.translation.identify(it) })
    }
    var synthetic by remember { mutableStateOf<String?>(null) }
    var session by remember { mutableStateOf<VoiceSession?>(null) }
    var binding by remember { mutableStateOf<VoiceDraft?>(null) }
    var busy by remember { mutableStateOf(false) }
    var speaking by remember { mutableStateOf(false) }
    var notice by remember { mutableStateOf<String?>(null) }
    var model by remember { mutableStateOf(false) }
    var lastActivity by remember { mutableLongStateOf(nowMillis()) }
    val exit by rememberUpdatedState(onExit)
    val reader = remember(conversationId) {
        conversationId?.let { id ->
            TalkReader(output, id, group, mux, nowMillis(), settings = { current },
                onSpeaking = { speaking = it; lastActivity = nowMillis() },
                onNotice = { notice = it },
                voices = { VoiceCloning.engine.voices() },
                onSynthetic = { synthetic = it })
        }
    }

    // Replies read aloud while Talk mode is on; only what arrives from now on.
    LaunchedEffect(reader) {
        val r = reader ?: return@LaunchedEffect
        api.client.events.collect { r.onEvent(it) }
    }
    DisposableEffect(reader) { onDispose { reader?.stop() ?: output.stop() } }
    // The synthesis model holds a few hundred megabytes; it is loaded again on the next use.
    DisposableEffect(Unit) { onDispose { VoiceCloning.engine.release() } }

    // Leaves after the chosen idle time (talk-mode.md "Entering and leaving").
    LaunchedEffect(settings.idleMinutes) {
        while (true) {
            delay(15_000)
            val idle = current.idleMinutes
            val active = session != null || speaking || busy
            if (active) lastActivity = nowMillis()
            else if (idle > 0 && nowMillis() - lastActivity >= idle * 60_000L) exit()
        }
    }
    KeepScreenOn(settings.keepScreenOn)
    PlatformBackHandler(enabled = true) { exit() }
    OnAppBackground { exit() }
    DisposableEffect(Unit) { onDispose { session?.let { s -> binding?.clear(); s.close() } } }

    val listening = session?.takeIf { it.phase != VoicePhase.Closed }
    listening?.let { s -> binding?.let { b -> if (host != null) BindVoiceDraft(b, s, host) } }
    LaunchedEffect(listening) {
        val s = listening ?: return@LaunchedEffect
        var n = 0
        while (s.phase == VoicePhase.Recording || s.phase == VoicePhase.Starting) {
            s.tick()
            if (++n % 20 == 0) s.transcribeIfDue()
            delay(100)
        }
    }

    fun start() {
        if (busy || session != null) return
        reader?.stop()
        output.stop()
        notice = null
        lastActivity = nowMillis()
        val s = VoiceSession(recorder, sendability, maxDurationMs, st.liveTranscriber, scope)
        binding = host?.let { VoiceDraft(it, s) }
        session = s
        s.start()
        if (s.phase == VoicePhase.Closed) {
            notice = s.error
            session = null
            binding = null
        }
    }

    fun cancel(reason: String?) {
        val s = session ?: return
        binding?.clear()
        s.close()
        session = null
        binding = null
        notice = reason
    }

    // A release (or the second tap) sends; nothing else does (talk-mode.md "What a press sends").
    fun release() {
        val s = session ?: return
        if (s.phase == VoicePhase.Starting) return cancel(null)
        if (current.press == TalkPress.Hold && s.elapsedMs < 500 && recorder.elapsedMs < 500) return cancel("Hold to talk")
        busy = true
        lastActivity = nowMillis()
        scope.launch {
            try {
                val text = s.finish()
                val plan = talkSendPlan(current.sends, sendability, text, s.hasSpeechModel)
                var error: String? = null
                if (plan.voice) {
                    val file = s.recordedFile
                    error = if (file == null) "The recording was too short" else sendVoice(file)
                }
                if (error == null && plan.text) {
                    val b = binding
                    if (host != null && b != null) {
                        b.push(text)
                        withFrameNanos {}
                        withFrameNanos {}
                        host.send?.invoke()
                    } else error = sendText(text)
                } else if (!plan.text) binding?.clear()
                notice = error ?: plan.note
            } finally {
                s.close()
                session = null
                binding = null
                busy = false
                lastActivity = nowMillis()
            }
        }
    }

    fun toggle() { if (session == null) start() else release() }

    HeadsetTalkButton(settings.headset) { toggle() }
    // The gesture detector outlives recompositions; it calls the latest handlers.
    val onDown by rememberUpdatedState<() -> Unit>({ start() })
    val onUp by rememberUpdatedState<() -> Unit>({ release() })
    val onCancel by rememberUpdatedState<() -> Unit>({ cancel("Cancelled") })
    val onTap by rememberUpdatedState<() -> Unit>({ toggle() })

    val colors = MaterialTheme.colorScheme
    val active = listening != null
    Column(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 2.dp)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            IconButton(onClick = { exit() }, modifier = Modifier.size(40.dp)) {
                Icon(Glyphs.Talk, contentDescription = "Leave Talk mode", modifier = Modifier.size(22.dp), tint = colors.primary)
            }
            Text("Talk mode", style = MaterialTheme.typography.labelLarge, modifier = Modifier.weight(1f))
            if (speaking) TextButton(onClick = { reader?.stop() ?: output.stop() }) { Text("Stop speaking") }
            TextButton(onClick = onSettings) { Text("Talk settings") }
        }
        val label = when {
            busy -> "Sending…"
            active && listening?.phase == VoicePhase.Starting -> "Starting…"
            active -> if (settings.press == TalkPress.Hold) "Listening… release to send" else "Listening… tap to send"
            speaking -> synthetic?.let { "Speaking… · Synthetic voice · $it" } ?: "Speaking…"
            settings.press == TalkPress.Hold -> "Hold to talk"
            else -> "Tap to talk"
        }
        Box(
            Modifier.fillMaxWidth().heightIn(min = 140.dp).clip(RoundedCornerShape(28.dp))
                .background(if (active) colors.primaryContainer else colors.surfaceVariant)
                .semantics { role = Role.Button; contentDescription = label }
                .pointerInput(settings.press) {
                    awaitEachGesture {
                        val down = awaitFirstDown()
                        if (settings.press == TalkPress.Hold) {
                            onDown()
                            val up = waitForUpOrCancellation()
                            // Lifting outside the button, or a cancelled gesture, sends nothing.
                            if (up == null || up.position.x !in 0f..size.width.toFloat() || up.position.y !in 0f..size.height.toFloat()) {
                                onCancel()
                            } else onUp()
                        } else {
                            down.consume()
                            if (waitForUpOrCancellation() != null) onTap()
                        }
                    }
                },
            contentAlignment = Alignment.Center,
        ) {
            Column(Modifier.padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                Icon(if (active) Glyphs.Mic else Glyphs.Talk, contentDescription = null, modifier = Modifier.size(36.dp),
                    tint = if (active) colors.onPrimaryContainer else colors.onSurfaceVariant)
                Spacer(Modifier.height(6.dp))
                Text(label, style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center)
                listening?.let { s ->
                    Spacer(Modifier.height(6.dp))
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.Center) {
                        Text(formatVoiceDuration(s.elapsedMs), style = MaterialTheme.typography.labelMedium)
                        Spacer(Modifier.width(8.dp))
                        LevelBars(s.levels, colors.onPrimaryContainer, Modifier.width(160.dp).height(20.dp))
                    }
                    if (s.transcript.isNotBlank()) Text(s.transcript, maxLines = 3, overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center, modifier = Modifier.padding(top = 6.dp))
                }
            }
        }
        if (!st.liveTranscriber.ready && settings.sends != TalkSends.Voice) Row(verticalAlignment = Alignment.CenterVertically) {
            Text("Sending text needs a speech model.", Modifier.weight(1f).padding(start = 4.dp),
                style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
            TextButton(onClick = { model = true }) { Text("Get a speech model") }
        }
        notice?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant, modifier = Modifier.padding(start = 4.dp, top = 2.dp)) }
    }
    if (model) SpeechModelDialog(st, onDismiss = { model = false }, onInstalled = { model = false })
}
