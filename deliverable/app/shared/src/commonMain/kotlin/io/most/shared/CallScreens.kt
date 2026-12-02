package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

// The ringing and in-call screens (phone.md "In-call screen"). One ringing screen serves cellular
// calls and chat networks' calls (apps.md "Android incoming calls"); only what its buttons do
// differs. Pure state in, actions out: the platform owns the calls.

/** A call's phase, from Android's call states. */
enum class CallPhase { Ringing, Dialing, Connecting, Active, Holding, Disconnecting, Ended }

/** The audio routes Android can offer during a call. */
enum class AudioRouteUi(val label: String) { Earpiece("Phone"), Speaker("Speaker"), Wired("Headset"), Bluetooth("Bluetooth") }

/** One call as the screen shows it. */
data class CallUi(
    val id: String,
    val name: String,
    val number: String,
    val phase: CallPhase,
    /** When the call connected, in epoch ms, for its duration; null before. */
    val connectedAt: Long? = null,
    /** The SIM's label, shown only when the phone has several SIMs. */
    val sim: String = "",
    val conference: Boolean = false,
    /** A conference's participants. */
    val children: List<CallUi> = emptyList(),
    val canHold: Boolean = true,
    val canSplit: Boolean = false,
    val canDisconnectChild: Boolean = false,
)

/** Everything the in-call screen shows. */
data class InCallUi(
    /** The call in front: the active, dialing or (alone) ringing call. */
    val primary: CallUi? = null,
    /** A second call: held, or ringing while [primary] is up (call waiting). */
    val secondary: CallUi? = null,
    val muted: Boolean = false,
    val route: AudioRouteUi = AudioRouteUi.Earpiece,
    val routes: List<AudioRouteUi> = emptyList(),
    val canMerge: Boolean = false,
    val canSwap: Boolean = false,
)

/** What the in-call screen's buttons do; the platform acts on the real calls. */
interface InCallActions {
    fun answer(id: String)
    fun decline(id: String)
    fun end(id: String)
    fun hold(id: String, on: Boolean)
    fun mute(on: Boolean)
    fun route(route: AudioRouteUi)
    fun dtmf(key: Char)
    fun addCall()
    fun merge()
    fun swap()
    fun split(childId: String)
    fun holdAndAnswer(waitingId: String)
    fun endAndAnswer(waitingId: String)
    /** Starts or stops live captions for this call (phone.md "Live transcription"). */
    fun transcribe(on: Boolean)
}

/** A second call ringing while the first is up. */
fun callWaiting(ui: InCallUi): CallUi? =
    ui.secondary?.takeIf { it.phase == CallPhase.Ringing && ui.primary != null && ui.primary.phase != CallPhase.Ringing }

/** The ringing screen alone: one ringing call and no other. */
fun onlyRinging(ui: InCallUi): CallUi? =
    ui.primary?.takeIf { it.phase == CallPhase.Ringing && ui.secondary == null }

/** "4:12", or "1:02:03" past an hour. */
fun callElapsed(seconds: Long): String {
    val s = seconds.coerceAtLeast(0)
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = s % 60
    return if (h > 0) "$h:${m.toString().padStart(2, '0')}:${sec.toString().padStart(2, '0')}" else "$m:${sec.toString().padStart(2, '0')}"
}

/** The status line under the caller: "Calling…", "On hold", "4:12". */
fun callStatus(call: CallUi, nowMs: Long): String = when (call.phase) {
    CallPhase.Ringing -> "Incoming call"
    CallPhase.Dialing, CallPhase.Connecting -> "Calling…"
    CallPhase.Holding -> "On hold"
    CallPhase.Disconnecting, CallPhase.Ended -> "Call ended"
    CallPhase.Active -> call.connectedAt?.let { callElapsed((nowMs - it) / 1000) } ?: "Connected"
}

/** The caller's line: the name, or the number, or "Unknown caller". */
fun callTitle(call: CallUi): String = call.name.ifBlank { call.number }.ifBlank { "Unknown caller" }

/**
 * The ringing screen, shared by cellular and chat-network calls. [answerLabel] and [declineLabel]
 * name what the buttons do there ("Answer"/"Decline", or "Open chat"/"Dismiss").
 */
@Composable
fun RingingScreen(
    title: String,
    subtitle: String,
    network: String,
    note: String? = null,
    answerLabel: String = "Answer",
    declineLabel: String = "Decline",
    onAnswer: () -> Unit,
    onDecline: () -> Unit,
    avatarUri: String = "",
) {
    Surface(Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxSize().padding(32.dp),
            verticalArrangement = Arrangement.SpaceBetween,
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(top = 48.dp)) {
                Avatar(title, network, avatarUri = avatarUri, size = 112)
                Spacer(Modifier.height(20.dp))
                Text(title, style = MaterialTheme.typography.headlineMedium, textAlign = TextAlign.Center)
                Text(subtitle, style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center)
                if (note != null) {
                    Spacer(Modifier.height(16.dp))
                    Text(note, style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center)
                }
            }
            Row(Modifier.fillMaxWidth().padding(bottom = 32.dp), horizontalArrangement = Arrangement.SpaceEvenly) {
                RoundAction(declineLabel, Color(0xFFD93025), onDecline)
                RoundAction(answerLabel, Color(0xFF34A853), onAnswer)
            }
        }
    }
}

@Composable
private fun RoundAction(label: String, colour: Color, onClick: () -> Unit) {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Button(onClick = onClick, shape = CircleShape, colors = ButtonDefaults.buttonColors(containerColor = colour),
            modifier = Modifier.size(72.dp)) {
            Icon(Glyphs.Phone, contentDescription = label, tint = Color.White)
        }
        Spacer(Modifier.height(8.dp))
        Text(label, style = MaterialTheme.typography.labelLarge)
    }
}

/** The in-call screen for cellular calls. */
@Composable
fun InCallScreen(ui: InCallUi, actions: InCallActions, nowMs: () -> Long, transcript: LiveTranscriptUi = LiveTranscriptUi()) {
    val primary = ui.primary ?: return
    onlyRinging(ui)?.let { ringing ->
        RingingScreen(
            title = callTitle(ringing),
            subtitle = listOf(if (ringing.name.isNotBlank()) ringing.number else "", ringing.sim).filter { it.isNotBlank() }
                .joinToString(" · ").ifBlank { "Incoming call" },
            network = PhoneNetwork,
            onAnswer = { actions.answer(ringing.id) },
            onDecline = { actions.decline(ringing.id) },
        )
        return
    }
    var keypad by remember { mutableStateOf(false) }
    var tones by remember { mutableStateOf("") }
    var now by remember { mutableLongStateOf(nowMs()) }
    LaunchedEffect(Unit) { while (true) { now = nowMs(); delay(1000) } }
    Surface(Modifier.fillMaxSize()) {
        Column(
            Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(24.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            ui.secondary?.takeIf { it.phase != CallPhase.Ringing }?.let { other ->
                Text("${callTitle(other)} · ${callStatus(other, now)}", style = MaterialTheme.typography.bodyMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(Modifier.height(8.dp))
            }
            Avatar(callTitle(primary), PhoneNetwork, size = 96)
            Spacer(Modifier.height(12.dp))
            Text(if (primary.conference) "Conference call" else callTitle(primary), style = MaterialTheme.typography.headlineSmall,
                textAlign = TextAlign.Center)
            if (primary.name.isNotBlank() && !primary.conference) Text(primary.number, style = MaterialTheme.typography.bodyLarge)
            Text(listOf(callStatus(primary, now), primary.sim).filter { it.isNotBlank() }.joinToString(" · "),
                style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (primary.conference) {
                Spacer(Modifier.height(8.dp))
                for (child in primary.children) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                        Text(callTitle(child), modifier = Modifier.weight(1f))
                        if (child.canSplit) TextButton(onClick = { actions.split(child.id) }) { Text("Split") }
                        if (child.canDisconnectChild) TextButton(onClick = { actions.end(child.id) }) { Text("End") }
                    }
                }
            }
            callWaiting(ui)?.let { waiting ->
                Spacer(Modifier.height(16.dp))
                Surface(color = MaterialTheme.colorScheme.secondaryContainer, shape = MaterialTheme.shapes.medium) {
                    Column(Modifier.padding(12.dp).fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally) {
                        Text("${callTitle(waiting)} is calling", style = MaterialTheme.typography.titleMedium)
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            TextButton(onClick = { actions.holdAndAnswer(waiting.id) }) { Text("Hold and answer") }
                            TextButton(onClick = { actions.endAndAnswer(waiting.id) }) { Text("End and answer") }
                            TextButton(onClick = { actions.decline(waiting.id) }) { Text("Decline") }
                        }
                    }
                }
            }
            Spacer(Modifier.height(24.dp))
            if (keypad) {
                Text(tones.ifEmpty { " " }, style = MaterialTheme.typography.headlineSmall)
                DialPadKeys(onKey = { k -> if (k != '+') { tones += k; actions.dtmf(k) } }, keySize = 64)
                TextButton(onClick = { keypad = false }) { Text("Hide keypad") }
            } else {
                val holding = primary.phase == CallPhase.Holding
                val controls = buildList {
                    add(Triple(if (ui.muted) "Unmute" else "Mute", true) { actions.mute(!ui.muted) })
                    add(Triple("Keypad", true) { keypad = true })
                    if (primary.canHold) add(Triple(if (holding) "Resume" else "Hold", true) { actions.hold(primary.id, !holding) })
                    add(Triple("Add call", ui.secondary == null) { actions.addCall() })
                    if (ui.canMerge) add(Triple("Merge", true) { actions.merge() })
                    if (ui.canSwap) add(Triple("Swap", true) { actions.swap() })
                    add(Triple(if (transcript.on) "Stop" else "Transcribe", transcript.available || transcript.on) {
                        actions.transcribe(!transcript.on)
                    })
                }
                for (row in controls.chunked(3)) {
                    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), horizontalArrangement = Arrangement.SpaceEvenly) {
                        for ((label, enabled, onClick) in row) FilledTonalButton(onClick = onClick, enabled = enabled) { Text(label) }
                    }
                }
                if (ui.routes.size > 1) {
                    Text("Audio", style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 12.dp))
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                        for (r in ui.routes) {
                            if (r == ui.route) Button(onClick = {}) { Text(r.label) }
                            else OutlinedButton(onClick = { actions.route(r) }) { Text(r.label) }
                        }
                    }
                }
            }
            if (transcript.on || transcript.error != null || !transcript.available) {
                Spacer(Modifier.height(12.dp))
                Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh, shape = MaterialTheme.shapes.medium) {
                    Column(Modifier.fillMaxWidth().padding(12.dp)) {
                        when {
                            transcript.error != null -> Text(transcript.error, color = MaterialTheme.colorScheme.error,
                                style = MaterialTheme.typography.bodySmall)
                            !transcript.available && !transcript.on -> Text(LiveTranscriptNoModel, style = MaterialTheme.typography.bodySmall)
                            else -> {
                                Text(LiveTranscriptMicNote, style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                                for (line in transcript.lines.takeLast(6)) Text(line, style = MaterialTheme.typography.bodyMedium)
                                if (transcript.lines.isEmpty()) Text("Listening…", style = MaterialTheme.typography.bodyMedium)
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(24.dp))
            Box(contentAlignment = Alignment.Center) { RoundAction("End", Color(0xFFD93025)) { actions.end(primary.id) } }
        }
    }
}
