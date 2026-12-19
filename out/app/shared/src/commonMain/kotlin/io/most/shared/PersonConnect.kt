package io.most.shared

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.OutlinedIconButton
import androidx.compose.material3.PlainTooltip
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TooltipAnchorPosition
import androidx.compose.material3.TooltipBox
import androidx.compose.material3.TooltipDefaults
import androidx.compose.material3.rememberTooltipState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The profile's Connect row (people.md "Connect and add", views.md "Header").

@Serializable
data class ConnectOption(
    val kind: String = "",
    val network: String = "",
    val displayName: String = "",
    val accountId: String = "",
    val identityId: Long = 0,
    val label: String = "",
    val state: String = "",
    val url: String = "",
    val name: String = "",
    val phones: List<String> = emptyList(),
    val emails: List<String> = emptyList(),
    val confirm: String = "",
)

@Serializable
private data class ConnectOptions(val options: List<ConnectOption> = emptyList())

@Serializable
data class ConnectResult(val conversationId: Long = 0)

suspend fun Api.connectOptions(personId: Long, profileId: String): List<ConnectOption> =
    client.request<ConnectOptions>("person.connect_options", buildJsonObject {
        put("person_id", personId); put("profile_id", profileId)
    }).options

suspend fun Api.connectPerson(personId: Long, profileId: String, o: ConnectOption): ConnectResult =
    client.request("person.connect", buildJsonObject {
        put("person_id", personId); put("profile_id", profileId); put("network", o.network)
        put("account_id", o.accountId); put("identity_id", o.identityId)
    })

/** Opens Android's own new-contact screen filled in; null where there is no phone address book. */
@Composable
expect fun rememberAddToPhoneContacts(): ((name: String, phones: List<String>, emails: List<String>) -> Unit)?

@Composable
internal expect fun rememberOpenNativeContact(): (suspend (key: String) -> Boolean)?

/** The options the row shows: phone contacts only where the platform has an address book. */
fun visibleConnectOptions(options: List<ConnectOption>, hasAddressBook: Boolean): List<ConnectOption> =
    options.filter { it.kind != "phone_contact" || hasAddressBook }

/** The confirmation's title: "Add friend on Discord?". */
fun connectConfirmTitle(o: ConnectOption, name: String): String {
    val who = name.substringBefore(' ').ifBlank { "this person" }
    return when (o.kind) {
        "start_chat" -> "Start a chat with $who on ${o.displayName}?"
        else -> "${o.label} — $who on ${o.displayName}?"
    }
}

internal fun connectActionLabel(option: ConnectOption): String = when {
    option.state.isBlank() -> option.label
    option.kind == "open_app" || option.kind == "open_phone_contact" -> "${option.label} · ${option.state}"
    else -> "${option.displayName} · ${option.state}"
}

/**
 * The row of Connect buttons under the profile's actions. Network adds confirm first; Open in … and
 * Add to phone contacts open at once, since they change nothing by themselves.
 */
@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun ConnectRow(api: Api, personId: Long, personName: String, profileId: String, onError: (String) -> Unit,
    onDone: (String) -> Unit, onOpenConversation: (Long) -> Unit, onOpenSavedContact: suspend () -> Boolean,
) {
    val scope = rememberCoroutineScope()
    var reload by remember { mutableIntStateOf(0) }
    val addContact = rememberAddToPhoneContacts()
    val openContact = rememberOpenNativeContact()
    val openUrl = rememberUrlOpener(onError)
    val options by produceState(emptyList<ConnectOption>(), personId, profileId, reload) {
        value = try { api.connectOptions(personId, profileId) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    var confirming by remember { mutableStateOf<ConnectOption?>(null) }
    var busy by remember { mutableStateOf(false) }
    val shown = visibleConnectOptions(options, addContact != null)
    if (shown.isEmpty()) return
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Glyphs.OpenExternal, contentDescription = null, modifier = Modifier.size(20.dp))
        for (o in shown) {
            val label = connectActionLabel(o)
            TooltipBox(positionProvider = TooltipDefaults.rememberTooltipPositionProvider(TooltipAnchorPosition.Above),
                tooltip = { PlainTooltip { Text(label) } }, state = rememberTooltipState()) {
                OutlinedIconButton(enabled = !busy, modifier = Modifier.semantics { contentDescription = label }, onClick = {
                    when (o.kind) {
                        "open_app" -> if (o.url.isNotBlank()) openUrl(o.url) else onError("An exact ${o.displayName} link is unavailable.")
                        "open_phone_contact" -> scope.launch {
                            val opened = try {
                                val key = if (openContact != null) api.exactNativeContactKey(personId, profileId) else null
                                key != null && openContact?.invoke(key) == true
                            } catch (e: Exception) {
                                e.rethrowCancellation()
                                false
                            }
                            if (!opened) {
                                val showedSaved = try { onOpenSavedContact() } catch (e: Exception) { e.rethrowCancellation(); false }
                                if (!showedSaved) onError("An exact saved contact card is unavailable.")
                            }
                        }
                        "phone_contact" -> addContact?.invoke(o.name, o.phones, o.emails)
                        else -> when {
                            o.state.isBlank() -> confirming = o
                            o.network == "discord" -> onError("$label. An exact Discord chat link is unavailable.")
                            else -> onError(label)
                        }
                    }
                }) {
                    Box(Modifier.clearAndSetSemantics {}) { NetworkIcon(o.network, 20) }
                }
            }
        }
    }
    val o = confirming ?: return
    AlertDialog(
        onDismissRequest = { if (!busy) confirming = null },
        title = { Text(connectConfirmTitle(o, personName)) },
        text = { Text(o.confirm) },
        confirmButton = {
            TextButton(enabled = !busy, onClick = {
                busy = true
                scope.launch {
                    var result: ConnectResult? = null
                    val err = runAction { result = api.connectPerson(personId, profileId, o) }
                    busy = false
                    confirming = null
                    reload++
                    if (err != null) onError(err) else {
                        val conv = result?.conversationId ?: 0
                        if (conv > 0) onOpenConversation(conv) else onDone("${o.label}: done on ${o.displayName}")
                    }
                }
            }) { Text(if (o.kind == "start_chat") "Start chat" else o.label) }
        },
        dismissButton = { TextButton(enabled = !busy, onClick = { confirming = null }) { Text("Cancel") } },
    )
}
