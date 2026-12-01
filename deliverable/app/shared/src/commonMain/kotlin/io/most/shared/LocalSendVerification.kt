package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

private const val localSendVerificationType = "io.mux.localsend.verification-request"
private val localSendFingerprintPattern = Regex("[0-9A-F]{64}")

internal data class LocalSendVerificationCard(
    val itemId: Long,
    val conversationId: Long,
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
    return LocalSendVerificationCard(id, conversationId, own, if (fromMe) receiver else sender, expires, sent = fromMe)
}

private fun localSendVerificationParams(conversationId: Long, profileId: String) = buildJsonObject {
    put("conversation_id", conversationId)
    put("profile_id", profileId)
}

@Composable
internal fun LocalSendVerificationAction(api: Api, conversationId: Long, profileId: String) {
    var verify by remember(api, conversationId, profileId) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    var sending by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var sent by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var error by remember(api, conversationId, profileId) { mutableStateOf<String?>(null) }
    Column(Modifier.padding(horizontal = 16.dp)) {
        TextButton(onClick = { verify = true }) { Text("Verify device") }
        if (!sent) TextButton(enabled = !sending, onClick = {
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
    if (verify) LocalSendDirectVerificationDialog(api, conversationId, profileId, onDismiss = { verify = false })
}

@Serializable
private data class LocalSendTrustStatus(
    val alias: String = "",
    val saved: Boolean = false,
    @SerialName("comparison_token") val comparisonToken: String = "",
    @SerialName("local_fingerprint") val localFingerprint: String = "",
    @SerialName("peer_fingerprint") val peerFingerprint: String = "",
)

@Composable
internal fun LocalSendDirectVerificationDialog(api: Api, conversationId: Long, profileId: String, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var attempt by remember(api, conversationId, profileId) { mutableStateOf(0) }
    var marking by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var marked by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var error by remember(api, conversationId, profileId) { mutableStateOf<String?>(null) }
    val result by produceState<Result<LocalSendTrustStatus>?>(null, api, conversationId, profileId, attempt) {
        value = null
        value = try {
            Result.success(api.client.request("localsend.compare_device", localSendVerificationParams(conversationId, profileId)))
        } catch (exception: Exception) {
            exception.rethrowCancellation()
            Result.failure(exception)
        }
    }
    val reviewed = result?.getOrNull()
    AlertDialog(
        onDismissRequest = { if (!marking) onDismiss() },
        title = { Text(if (marked) "Device verified" else "Verify device") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (reviewed != null) {
                    Text(reviewed.alias, style = MaterialTheme.typography.titleSmall)
                    FingerprintValue("Your device", reviewed.localFingerprint)
                    FingerprintValue("Their device", reviewed.peerFingerprint)
                    Text("Compare the fingerprints in person or through a channel you already trust.")
                    Text("In LocalSend, open the Mux device’s details, choose Verify, then Text. Both fingerprints appear together in sorted order.")
                } else if (result == null) {
                    Text("Checking the nearby device…")
                }
                val message = error ?: result?.exceptionOrNull()?.message
                message?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = {
            when {
                marked -> TextButton(onClick = onDismiss) { Text("Done") }
                error != null || result?.isFailure == true -> TextButton(onClick = {
                    error = null
                    attempt++
                }) { Text("Compare again") }
                reviewed != null -> TextButton(enabled = !marking, onClick = {
                    marking = true
                    scope.launch {
                        try {
                            api.client.call("localsend.mark_verified", buildJsonObject {
                                put("conversation_id", conversationId)
                                put("profile_id", profileId)
                                put("alias", reviewed.alias)
                                put("comparison_token", reviewed.comparisonToken)
                            })
                            marked = true
                        } catch (exception: Exception) {
                            exception.rethrowCancellation()
                            error = exception.message ?: "Could not mark this device verified"
                        } finally {
                            marking = false
                        }
                    }
                }) { Text("Mark verified") }
                else -> Unit
            }
        },
        dismissButton = { if (!marked) TextButton(enabled = !marking, onClick = onDismiss) { Text("Cancel") } },
    )
}

@Composable
internal fun LocalSendTrustMenuItem(api: Api, conversationId: Long, onError: (String) -> Unit, dismiss: () -> Unit) {
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    val params = localSendVerificationParams(conversationId, profileId)
    val saved by produceState(false, api, conversationId, profileId) {
        value = try {
            api.client.request<LocalSendTrustStatus>("localsend.verification_trust", params).saved
        } catch (exception: Exception) {
            exception.rethrowCancellation()
            false
        }
    }
    val scope = rememberCoroutineScope()
    if (saved) DropdownMenuItem(text = { Text("Remove verification") }, onClick = {
        scope.launch {
            try {
                api.client.call("localsend.revoke_verification", params)
                dismiss()
            } catch (exception: Exception) {
                exception.rethrowCancellation()
                onError(exception.message ?: "Could not remove verification")
                dismiss()
            }
        }
    })
}

@OptIn(ExperimentalTime::class)
@Composable
internal fun LocalSendVerificationBubble(api: Api, card: LocalSendVerificationCard) {
    val scope = rememberCoroutineScope()
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    fun params(reviewed: LocalSendTrustStatus? = null) = buildJsonObject {
        put("conversation_id", card.conversationId)
        put("profile_id", profileId)
        put("item_id", card.itemId)
        reviewed?.let {
            put("alias", it.alias)
            put("comparison_token", it.comparisonToken)
        }
    }
    val active by produceState(false, card) {
        val now = Clock.System.now().toEpochMilliseconds()
        val remainingSeconds = card.expires - now / 1_000
        value = remainingSeconds in 1L..315L
        if (value) {
            delay(card.expires * 1_000 - now)
            value = false
        }
    }
    var comparison by remember(card, profileId) { mutableStateOf<LocalSendTrustStatus?>(null) }
    var busy by remember(card, profileId) { mutableStateOf(false) }
    var verified by remember(card, profileId) { mutableStateOf(false) }
    var error by remember(card, profileId) { mutableStateOf<String?>(null) }
    LaunchedEffect(api, card.conversationId, verified) {
        if (verified) api.client.events.collect { event ->
            if (event.type() == "localsend.verification_changed" &&
                event.long("conversation_id") == card.conversationId &&
                (event["saved"] as? JsonPrimitive)?.booleanOrNull == false
            ) verified = false
        }
    }
    fun startComparison() {
        busy = true
        error = null
        scope.launch {
            try {
                comparison = api.client.request("localsend.compare_verification", params())
            } catch (exception: Exception) {
                exception.rethrowCancellation()
                error = exception.message ?: "Could not confirm the device"
            } finally {
                busy = false
            }
        }
    }
    fun markVerified(reviewed: LocalSendTrustStatus) {
        busy = true
        error = null
        scope.launch {
            try {
                api.client.call("localsend.mark_verified", params(reviewed))
                verified = true
                comparison = null
            } catch (exception: Exception) {
                exception.rethrowCancellation()
                error = exception.message ?: "Could not mark this device verified"
            } finally {
                busy = false
            }
        }
    }
    Surface(
        Modifier.widthIn(max = 300.dp),
        shape = MaterialTheme.shapes.large,
        color = if (card.sent) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceVariant,
    ) {
        Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Text(if (card.sent) "Verification request sent" else "LocalSend verification request",
                style = MaterialTheme.typography.titleSmall)
            if (active) {
                TextButton(enabled = !busy, onClick = ::startComparison) {
                    Text(if (busy && comparison == null) "Checking device…" else "Compare fingerprints")
                }
            } else {
                Text("Request expired", style = MaterialTheme.typography.bodySmall)
            }
            if (verified) Text("Device marked verified", style = MaterialTheme.typography.bodySmall)
            if (comparison == null) error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        }
    }
    val reviewed = comparison
    if (active && reviewed != null) {
        AlertDialog(
            onDismissRequest = { if (!busy) comparison = null },
            title = { Text("Compare fingerprints") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("Compare these values face to face or through a channel you already trust.")
                    Text(reviewed.alias, style = MaterialTheme.typography.titleSmall)
                    FingerprintValue("Your device", card.ownFingerprint)
                    FingerprintValue("Their device", card.peerFingerprint)
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            confirmButton = { TextButton(enabled = !busy, onClick = { markVerified(reviewed) }) { Text("Mark verified") } },
            dismissButton = { TextButton(enabled = !busy, onClick = { comparison = null }) { Text("Cancel") } },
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
