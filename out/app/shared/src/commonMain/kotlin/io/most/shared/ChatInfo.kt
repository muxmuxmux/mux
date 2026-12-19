package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

// Chat info (views.md "Chat info"): the chat's topic, disappearing timer, admins-only mode and
// pinned messages, read from the core's conversation.chat_state.

@Serializable
data class ChatDisappearing(val type: String = "", @SerialName("timer_ms") val timerMs: Long = 0)

@Serializable
data class ChatPinnedMessage(
    @SerialName("event_id") val eventId: String = "",
    @SerialName("item_id") val itemId: Long = 0,
    @SerialName("sender_name") val senderName: String = "",
    @SerialName("from_me") val fromMe: Boolean = false,
    val summary: String = "",
)

@Serializable
data class NetworkMessageExpiry(
    @SerialName("duration_ms") val durationMs: Long = 0,
    @SerialName("options_ms") val optionsMs: List<Long> = emptyList(),
)

@Serializable
data class ChatState(
    val topic: String = "",
    val encryption: String = "",
    val disappearing: ChatDisappearing? = null,
    @SerialName("network_timer_known") val networkTimerKnown: Boolean = false,
    @SerialName("admins_only") val adminsOnly: Boolean = false,
    val pinned: List<ChatPinnedMessage> = emptyList(),
    @SerialName("network_expiry") val networkExpiry: NetworkMessageExpiry? = null,
) {
    val isEmpty: Boolean get() = topic.isBlank() && disappearing == null && !networkTimerKnown &&
        !adminsOnly && pinned.isEmpty() && networkExpiry == null && messageEncryptionLabel(encryption) == null

    fun withExpiry(expiry: NetworkMessageExpiry): ChatState = copy(
        networkExpiry = expiry,
        networkTimerKnown = true,
        disappearing = expiry.durationMs.takeIf { it > 0 }?.let { ChatDisappearing("after_send", it) },
    )
}

suspend fun Api.chatState(conversationId: Long, profileId: String? = null): ChatState =
    client.request<ChatState?>("conversation.chat_state", buildJsonObject {
        put("conversation_id", conversationId)
        if (profileId != null) put("profile_id", profileId)
    }) ?: ChatState()

suspend fun Api.setNetworkMessageExpiry(conversationId: Long, accountId: String, activeProfile: String, durationMs: Long): NetworkMessageExpiry =
    client.request("conversation.set_network_expiry", buildJsonObject {
        put("conversation_id", conversationId)
        put("account_id", accountId)
        put("profile_id", activeProfile)
        put("duration_ms", durationMs)
    })

/** "1 week", "8 hours", "30 seconds": the largest whole unit of a disappearing timer. */
fun disappearingTimerLabel(ms: Long): String {
    val s = ms / 1000
    val units = listOf(7 * 86400L to "week", 86400L to "day", 3600L to "hour", 60L to "minute", 1L to "second")
    for ((size, name) in units) {
        if (s >= size && s % size == 0L) {
            val n = s / size
            return "$n $name" + if (n == 1L) "" else "s"
        }
    }
    return "$s seconds"
}

fun disappearingLabel(d: ChatDisappearing?): String = when {
    d == null || d.timerMs <= 0 -> "Off"
    d.type == "after_send" -> disappearingTimerLabel(d.timerMs) + " after sending"
    else -> disappearingTimerLabel(d.timerMs) + " after reading"
}

@Composable
fun ChatInfoDialog(
    state: ChatState,
    savingExpiry: Boolean,
    expiryError: Boolean,
    onExpiry: (Long) -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Chat info") },
        text = {
            Column(Modifier.heightIn(max = 480.dp).verticalScroll(rememberScrollState())) {
                if (state.topic.isNotBlank()) {
                    Text("Topic", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    SelectionContainer(Modifier.padding(bottom = 12.dp)) { Text(state.topic, style = MaterialTheme.typography.bodyMedium) }
                }
                if (state.networkExpiry == null && (state.networkTimerKnown || state.disappearing != null)) {
                    Text("Network disappearing messages", style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(disappearingLabel(state.disappearing), style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(bottom = 12.dp))
                }
                state.networkExpiry?.let { expiry ->
                    MessageExpiryControl(expiry, savingExpiry, expiryError, onExpiry)
                }
                if (state.adminsOnly) {
                    Text("Only admins can send", style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(bottom = 12.dp))
                }
                if (state.pinned.isNotEmpty()) {
                    Text("Pinned messages", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    for (pin in state.pinned) {
                        val line = if (pin.itemId == 0L) "Message not loaded"
                        else (if (pin.fromMe) "You" else pin.senderName).let { if (it.isBlank()) pin.summary else "$it: ${pin.summary}" }
                        Text(line, style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(vertical = 4.dp))
                    }
                }
                messageEncryptionLabel(state.encryption)?.let { label ->
                    Text("Message encryption", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(label, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(bottom = 12.dp))
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Close") } },
    )
}

internal data class MessageExpiryComposer(val entry: ComposerEntry, val activeDurationMs: Long?)

internal fun unavailableMessageExpiryEntry() = ComposerEntry("Expiring messages…", Glyphs.Clock, enabled = false) {}

/** The Send menu and Chat info edit the same provider timer. */
@Composable
internal fun messageExpiryComposerEntry(
    api: Api,
    channel: PersonChannel,
    activeProfile: String,
    profileScope: String?,
    routeLabel: String,
): MessageExpiryComposer {
    val scope = rememberCoroutineScope()
    var open by remember { mutableStateOf(false) }
    var expiry by remember { mutableStateOf<NetworkMessageExpiry?>(null) }
    var loading by remember { mutableStateOf(false) }
    var saving by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    var revision by remember { mutableStateOf(0) }

    suspend fun readPolicy(): NetworkMessageExpiry? = try {
        api.chatState(channel.id, profileScope).networkExpiry?.takeIf { it.optionsMs.isNotEmpty() }
    } catch (e: Exception) {
        e.rethrowCancellation()
        null
    }

    suspend fun refresh() {
        val readRevision = ++revision
        val value = readPolicy()
        if (readRevision == revision && !saving) expiry = value
    }
    LaunchedEffect(api, channel.id, activeProfile) {
        refresh()
        api.client.events.collect { event ->
            val changed = (event["conversation"] as? JsonObject)?.get("id") as? JsonPrimitive
            val account = (event["account"] as? JsonObject)?.get("id") as? JsonPrimitive
            if ((event.type() == "conversation.changed" && changed?.longOrNull == channel.id) ||
                (event.type() == "account.changed" && account?.content == channel.accountId)) {
                if (!saving) refresh()
            }
        }
    }
    fun close() { if (!saving && !loading) open = false }
    if (open) {
        AlertDialog(
            onDismissRequest = { close() },
            title = { Text("Expiring messages") },
            text = {
                Column {
                    Text(routeLabel, modifier = Modifier.padding(bottom = 12.dp))
                    val policy = expiry
                    if (policy != null && !loading) {
                        MessageExpiryControl(policy, saving, failed) { duration ->
                            revision++
                            saving = true
                            failed = false
                            scope.launch {
                                try {
                                    expiry = api.setNetworkMessageExpiry(channel.id, channel.accountId, activeProfile, duration)
                                } catch (e: Exception) {
                                    e.rethrowCancellation()
                                    failed = true
                                    expiry = readPolicy()
                                } finally {
                                    saving = false
                                }
                            }
                        }
                    } else Text(if (loading) "Loading…" else "Expiry for everyone is unavailable in this chat.")
                }
            },
            confirmButton = { TextButton(enabled = !saving && !loading, onClick = { close() }) { Text("Close") } },
        )
    }
    val entry = if (expiry != null) ComposerEntry("Expiring messages…", Glyphs.Clock) {
        failed = false
        loading = true
        open = true
        scope.launch {
            try {
                refresh()
            } finally {
                loading = false
            }
        }
    } else unavailableMessageExpiryEntry()
    return MessageExpiryComposer(entry, expiry?.durationMs?.takeIf { it > 0 })
}

@Composable
private fun MessageExpiryControl(expiry: NetworkMessageExpiry, saving: Boolean, error: Boolean, onSelect: (Long) -> Unit) {
    var choosing by remember { mutableStateOf(false) }
    Column(Modifier.padding(bottom = 12.dp)) {
        Text("Expiring messages", style = MaterialTheme.typography.labelMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant)
        Box {
            TextButton(enabled = !saving, onClick = { choosing = true }) {
                Text(when {
                    saving -> "Saving…"
                    expiry.durationMs == 0L -> "Off"
                    else -> disappearingTimerLabel(expiry.durationMs)
                })
            }
            DropdownMenu(expanded = choosing, onDismissRequest = { choosing = false }) {
                expiry.optionsMs.forEach { duration ->
                    val label = if (duration == 0L) "Off" else disappearingTimerLabel(duration)
                    DropdownMenuItem(text = { Text(label) }, onClick = {
                        choosing = false
                        if (duration != expiry.durationMs) onSelect(duration)
                    })
                }
            }
        }
        Text("Telegram expires eligible new messages for everyone after sending.", style = MaterialTheme.typography.bodySmall)
        if (error) {
            Text("Couldn’t change message expiry.", style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error)
        }
    }
}

internal fun messageEncryptionLabel(encryption: String): String? = when (encryption) {
    "end_to_end" -> "End-to-end encrypted"
    "unconfirmed" -> "Encryption unconfirmed"
    else -> null
}
