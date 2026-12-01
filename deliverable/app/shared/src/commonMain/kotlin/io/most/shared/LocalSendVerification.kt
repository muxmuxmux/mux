package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

private const val localSendVerificationType = "io.mux.localsend.verification-request"
private val localSendFingerprintPattern = Regex("[0-9A-F]{64}")

internal data class LocalSendVerificationCard(
    val ownFingerprint: String,
    val peerFingerprint: String,
    val expires: Long,
    val sent: Boolean,
)

internal fun Item.localSendVerificationCard(): LocalSendVerificationCard? {
    if (redacted || !accountId.startsWith("localsend:") || msgType() != localSendVerificationType) return null
    val content = payload as? JsonObject ?: return null
    val sender = (content["sender_fingerprint"] as? JsonPrimitive)?.contentOrNull ?: return null
    val receiver = (content["receiver_fingerprint"] as? JsonPrimitive)?.contentOrNull ?: return null
    if (sender == receiver || !localSendFingerprintPattern.matches(sender) || !localSendFingerprintPattern.matches(receiver)) return null
    val expires = (content["expires"] as? JsonPrimitive)?.longOrNull?.takeIf { it > 0 } ?: return null
    val own = if (fromMe) sender else receiver
    if (accountId != "localsend:" + own.take(16)) return null
    return LocalSendVerificationCard(own, if (fromMe) receiver else sender, expires, sent = fromMe)
}

@Serializable
private data class LocalSendVerificationCapability(val supported: Boolean = false)

private fun localSendVerificationParams(conversationId: Long, profileId: String) = buildJsonObject {
    put("conversation_id", conversationId)
    put("profile_id", profileId)
}

@Composable
internal fun LocalSendVerificationAction(api: Api, conversationId: Long, profileId: String) {
    val supported by produceState(false, api, conversationId, profileId) {
        suspend fun checkSupport() {
            value = try {
                api.client.request<LocalSendVerificationCapability>(
                    "localsend.verification_status", localSendVerificationParams(conversationId, profileId),
                ).supported
            } catch (exception: Exception) {
                exception.rethrowCancellation()
                false
            }
        }
        checkSupport()
        api.client.events.collect { event ->
            if (event.type() in setOf("localsend.devices", "localsend.state", "profiles.changed")) checkSupport()
        }
    }
    val scope = rememberCoroutineScope()
    var sending by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var sent by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var error by remember(api, conversationId, profileId) { mutableStateOf<String?>(null) }
    if (supported || sent || error != null) {
        Column(Modifier.padding(horizontal = 16.dp)) {
            if (supported && !sent) TextButton(enabled = !sending, onClick = {
                sending = true
                error = null
                scope.launch {
                    try {
                        api.client.call("localsend.request_verification", localSendVerificationParams(conversationId, profileId))
                        sent = true
                    } catch (exception: Exception) {
                        exception.rethrowCancellation()
                        error = exception.message ?: "Could not send the verification request"
                    } finally {
                        sending = false
                    }
                }
            }) { Text(if (sending) "Sending verification request…" else "Request verification") }
            if (sent) Text("Verification request sent", style = MaterialTheme.typography.bodySmall)
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        }
    }
}

@OptIn(ExperimentalTime::class)
@Composable
internal fun LocalSendVerificationBubble(card: LocalSendVerificationCard) {
    val active by produceState(false, card) {
        val now = Clock.System.now().toEpochMilliseconds()
        val remainingSeconds = card.expires - now / 1_000
        value = remainingSeconds in 1L..315L
        if (value) {
            delay(card.expires * 1_000 - now)
            value = false
        }
    }
    var comparing by remember(card) { mutableStateOf(false) }
    Surface(
        Modifier.widthIn(max = 300.dp),
        shape = MaterialTheme.shapes.large,
        color = if (card.sent) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant,
    ) {
        Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Text(if (card.sent) "Verification request sent" else "LocalSend verification request",
                style = MaterialTheme.typography.titleSmall)
            if (active) {
                TextButton(onClick = { comparing = true }) { Text("Compare fingerprints") }
            } else {
                Text("Request expired", style = MaterialTheme.typography.bodySmall)
            }
        }
    }
    if (active && comparing) {
        AlertDialog(
            onDismissRequest = { comparing = false },
            title = { Text("Compare fingerprints") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Compare these values face to face or through a channel you already trust.")
                    FingerprintValue("Your device", card.ownFingerprint)
                    FingerprintValue("Their device", card.peerFingerprint)
                }
            },
            confirmButton = { TextButton(onClick = { comparing = false }) { Text("Done") } },
        )
    }
}

@Composable
private fun FingerprintValue(label: String, fingerprint: String) {
    Column {
        Text(label, style = MaterialTheme.typography.labelMedium)
        SelectionContainer {
            Text(fingerprint.chunked(4).chunked(4).joinToString("\n") { it.joinToString(" ") },
                fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall)
        }
    }
}
