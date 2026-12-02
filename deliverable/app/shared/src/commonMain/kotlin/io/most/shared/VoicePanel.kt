package io.most.shared

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TooltipAnchorPosition
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.rememberTooltipState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive

/**
 * Set by the composer while its voice panel is open, so the composer hides its text field and Send
 * (views.md "Voice"): the panel takes their place.
 */
val LocalComposerVoiceActive = compositionLocalOf<MutableState<Boolean>?> { null }

internal fun formatVoiceDuration(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    return "${s / 60}:${(s % 60).toString().padStart(2, '0')}"
}

/** The composer's inline voice panel: level, time, live transcript, controls and the two sends. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun VoicePanel(
    session: VoiceSession,
    sending: Boolean,
    maxDurationMs: Long,
    onSendVoice: () -> Unit,
    onSendText: () -> Unit,
    onGetModel: () -> Unit,
) {
    LaunchedEffect(session) {
        var n = 0
        while (isActive && session.phase != VoicePhase.Closed) {
            session.tick()
            if (++n % 20 == 0) session.transcribeIfDue()
            delay(100)
        }
    }
    OnAppBackground { session.onBackground() }
    var confirmClear by remember { mutableStateOf(false) }
    val recording = session.phase == VoicePhase.Recording
    val colors = MaterialTheme.colorScheme

    Column(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 2.dp)) {
        Row(Modifier.fillMaxWidth().height(32.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.size(10.dp).clip(CircleShape).background(if (recording) colors.error else colors.outline))
            Spacer(Modifier.width(8.dp))
            Text(formatVoiceDuration(session.elapsedMs), style = MaterialTheme.typography.titleSmall)
            Spacer(Modifier.width(10.dp))
            LevelBars(session.levels, if (recording) colors.primary else colors.outlineVariant, Modifier.weight(1f).height(24.dp))
        }
        if (session.limitReached) {
            Text("Stopped at this chat's limit of ${formatVoiceDuration(maxDurationMs)}.", style = MaterialTheme.typography.labelSmall,
                color = colors.onSurfaceVariant, modifier = Modifier.padding(start = 4.dp))
        }
        Spacer(Modifier.height(4.dp))
        when {
            !session.hasSpeechModel && session.transcript.isBlank() -> Row(verticalAlignment = Alignment.CenterVertically) {
                Text("A transcript needs a speech model.", Modifier.weight(1f).padding(start = 4.dp),
                    style = MaterialTheme.typography.bodySmall, color = colors.onSurfaceVariant)
                TextButton(onClick = onGetModel) { Text("Get a speech model") }
            }
            session.editable -> RoundedField(session.transcript, session::edit, "Transcript", Modifier.fillMaxWidth())
            else -> Text(
                session.transcript.ifBlank { if (session.phase == VoicePhase.Sending) "Finishing transcript…" else "Listening…" },
                Modifier.fillMaxWidth().heightIn(min = 44.dp).clip(RoundedCornerShape(22.dp))
                    .background(colors.surfaceVariant).padding(horizontal = 16.dp, vertical = 11.dp),
                style = MaterialTheme.typography.bodyLarge,
                color = if (session.transcript.isBlank()) colors.onSurfaceVariant else colors.onSurface,
            )
        }
        if (session.transcribing && session.phase != VoicePhase.Recording) {
            Text("Finishing transcript…", style = MaterialTheme.typography.labelSmall, color = colors.onSurfaceVariant,
                modifier = Modifier.padding(start = 4.dp, top = 2.dp))
        }
        session.error?.let {
            Text(it, style = MaterialTheme.typography.bodySmall, color = colors.error, modifier = Modifier.padding(start = 4.dp, top = 2.dp))
        }
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(2.dp)) {
            @Composable
            fun control(icon: ImageVector, label: String, enabled: Boolean = true, onClick: () -> Unit) {
                IconButton(onClick = onClick, enabled = enabled && !sending, modifier = Modifier.size(40.dp)) {
                    Icon(icon, contentDescription = label, modifier = Modifier.size(20.dp), tint = colors.onSurfaceVariant)
                }
            }
            when (session.phase) {
                VoicePhase.Recording -> control(Glyphs.Pause, "Pause") { session.pause() }
                VoicePhase.Paused -> control(Glyphs.Mic, "Resume", enabled = !session.limitReached) { session.resume() }
                else -> {}
            }
            if (session.phase == VoicePhase.Recording || session.phase == VoicePhase.Paused) control(Glyphs.Stop, "Stop") { session.stop() }
            control(Glyphs.Discard, "Clear") { if (session.clearNeedsConfirmation) confirmClear = true else session.clear() }
            Spacer(Modifier.weight(1f))
            FilledTonalButton(onClick = onSendText, enabled = session.canSendText && !sending) { Text("Send text") }
            val voiceReason = (session.sendability as? VoiceSendability.No)?.reason
            if (voiceReason == null) {
                Button(onClick = onSendVoice, enabled = session.canSendVoice && !sending) { Text("Send voice") }
            } else {
                // Disabled with its reason on hover or long-press (views.md "Voice").
                TooltipBox(
                    positionProvider = TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Above),
                    tooltip = { PlainTooltip { Text(voiceReason) } },
                    state = rememberTooltipState(),
                ) {
                    Box(Modifier.semantics { contentDescription = "Send voice: $voiceReason" }) {
                        Button(onClick = {}, enabled = false) { Text("Send voice") }
                    }
                }
            }
        }
    }

    if (confirmClear) AlertDialog(
        onDismissRequest = { confirmClear = false },
        title = { Text("Clear the recording?") },
        text = { Text("The audio and the transcript will be discarded.") },
        confirmButton = { TextButton(onClick = { confirmClear = false; session.clear() }) { Text("Clear") } },
        dismissButton = { TextButton(onClick = { confirmClear = false }) { Text("Keep") } },
    )
}

/** The live level display: the recent levels as bars, the newest on the right. */
@Composable
private fun LevelBars(levels: List<Int>, color: androidx.compose.ui.graphics.Color, modifier: Modifier) {
    Canvas(modifier.semantics { contentDescription = "Input level" }) {
        val n = levels.size.coerceAtLeast(1)
        val slot = size.width / n
        val bar = (slot * 0.6f).coerceAtLeast(1f)
        levels.forEachIndexed { i, l ->
            val h = (size.height * (0.08f + 0.92f * l / 100f)).coerceAtMost(size.height)
            drawRoundRect(color, Offset(i * slot + (slot - bar) / 2, (size.height - h) / 2), Size(bar, h), CornerRadius(bar / 2))
        }
    }
}
