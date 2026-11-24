package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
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
 * The Translation section of a contact or group profile (views.md "Per-conversation translation
 * settings"). It edits the same per-conversation preferences as the composer's translate mode and
 * the bubble menu. For a contact, [conversationIds] are all of the person's 1:1s; the first one's
 * settings are shown and changes go to all of them.
 */
@Composable
fun TranslationSettingsSection(api: Api, conversationIds: List<Long>) {
    if (!LanguageTools.translation.available || conversationIds.isEmpty()) return
    val st = api.itemTextState
    LaunchedEffect(conversationIds) { st.loadGlobal(); conversationIds.forEach { st.loadConversation(it) } }
    val prefs = st.conversationPrefs[conversationIds.first()] ?: emptyMap()
    fun set(key: String, value: String) = conversationIds.forEach { st.setConversation(it, key, value) }
    val targets = availableTargets()

    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
        HorizontalDivider()
        Text("Translation", style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 8.dp))

        Text("Incoming", style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(top = 8.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("From ")
            Choice(prefs[TranslatePrefs.INCOMING_FROM]?.let { languageName(it) } ?: "Detect",
                listOf<String?>(null) + availableSources().sortedBy { languageName(it) }, { it?.let { l -> languageName(l) } ?: "Detect" }) {
                set(TranslatePrefs.INCOMING_FROM, it ?: "")
            }
            Text(" to ")
            Choice(languageName(prefs[TranslatePrefs.INCOMING_TO] ?: st.translationTarget()), targets.sortedBy { languageName(it) }, { languageName(it) }) {
                set(TranslatePrefs.INCOMING_TO, it)
            }
        }
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text("Always translate incoming", Modifier.weight(1f))
            Switch(checked = prefs[TranslatePrefs.INCOMING] == "1", onCheckedChange = { set(TranslatePrefs.INCOMING, if (it) "1" else "") })
        }

        Text("Outgoing", style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(top = 8.dp))
        val sendTo = prefs[TranslatePrefs.SEND] ?: prefs[TranslatePrefs.SEND_LAST]
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("From ")
            Choice(prefs[TranslatePrefs.SEND_FROM]?.let { languageName(it) } ?: "Detect",
                listOf<String?>(null) + targets.sortedBy { languageName(it) }, { it?.let { l -> languageName(l) } ?: "Detect" }) {
                set(TranslatePrefs.SEND_FROM, it ?: "")
            }
            Text(" to ")
            Choice(sendTo?.let { languageName(it) } ?: "Choose", targets.sortedBy { languageName(it) }, { languageName(it) }) {
                set(TranslatePrefs.SEND_LAST, it)
                if (prefs[TranslatePrefs.SEND] != null) set(TranslatePrefs.SEND, it)
            }
        }
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text("Always translate when sending", Modifier.weight(1f))
            Switch(checked = prefs[TranslatePrefs.SEND] != null, enabled = sendTo != null,
                onCheckedChange = { on -> set(TranslatePrefs.SEND, if (on) sendTo ?: "" else "") })
        }
    }
}

@Composable
private fun <T> Choice(label: String, options: List<T>, name: (T) -> String, onPick: (T) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        Text(label, color = MaterialTheme.colorScheme.primary, modifier = Modifier.clickable { open = true }.padding(vertical = 8.dp))
        DropdownMenu(expanded = open, onDismissRequest = { open = false }, modifier = Modifier.heightIn(max = 360.dp)) {
            for (o in options) DropdownMenuItem(leadingIcon = menuIcon(Glyphs.Translate), text = { Text(name(o)) }, onClick = { open = false; onPick(o) })
        }
    }
}
