package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

/**
 * A chat bubble's text (views.md "Voice notes and translation"): the item's text, and for a voice
 * note its Transcribe action or transcript. A long-press opens the bubble's language menu. Bubble
 * renderers call this in place of a plain Text(item.summary).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun MessageText(api: Api, item: Item) {
    val st = api.itemTextState
    val voice = isVoiceNote(item)
    LaunchedEffect(item.id) {
        st.loadGlobal()
        st.load(item.id)
    }
    var menu by remember { mutableStateOf(false) }
    var askModel by remember { mutableStateOf<String?>(null) }
    fun transcribe(lang: String) {
        if (st.activeModel == null) askModel = lang else st.transcribe(item, lang)
    }
    val speech = LanguageTools.speech.available

    Box {
        Column(Modifier.combinedClickable(onClick = {}, onLongClick = { if (voice && speech) menu = true })) {
            Text(item.summary)
            if (voice && speech) {
                if (st.texts.containsKey(item.id)) LaunchedEffect(item.id, st.globalPrefs, st.installedModels) { st.autoTranscribe(item) }
                VoiceTranscript(st, item, onTranscribe = { transcribe("auto") })
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            Text("Transcribe again as", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp))
            for (lang in transcriptionLanguages) {
                DropdownMenuItem(text = { Text(languageName(lang)) }, onClick = { menu = false; transcribe(lang) })
            }
        }
    }
    askModel?.let { lang ->
        SpeechModelDialog(st, onDismiss = { askModel = null }, onInstalled = { askModel = null; st.transcribe(item, lang) })
    }
}

@Composable
private fun VoiceTranscript(st: ItemTextState, item: Item, onTranscribe: () -> Unit) {
    val t = st.text(item.id, "transcript")
    val busy = st.busy[item.id]
    val error = st.errors[item.id]
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    when {
        busy != null -> Row(Modifier.padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp)
            Spacer(Modifier.width(6.dp))
            Text(busy, style = MaterialTheme.typography.labelSmall, color = muted)
        }
        t != null -> Column(Modifier.padding(top = 4.dp)) {
            Text(t.text)
            Text("Transcript · ${languageName(t.lang)}", style = MaterialTheme.typography.labelSmall, color = muted)
        }
        error != null -> Row(verticalAlignment = Alignment.CenterVertically) {
            Text(error, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.error, modifier = Modifier.weight(1f, fill = false))
            TextButton(onClick = onTranscribe) { Text("Retry") }
        }
        else -> Text("Transcribe", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary,
            modifier = Modifier.clickable(onClick = onTranscribe).padding(top = 6.dp, bottom = 2.dp))
    }
}

/**
 * Asks before downloading a speech model, with each model's size (views.md "Speech model"). Nothing
 * is downloaded until the user taps Download.
 */
@Composable
fun SpeechModelDialog(st: ItemTextState, onDismiss: () -> Unit, onInstalled: () -> Unit) {
    var choice by remember { mutableStateOf(SpeechModels.Base) }
    val dl = st.download
    val running = dl != null && dl.error == null
    AlertDialog(
        onDismissRequest = { if (!running) onDismiss() },
        title = { Text("Download a speech model") },
        text = {
            Column {
                Text("Voice notes are transcribed on this phone. The speech model is downloaded once from Hugging Face; " +
                    "your voice notes never leave the device.", style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.size(8.dp))
                for (m in SpeechModels.all) {
                    Row(Modifier.fillMaxWidth().clickable(enabled = !running) { choice = m }, verticalAlignment = Alignment.CenterVertically) {
                        RadioButton(selected = choice == m, onClick = { choice = m }, enabled = !running)
                        Column {
                            Text("${m.label} · ${formatSize(m.sizeBytes)}")
                            Text(m.note, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                }
                if (dl != null) DownloadProgress(dl)
            }
        },
        confirmButton = {
            TextButton(enabled = !running, onClick = { st.startDownload(choice, then = onInstalled) }) {
                Text(if (dl?.error != null) "Retry" else "Download ${formatSize(choice.sizeBytes)}")
            }
        },
        dismissButton = {
            TextButton(onClick = { if (running) st.cancelDownload(); onDismiss() }) { Text("Cancel") }
        },
    )
}

@Composable
fun DownloadProgress(dl: ModelDownload) {
    Column(Modifier.padding(top = 8.dp)) {
        if (dl.error != null) {
            Text(dl.error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        } else {
            LinearProgressIndicator(progress = { (dl.received.toFloat() / dl.model.sizeBytes).coerceIn(0f, 1f) }, modifier = Modifier.fillMaxWidth())
            Text("${formatSize(dl.received)} of ${formatSize(dl.model.sizeBytes)}", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}
