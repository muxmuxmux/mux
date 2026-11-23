package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

/** The Voice and translation screen (views.md "Voice and translation settings"). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun VoiceSettingsScreen(api: Api, onBack: () -> Unit) {
    val st = api.itemTextState
    LaunchedEffect(Unit) { st.loadGlobal() }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Voice and translation") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("Transcription and translation run on this device. Message text and audio are never sent anywhere; " +
                "only the models you choose are downloaded.", style = MaterialTheme.typography.bodyMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant)

            Text("Voice notes", style = MaterialTheme.typography.titleMedium)
            if (!LanguageTools.speech.available) {
                Text("Transcription is not available on this device.")
            } else {
                Text("Speech model", style = MaterialTheme.typography.labelLarge)
                val active = st.activeModel
                for (m in SpeechModels.all) {
                    val installed = m.id in st.installedModels
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        RadioButton(selected = active == m.id, enabled = installed,
                            onClick = { st.setGlobal(PrefKeys.TRANSCRIBE_MODEL, m.id) })
                        Column(Modifier.weight(1f)) {
                            Text("${m.label} · ${formatSize(m.sizeBytes)}")
                            Text(if (installed) "Installed. ${m.note}" else m.note, style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        val dl = st.download
                        when {
                            installed -> TextButton(onClick = { st.deleteModel(m.id) }) { Text("Delete") }
                            dl != null && dl.model == m && dl.error == null -> TextButton(onClick = { st.cancelDownload() }) { Text("Cancel") }
                            else -> TextButton(enabled = dl == null || dl.error != null, onClick = { st.startDownload(m) }) { Text("Download") }
                        }
                    }
                    st.download?.takeIf { it.model == m }?.let { DownloadProgress(it) }
                }
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text("Auto-transcribe voice notes")
                        Text("Transcribe every voice note when it is shown, without a tap. Needs a speech model.",
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Switch(checked = st.globalPrefs?.get(PrefKeys.TRANSCRIBE_AUTO) == "1",
                        onCheckedChange = { st.setGlobal(PrefKeys.TRANSCRIBE_AUTO, if (it) "1" else "") })
                }
            }
            HorizontalDivider()
            TranslationSettings(api)
        }
    }
}

/** The translation part of the settings screen; empty until translation is available. */
@Composable
internal fun TranslationSettings(api: Api) {
}
