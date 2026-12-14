package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal class DeviceSyncStatus(
    val enabled: Boolean,
    val peers: List<DeviceSyncPeer> = emptyList(),
    val inviteActive: Boolean? = null,
)

@Serializable
internal class DeviceSyncPeer(
    val id: String,
    val name: String,
    val connected: Boolean,
    val lastSync: Long = 0,
    val error: String? = null,
    val purpose: String = "",
    val receivingHistory: String? = null,
    val sendingHistory: String? = null,
    val contactEnabled: Boolean = false,
    val contactStatus: String? = null,
    val contactPending: Int = 0,
    val followupCoordinator: String? = null,
    val followupStatus: String? = null,
)

@Serializable
internal class DeviceSyncInvitation(val invite: String, val fingerprint: String, val expiresAt: Long, val purpose: String = "")

@Serializable
internal class DeviceSyncPreview(val name: String, val fingerprint: String, val expiresAt: Long, val purpose: String = "")

@Serializable
private class DeviceSyncPairResult(val peer: DeviceSyncPeer)

@Serializable
private class DeviceSyncAcknowledgement(val ok: Boolean)

@Serializable
private class MuxChatOpened(val conversationId: Long, val title: String)

internal const val MessagesOnlyPurpose = "messages"
internal const val CombinedPurpose = "history_and_messages"
internal val DeviceSyncPeer.canMessage get() = purpose == MessagesOnlyPurpose || purpose == CombinedPurpose
internal val DeviceSyncPeer.canSync get() = purpose == "" || purpose == CombinedPurpose

internal class DeviceSyncReview(val preview: DeviceSyncPreview, val token: String, val name: String, val address: String)

internal const val DeviceSyncNameLimit = 80
internal const val DeviceSyncAddressLimit = 64
internal const val DeviceSyncCodeLimit = 4096

internal class DeviceSyncSession(
    private val api: Api,
    private val scope: CoroutineScope,
    private val nowSeconds: () -> Long = { nowMillis() / 1000 },
) {
    private val refreshes = Channel<Unit>(Channel.CONFLATED)

    var status by mutableStateOf<DeviceSyncStatus?>(null)
        private set
    var statusError by mutableStateOf(false)
        private set
    var working by mutableStateOf<String?>(null)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    var note by mutableStateOf<String?>(null)
        private set
    var invitation by mutableStateOf<DeviceSyncInvitation?>(null)
        private set
    var review by mutableStateOf<DeviceSyncReview?>(null)
        private set

    fun refresh() {
        refreshes.trySend(Unit)
    }

    /** Keep one status request in flight; batch intervening notifications into one reread. */
    suspend fun observe() = coroutineScope {
        launch(start = CoroutineStart.UNDISPATCHED) {
            api.client.events.collect {
                if (it.type() == "devicesync.changed" || it.type() == "core.ready" ||
                    (it.type() == "people.changed" && status?.peers?.any { peer -> peer.contactEnabled } == true)
                ) refresh()
            }
        }
        refresh()
        for (refresh in refreshes) {
            try {
                val offered = invitation
                val current = request<DeviceSyncStatus>("devicesync.status")
                status = current
                statusError = false
                if (current.inviteActive == false && offered != null && invitation === offered) {
                    invitation = null
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                status = null
                statusError = true
            }
        }
    }

    fun createInvitation(name: String, address: String) {
        if (!deviceFieldsValid(name, address) || invitation != null || review != null) return
        perform("Creating invitation…", "Couldn’t create an invitation. Check the local network and address.") {
            val created = request<DeviceSyncInvitation>("devicesync.invite", buildJsonObject {
                put("name", name.trim())
                put("purpose", CombinedPurpose)
                if (address.isNotBlank()) put("address", address.trim())
            })
            check(created.expiresAt > nowSeconds() && created.purpose == CombinedPurpose)
            invitation = created
        }
    }

    fun previewInvitation(token: String, name: String, address: String) {
        val code = token.trim()
        if (!deviceFieldsValid(name, address) || invitation != null || review != null || working != null) return
        if (code.isEmpty() || code.length > DeviceSyncCodeLimit) {
            error = "This invitation code isn’t valid."
            return
        }
        perform("Checking invitation…", "This invitation couldn’t be verified. Ask the other device for a fresh code.") {
            val preview = request<DeviceSyncPreview>("devicesync.preview", buildJsonObject { put("invite", code) })
            check(preview.expiresAt > nowSeconds() && preview.purpose in setOf("", MessagesOnlyPurpose, CombinedPurpose))
            review = DeviceSyncReview(preview, code, name.trim(), address.trim())
        }
    }

    fun cancelReview() {
        if (working == null) review = null
    }

    fun confirmPairing(selected: DeviceSyncReview) {
        if (review !== selected) return
        if (selected.preview.expiresAt <= nowSeconds()) {
            expireReview(selected)
            return
        }
        perform("Pairing…", "Couldn’t pair. Check both devices are on the local network and use a fresh invitation if needed.") {
            request<DeviceSyncPairResult>("devicesync.pair", buildJsonObject {
                put("name", selected.name)
                put("invite", selected.token)
                if (selected.preview.purpose.isNotEmpty()) put("purpose", selected.preview.purpose)
                if (selected.address.isNotEmpty()) put("address", selected.address)
            })
            review = null
            note = "Devices paired."
        }
    }

    fun cancelInvitation() {
        if (invitation == null && status?.inviteActive != true) return
        perform("Cancelling invitation…", "Couldn’t cancel the invitation. It will expire automatically.") {
            val result = request<DeviceSyncAcknowledgement>("devicesync.cancel_invite")
            check(result.ok)
            invitation = null
        }
    }

    fun expireInvitation(selected: DeviceSyncInvitation) {
        if (invitation === selected) {
            invitation = null
            note = "Invitation expired."
        }
    }

    fun expireReview(selected: DeviceSyncReview) {
        if (review === selected) {
            review = null
            note = "Invitation expired. Ask the other device for a fresh code."
        }
    }

    fun openChat(peer: DeviceSyncPeer, profileId: String?, onOpen: (Long, String) -> Unit) {
        if (!peer.canMessage || status?.peers?.any { it.id == peer.id && it.canMessage } != true) return
        perform("Opening chat…", "This Mux chat couldn’t be opened in the current profile.") {
            val opened = request<MuxChatOpened>("muxchat.open", buildJsonObject {
                put("peer_id", peer.id)
                profileId?.let { put("profile_id", it) }
            })
            onOpen(opened.conversationId, opened.title)
        }
    }

    fun sync(peer: DeviceSyncPeer) = peerAction(peer, "devicesync.sync", "Requesting sync…",
        "Couldn’t request sync. Check that the other device is reachable.") { note = "Sync requested." }

    fun setContactSync(peer: DeviceSyncPeer, enabled: Boolean) {
        if (status?.peers?.any { it.id == peer.id && it.purpose == CombinedPurpose } != true) return
        perform("Updating contact sync…", "Couldn’t update contact sync. If Incognito is on, turn it off before enabling sync.") {
            val result = request<DeviceSyncAcknowledgement>("devicesync.contact_sync", buildJsonObject {
                put("peer_id", peer.id)
                put("contact_enabled", enabled)
            })
            check(result.ok)
        }
    }

    fun unpair(peer: DeviceSyncPeer) = peerAction(peer, "devicesync.unpair", "Removing device…",
        "Couldn’t remove this device. Try again.") { note = "Device removed." }

    private fun peerAction(peer: DeviceSyncPeer, method: String, progress: String, failure: String, onSuccess: () -> Unit) {
        if (status?.peers?.any { it.id == peer.id } != true) return
        perform(progress, failure) {
            val result = request<DeviceSyncAcknowledgement>(method, buildJsonObject { put("peer_id", peer.id) })
            check(result.ok)
            onSuccess()
        }
    }

    private suspend inline fun <reified T> request(
        method: String,
        params: JsonObject = JsonObject(emptyMap()),
    ): T {
        val result = api.client.request<T>(method, params)
        currentCoroutineContext().ensureActive()
        return result
    }

    private fun perform(progress: String, failure: String, action: suspend () -> Unit) {
        if (status?.enabled != true || working != null) return
        working = progress
        error = null
        note = null
        scope.launch {
            try {
                action()
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = when ((e as? CoreError)?.code) {
                    "device_sync_invalid_address" -> "Enter a reachable IP address for this device on your local network."
                    "device_sync_invalid_name" -> "Enter a name for this device."
                    "device_sync_unavailable", "device_sync_paused" -> "Device Sync is unavailable right now."
                    "device_sync_peer_limit" -> "Remove a paired device before adding another."
                    "device_sync_busy" -> "Device Sync is already working. Try again shortly."
                    else -> failure
                }
            } finally {
                working = null
                refresh()
            }
        }
    }
}

internal fun deviceFieldsValid(name: String, address: String): Boolean =
    name.isNotBlank() && name.trim().length <= DeviceSyncNameLimit && address.trim().length <= DeviceSyncAddressLimit
