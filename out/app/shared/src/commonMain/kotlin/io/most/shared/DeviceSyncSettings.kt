package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay

@Composable
internal fun DeviceSyncSettings(api: Api, onOpenChat: (Long, String) -> Unit) {
    val scope = rememberCoroutineScope()
    val session = remember(api, scope) { DeviceSyncSession(api, scope) }
    LaunchedEffect(session) { session.observe() }

    Column(Modifier.fillMaxWidth().padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text("Pair your own Mux devices to sync eligible account history and Global Follow-ups, and exchange direct Mux messages.")
        session.working?.let { Text(it, color = MaterialTheme.colorScheme.primary) }
        session.error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        session.note?.let { Text(it, color = MaterialTheme.colorScheme.primary) }

        val status = session.status
        when {
            session.statusError -> {
                Text("Couldn’t read Device Sync status.", color = MaterialTheme.colorScheme.error)
                TextButton(onClick = session::refresh) { Text("Retry") }
            }
            status == null -> Text("Loading Device Sync…")
            !status.enabled -> {
                Text("Device Sync is unavailable on this device right now.")
                TextButton(onClick = session::refresh) { Text("Refresh") }
            }
            else -> DeviceSyncControls(api, session, status, onOpenChat)
        }
    }
}

@Composable
private fun DeviceSyncControls(api: Api, session: DeviceSyncSession, status: DeviceSyncStatus, onOpenChat: (Long, String) -> Unit) {
    val profileId = LocalProfiles.current?.scopeId
    var name by remember { mutableStateOf(if (platformCapabilities.macSystemSources) "Mac" else "Android phone") }
    var address by remember { mutableStateOf("") }
    var editAddress by remember { mutableStateOf(false) }
    var enterCode by remember { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    var scanning by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf<DeviceSyncPeer?>(null) }
    val busy = session.working != null

    HorizontalDivider()
    Text("Paired devices", style = MaterialTheme.typography.titleMedium)
    if (status.peers.isEmpty()) Text("No paired devices yet.", style = MaterialTheme.typography.bodyMedium)
    for (peer in status.peers) key(peer.id) {
        DeviceSyncPeerRow(api, peer, busy, onSync = { session.sync(peer) },
            onContactSync = { session.setContactSync(peer, it) },
            onMessage = { session.openChat(peer, profileId, onOpenChat) }, onRemove = { removing = peer })
    }
    HorizontalDivider()
    Text(deviceSyncPairingTitle(status.peers.isNotEmpty()), style = MaterialTheme.typography.titleMedium)

    val invitation = session.invitation
    if (invitation != null) {
        LaunchedEffect(session, invitation) {
            waitForExpiry(invitation.expiresAt)
            session.expireInvitation(invitation)
        }
        DeviceSyncInvitationCard(invitation, busy, onCancel = session::cancelInvitation)
    } else if (status.inviteActive == true) {
        Text("A previous invitation is still active. Cancel it to open a new invitation.")
        TextButton(onClick = session::cancelInvitation, enabled = !busy) { Text("Cancel invitation") }
    } else {
        OutlinedTextField(
            value = name,
            onValueChange = { if (it.length <= DeviceSyncNameLimit) name = it },
            label = { Text("Name of this device") },
            enabled = !busy,
            singleLine = true,
            modifier = Modifier.fillMaxWidth(),
        )
        if (editAddress) {
            OutlinedTextField(
                value = address,
                onValueChange = { if (it.length <= DeviceSyncAddressLimit) address = it },
                label = { Text("This device’s local IP address") },
                supportingText = { Text("Leave blank to find an address automatically.") },
                enabled = !busy,
                singleLine = true,
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, autoCorrectEnabled = false),
                modifier = Modifier.fillMaxWidth(),
            )
        } else {
            TextButton(enabled = !busy, onClick = { editAddress = true }) { Text("Choose local address…") }
        }

        val fieldsValid = deviceFieldsValid(name, address)
        if (!enterCode) {
            Text("Create a new one-time invitation for each device you want to pair.", style = MaterialTheme.typography.bodySmall)
            Button(enabled = fieldsValid && !busy, onClick = { session.createInvitation(name, address) }) {
                Text("Create invitation")
            }
            TextButton(enabled = !busy, onClick = { enterCode = true }) { Text("Use an invitation") }
        } else {
            OutlinedTextField(
                value = code,
                onValueChange = { if (it.length <= DeviceSyncCodeLimit) code = it },
                label = { Text("Invitation code") },
                enabled = !busy,
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                modifier = Modifier.fillMaxWidth(),
            )
            Button(enabled = fieldsValid && code.isNotBlank() && !busy, onClick = {
                session.previewInvitation(code, name, address)
                code = ""
            }) { Text("Review invitation") }
            TextButton(enabled = fieldsValid && !busy, onClick = { scanning = true }) { Text("Scan invitation QR code") }
            TextButton(enabled = !busy, onClick = { code = ""; enterCode = false }) { Text("Cancel") }
        }
    }

    if (scanning) {
        DeviceSyncScanDialog(
            onCode = {
                scanning = false
                code = ""
                session.previewInvitation(it, name, address)
            },
            onDismiss = { scanning = false },
        )
    }

    session.review?.let { review ->
        LaunchedEffect(session, review) {
            waitForExpiry(review.preview.expiresAt)
            session.expireReview(review)
        }
        DeviceSyncReviewDialog(
            review.preview,
            busy,
            session.error,
            onConfirm = { session.confirmPairing(review) },
            onDismiss = session::cancelReview,
        )
    }
    removing?.let { peer ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text("Remove paired device?") },
            text = { Text("Remove the link with ${peer.name}. Existing chats stay on this device.") },
            confirmButton = {
                TextButton(onClick = { removing = null; session.unpair(peer) }, enabled = !busy) {
                    Text("Remove device")
                }
            },
            dismissButton = { TextButton(onClick = { removing = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun DeviceSyncPeerRow(
    api: Api,
    peer: DeviceSyncPeer,
    busy: Boolean,
    onSync: () -> Unit,
    onContactSync: (Boolean) -> Unit,
    onMessage: () -> Unit,
    onRemove: () -> Unit,
) {
    Column {
        Text(peer.name, style = MaterialTheme.typography.titleSmall)
        val purpose = deviceSyncPurposeLabel(peer.purpose)
        val connection = if (peer.connected) "Connected" else "Disconnected"
        Text("$purpose · $connection", style = MaterialTheme.typography.bodySmall)
        if (peer.canSync) {
            Text("Receiving: ${deviceSyncProgressLabel(peer.receivingHistory)}", style = MaterialTheme.typography.bodySmall)
            Text("Sending: ${deviceSyncProgressLabel(peer.sendingHistory)}", style = MaterialTheme.typography.bodySmall)
        }
        if (peer.purpose == CombinedPurpose) {
            Row(
                modifier = Modifier.fillMaxWidth().toggleable(peer.contactEnabled, enabled = !busy, role = Role.Checkbox,
                    onValueChange = onContactSync).padding(vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Checkbox(checked = peer.contactEnabled, onCheckedChange = null, enabled = !busy)
                Text("Sync contact merges and splits")
            }
            if (peer.contactEnabled) {
                val contactProgress = if (peer.contactStatus == "caught_up" && peer.contactPending > 0) {
                    "Contact decisions received."
                } else {
                    contactSyncProgressLabel(peer.contactStatus)
                }
                Text(contactProgress, style = MaterialTheme.typography.bodySmall)
                if (peer.contactPending > 0) {
                    Text("Some decisions are waiting for matching eligible contacts or conflict review.",
                        style = MaterialTheme.typography.bodySmall)
                }
            }
            Text(followupSyncProgressLabel(peer.followupStatus), style = MaterialTheme.typography.bodySmall)
            AnalyzerOwnershipSettings(api, peer, busy)
        }
        if (peer.lastSync > 0) {
            val activity = if (peer.canSync) "Last synced" else "Last connected"
            Text("$activity ${friendlyTime(peer.lastSync * 1000)}", style = MaterialTheme.typography.bodySmall)
        }
        if (!peer.error.isNullOrBlank() && peer.canSync) {
            val error = when (peer.error) {
                "paused" -> "History sync is paused in Incognito."
                "history_unavailable" -> "This device couldn’t read or apply the paired history."
                "peer_unavailable" -> "The paired device could not be reached."
                else -> "Last sync couldn’t finish."
            }
            Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            if (peer.canMessage) {
                TextButton(onClick = onMessage, enabled = !busy) { Text("Message") }
            }
            if (peer.canSync) {
                TextButton(onClick = onSync, enabled = !busy) { Text("Sync now") }
            }
            TextButton(onClick = onRemove, enabled = !busy) { Text("Remove…") }
        }
    }
}

internal fun followupSyncProgressLabel(state: String?): String = when (state) {
    "caught_up" -> "Follow-ups caught up at last check."
    "transferring" -> "Receiving Follow-up changes."
    "paused" -> "Follow-up sync is paused in Incognito."
    "disabled" -> "Follow-up sync is off for this link."
    "unsupported" -> "Update the other device to include Follow-ups in sync."
    "coordinator_conflict" -> "Follow-up sync is paused. Both devices kept their existing copies."
    "unavailable" -> "Follow-up sync couldn’t finish."
    else -> "Follow-ups will sync when both devices are ready."
}

private fun contactSyncProgressLabel(state: String?): String = when (state) {
    "caught_up" -> "Contact decisions caught up at last check."
    "paused" -> "Contact sync is paused in Incognito."
    "reset" -> "The source changed. Existing decisions are kept."
    "unavailable" -> "Contact sync couldn’t finish. Existing decisions are kept."
    else -> "Enable contact sync on both devices."
}

internal fun deviceSyncProgressLabel(state: String?): String = when (state) {
    "preparing" -> "Preparing history"
    "transferring" -> "Transferring history"
    "caught_up" -> "Caught up at last check"
    null -> "Waiting for sync"
    else -> "Progress unavailable"
}

internal fun deviceSyncPairingTitle(hasPeers: Boolean): String = if (hasPeers) "Pair another device" else "Pair a device"

internal fun deviceSyncPurposeLabel(purpose: String): String = when (purpose) {
    CombinedPurpose -> "History sync and messages"
    MessagesOnlyPurpose -> "Messages only"
    else -> "History sync"
}

internal fun deviceSyncInvitationExplanation(purpose: String): String = when (purpose) {
    CombinedPurpose -> "Pair only your own devices. This link syncs eligible account history and Global Follow-ups, and allows direct Mux messages."
    MessagesOnlyPurpose -> "This device can receive what you send in its Mux chat."
    else -> "Pair only your own devices to share eligible account history."
}

@Composable
private fun DeviceSyncInvitationCard(invitation: DeviceSyncInvitation, busy: Boolean, onCancel: () -> Unit) {
    val clipboard = LocalClipboardManager.current
    Text(deviceSyncPurposeLabel(invitation.purpose), style = MaterialTheme.typography.titleMedium)
    Text(deviceSyncInvitationExplanation(invitation.purpose), style = MaterialTheme.typography.bodySmall)
    Text("Scan this code on the other device, or copy and paste the invitation there.")
    QrImage(invitation.invite, Modifier.size(220.dp))
    Text("Compare this fingerprint on both devices", style = MaterialTheme.typography.labelLarge)
    Fingerprint(invitation.fingerprint)
    Text("This one-time invitation expires after five minutes.", style = MaterialTheme.typography.bodySmall)
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        TextButton(enabled = !busy, onClick = { clipboard.setText(AnnotatedString(invitation.invite)) }) { Text("Copy invitation") }
        TextButton(onClick = onCancel, enabled = !busy) { Text("Cancel invitation") }
    }
}

@Composable
private fun DeviceSyncReviewDialog(
    preview: DeviceSyncPreview,
    busy: Boolean,
    error: String?,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    var matches by remember(preview) { mutableStateOf(false) }
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text("Pair with ${preview.name}?") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(deviceSyncPurposeLabel(preview.purpose), style = MaterialTheme.typography.titleSmall)
                Text(deviceSyncInvitationExplanation(preview.purpose))
                Text("Check that this fingerprint matches what the other device shows.")
                Fingerprint(preview.fingerprint)
                Row(
                    modifier = Modifier.fillMaxWidth().toggleable(matches, enabled = !busy, role = Role.Checkbox,
                        onValueChange = { matches = it }).padding(vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Checkbox(checked = matches, onCheckedChange = null, enabled = !busy)
                    Text("Fingerprints match")
                }
                if (busy) Text("Pairing…")
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = { TextButton(onClick = onConfirm, enabled = matches && !busy) { Text("Confirm pairing") } },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !busy) { Text("Cancel") } },
    )
}

@Composable
private fun Fingerprint(value: String) {
    Text(value.filterNot(Char::isWhitespace).chunked(4).joinToString(" "), fontFamily = FontFamily.Monospace)
}

@Composable
private fun DeviceSyncScanDialog(onCode: (String) -> Unit, onDismiss: () -> Unit) {
    var note by remember { mutableStateOf<String?>(null) }
    var retry by remember { mutableStateOf(false) }
    var askAgain by remember { mutableStateOf(0) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Scan invitation QR code") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                QrScanner(Modifier.fillMaxWidth().height(220.dp), paused = false, askAgain = askAgain, onCode = onCode,
                    onUnavailable = { reason, canAsk -> note = reason; retry = canAsk })
                note?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                if (retry) TextButton(onClick = { askAgain++ }) { Text("Camera access") }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Close") } },
    )
}

private suspend fun waitForExpiry(expiresAt: Long) {
    delay((expiresAt - nowMillis() / 1000).coerceIn(0, 300) * 1000)
}
