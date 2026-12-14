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
import kotlinx.serialization.json.buildJsonObject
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
data class LocalMessageExpiry(
    @SerialName("duration_ms") val durationMs: Long = 0,
)

@Serializable
data class ChatState(
    val topic: String = "",
    val encryption: String = "",
    val disappearing: ChatDisappearing? = null,
    @SerialName("network_timer_known") val networkTimerKnown: Boolean = false,
    @SerialName("admins_only") val adminsOnly: Boolean = false,
    val pinned: List<ChatPinnedMessage> = emptyList(),
    @SerialName("local_expiry") val localExpiry: LocalMessageExpiry? = null,
) {
    val isEmpty: Boolean get() = topic.isBlank() && disappearing == null && !networkTimerKnown &&
        !adminsOnly && pinned.isEmpty() && localExpiry == null && messageEncryptionLabel(encryption) == null
}

suspend fun Api.chatState(conversationId: Long, profileId: String? = null): ChatState =
    client.request<ChatState?>("conversation.chat_state", buildJsonObject {
        put("conversation_id", conversationId)
        if (profileId != null) put("profile_id", profileId)
    }) ?: ChatState()

suspend fun Api.setMessageExpiry(conversationId: Long, accountId: String, activeProfile: String, durationMs: Long): LocalMessageExpiry =
    client.request("conversation.set_message_expiry", buildJsonObject {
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
                if (state.networkTimerKnown || state.disappearing != null) {
                    Text("Network disappearing messages", style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Text(disappearingLabel(state.disappearing), style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(bottom = 12.dp))
                }
                state.localExpiry?.let { expiry ->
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

/** The Send menu and Chat info edit the same device-local policy. */
@Composable
internal fun messageExpiryComposerEntry(
    api: Api,
    channel: PersonChannel,
    activeProfile: String,
    profileScope: String?,
    routeLabel: String,
): ComposerEntry? {
    val scope = rememberCoroutineScope()
    var supported by remember { mutableStateOf(false) }
    var open by remember { mutableStateOf(false) }
    var expiry by remember { mutableStateOf<LocalMessageExpiry?>(null) }
    var loading by remember { mutableStateOf(false) }
    var saving by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }

    suspend fun readPolicy(): LocalMessageExpiry? = api.chatState(channel.id, profileScope).localExpiry

    LaunchedEffect(Unit) {
        supported = try { readPolicy() != null } catch (e: Exception) {
            e.rethrowCancellation()
            false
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
                    if (policy != null) {
                        MessageExpiryControl(policy, saving, failed) { duration ->
                            saving = true
                            failed = false
                            scope.launch {
                                try {
                                    expiry = api.setMessageExpiry(channel.id, channel.accountId, activeProfile, duration)
                                } catch (e: Exception) {
                                    e.rethrowCancellation()
                                    failed = true
                                } finally {
                                    saving = false
                                }
                            }
                        }
                    } else Text(if (loading) "Loading…" else "Couldn’t load message expiry for this chat.")
                }
            },
            confirmButton = { TextButton(enabled = !saving && !loading, onClick = { close() }) { Text("Close") } },
        )
    }
    return if (supported) ComposerEntry("Expiring messages…", Glyphs.Clock) {
        expiry = null
        failed = false
        loading = true
        open = true
        scope.launch {
            try {
                expiry = readPolicy()
            } catch (e: Exception) {
                e.rethrowCancellation()
            } finally {
                loading = false
            }
        }
    } else null
}

@Composable
private fun MessageExpiryControl(expiry: LocalMessageExpiry, saving: Boolean, error: Boolean, onSelect: (Long) -> Unit) {
    var choosing by remember { mutableStateOf(false) }
    Column(Modifier.padding(bottom = 12.dp)) {
        Text("Message expiry on this device", style = MaterialTheme.typography.labelMedium,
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
                listOf(0L, 3_600_000L, 86_400_000L, 604_800_000L, 2_592_000_000L).forEach { duration ->
                    val label = if (duration == 0L) "Off" else disappearingTimerLabel(duration)
                    DropdownMenuItem(text = { Text(label) }, onClick = {
                        choosing = false
                        if (duration != expiry.durationMs) onSelect(duration)
                    })
                }
            }
        }
        Text("Applies to new messages saved on this device. Other participants keep their copies. Existing expiry deadlines stay the same.",
            style = MaterialTheme.typography.bodySmall)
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
