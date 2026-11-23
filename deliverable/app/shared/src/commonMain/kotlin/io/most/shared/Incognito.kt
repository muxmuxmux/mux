package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.coroutines.launch

/** The global Incognito setting as the UI last saw it (chat-networks.md "Incognito"). */
object IncognitoState {
    var on by mutableStateOf(false)
}

/** Keeps [IncognitoState] in step with the core: loads it once and follows settings events. */
@Composable
fun IncognitoSync(api: Api) {
    LaunchedEffect(api) {
        try { IncognitoState.on = api.incognito() } catch (_: Exception) {}
        api.client.events.collect { evt ->
            if (evt.type() == "settings.changed") {
                val on = ((evt["settings"] as? JsonObject)?.get("incognito") as? JsonPrimitive)?.content == "true"
                IncognitoState.on = on
            }
        }
    }
}

/** The hub overflow menu's Incognito toggle (views.md "Top bar"). */
@Composable
fun IncognitoMenuItem(api: Api, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    DropdownMenuItem(
        text = {
            Column {
                Text("Incognito")
                Text("No read receipts or typing. WhatsApp still marks read when you send.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        trailingIcon = { if (IncognitoState.on) Text("✓") },
        onClick = {
            onDone()
            val want = !IncognitoState.on
            scope.launch { try { IncognitoState.on = api.setIncognito(want) } catch (_: Exception) {} }
        },
    )
}

/** The small "Incognito" label in the hub's top bar while Incognito is on. */
@Composable
fun IncognitoBadge(api: Api) {
    IncognitoSync(api)
    if (!IncognitoState.on) return
    Text("Incognito", style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSecondaryContainer,
        modifier = Modifier.padding(horizontal = 4.dp).clip(RoundedCornerShape(8.dp))
            .background(MaterialTheme.colorScheme.secondaryContainer).padding(horizontal = 6.dp, vertical = 2.dp))
}

/** The line above a chat's composer while Incognito is on (views.md "Message bubbles"). */
@Composable
fun IncognitoChatNote(api: Api) {
    IncognitoSync(api)
    if (!IncognitoState.on) return
    Text("Incognito: no read receipts or typing", style = MaterialTheme.typography.labelSmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 2.dp))
}
