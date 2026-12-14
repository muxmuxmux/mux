package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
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
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
private data class AnalyzerOwnerView(
    val available: Boolean,
    @SerialName("peer_available") val peerAvailable: Boolean,
    val reachable: Boolean,
    val accounts: List<AnalyzerOwnerAccount>,
)

@Serializable
private data class AnalyzerOwnerAccount(
    @SerialName("account_id") val account: String,
    val name: String,
    val network: String,
    val status: String,
    val offer: String = "",
)

@Composable
internal fun AnalyzerOwnershipSettings(api: Api, peer: DeviceSyncPeer, updatingLink: Boolean) {
    var opened by remember(peer.id) { mutableStateOf(false) }
    TextButton(enabled = !updatingLink, onClick = { opened = true }) { Text("Analyzer ownership…") }
    if (opened) AnalyzerOwnershipDialog(api, peer) { opened = false }
}

@Composable
private fun AnalyzerOwnershipDialog(api: Api, peer: DeviceSyncPeer, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    var view by remember(peer.id) { mutableStateOf<AnalyzerOwnerView?>(null) }
    var working by remember(peer.id) { mutableStateOf(false) }
    var statusError by remember(peer.id) { mutableStateOf(false) }
    var actionError by remember(peer.id) { mutableStateOf(false) }
    suspend fun refresh() {
        try {
            view = api.client.request<AnalyzerOwnerView>("devicesync.analyzer_owner_status", buildJsonObject { put("peer_id", peer.id) })
            statusError = false
        } catch (e: Exception) {
            e.rethrowCancellation()
            statusError = true
        }
    }
    LaunchedEffect(peer.id) {
        while (true) {
            if (!working) refresh()
            delay(15_000)
        }
    }
    fun act(method: String, row: AnalyzerOwnerAccount) {
        if (working) return
        working = true
        actionError = false
        scope.launch {
            try {
                api.client.call("devicesync.analyzer_owner_$method", buildJsonObject {
                    put("peer_id", peer.id)
                    put("account_id", row.account)
                    if (row.offer.isNotBlank()) put("scope", row.offer)
                })
            } catch (e: Exception) {
                e.rethrowCancellation()
                actionError = true
            } finally {
                working = false
            }
            refresh()
        }
    }
    AlertDialog(onDismissRequest = onClose, title = { Text("Analyzer with ${peer.name}") }, text = {
        Column(Modifier.heightIn(max = 365.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text("Give one device the Analyzer work for one-to-one Telegram or Discord messages in Global. " +
                "Both devices need the same account. Other routes on that account wait.")
            if (statusError) Text("Analyzer ownership is unavailable. Check that Global is active and Incognito is off.")
            if (actionError) Text("The change couldn’t finish. Check both devices and try again.", color = MaterialTheme.colorScheme.error)
            val current = view
            if (current == null && !statusError) Text("Checking ownership…")
            if (current != null) {
                if (current.accounts.isEmpty()) Text("No supported shared accounts are available.")
                for (row in current.accounts) {
                    Text(row.name.ifBlank { row.network }, style = MaterialTheme.typography.titleSmall)
                    when (row.status) {
                        "unshared" -> if (current.available && current.reachable) {
                            TextButton(enabled = !working, onClick = { act("offer", row) }) { Text("Process on this device") }
                        } else Text("Choose a device with an available on-device Analyzer.")
                        "accept_offer" -> TextButton(enabled = !working, onClick = { act("accept", row) }) { Text("Process on ${peer.name}") }
                        "waiting_acceptance" -> Text("Waiting for ${peer.name} to accept")
                        "owned_here" -> {
                            Text("Owned by this device")
                            if (current.peerAvailable) TextButton(enabled = !working, onClick = { act("transfer", row) }) {
                                Text("Transfer to ${peer.name}")
                            }
                        }
                        "owned_by_peer" -> {
                            Text("Owned by ${peer.name}")
                            if (current.available && current.reachable) TextButton(enabled = !working, onClick = { act("prepare_transfer", row) }) {
                                Text("Ready to take ownership")
                            }
                        }
                        "owner_offline" -> Text("Waiting for ${peer.name} to come online")
                        "waiting_verification" -> Text("Waiting for ${peer.name} to verify ownership")
                        "ready_for_handoff" -> Text("Ready. Start the transfer on ${peer.name}.")
                        "handoff_pending" -> Text("Finishing transfer to ${peer.name}")
                        else -> Text("Processing is paused until ownership can be verified.")
                    }
                }
            }
        }
    }, confirmButton = { TextButton(onClick = onClose) { Text("Close") } })
}
