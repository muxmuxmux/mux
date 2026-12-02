package io.most.app

// Adapted from Fossify Phone's CallManager and CallService (https://github.com/FossifyOrg/Phone,
// GPL-3.0-only; its CallManager credits Chooloo/call_manage). See deliverable/NOTICE.

import android.annotation.SuppressLint
import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.ContactsContract
import android.telecom.Call
import android.telecom.CallAudioState
import android.telecom.InCallService
import android.telecom.TelecomManager
import android.telecom.VideoProfile
import io.most.shared.AudioRouteUi
import io.most.shared.CallPhase
import io.most.shared.CallUi
import io.most.shared.InCallUi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import java.util.concurrent.ConcurrentHashMap

/**
 * The cellular calls Telecom hands mux while it is the phone app (phone.md "In-call screen"). It
 * only acts on a call when the user taps a button on the in-call screen or its notification.
 */
object CellularCalls {
    @SuppressLint("StaticFieldLeak")
    @Volatile var service: InCallService? = null

    private val calls = mutableListOf<Call>()
    private val names = ConcurrentHashMap<String, String>()
    private val _ui = MutableStateFlow(InCallUi())
    val ui: StateFlow<InCallUi> = _ui
    private val main = Handler(Looper.getMainLooper())
    private const val DTMF_MS = 150L

    private val callback = object : Call.Callback() {
        override fun onStateChanged(call: Call, state: Int) = publish()
        override fun onDetailsChanged(call: Call, details: Call.Details) = publish()
        override fun onConferenceableCallsChanged(call: Call, conferenceableCalls: MutableList<Call>) = publish()
        override fun onChildrenChanged(call: Call, children: MutableList<Call>) = publish()
    }

    fun onCallAdded(context: Context, call: Call) {
        synchronized(calls) { calls += call }
        call.registerCallback(callback)
        lookUpName(context, number(call))
        publish()
    }

    fun onCallRemoved(call: Call) {
        call.unregisterCallback(callback)
        synchronized(calls) { calls -= call }
        publish()
    }

    fun onAudioStateChanged() = publish()

    fun current(): List<Call> = synchronized(calls) { calls.filter { it.stateCompat() != Call.STATE_DISCONNECTED } }

    fun byId(id: String): Call? = current().firstOrNull { callId(it) == id }
        ?: current().flatMap { it.children }.firstOrNull { callId(it) == id }

    /** The top-level calls: a conference's children are shown under it, not beside it. */
    private fun topLevel(): List<Call> = current().filter { it.parent == null }

    /** The primary call and the other one, following Fossify's ordering of two calls. */
    fun pair(): Pair<Call?, Call?> {
        val top = topLevel()
        if (top.size <= 1) return top.firstOrNull() to null
        val ringing = top.firstOrNull { it.stateCompat() == Call.STATE_RINGING }
        val active = top.firstOrNull { it.stateCompat() == Call.STATE_ACTIVE }
        val dialing = top.firstOrNull { it.stateCompat() in setOf(Call.STATE_DIALING, Call.STATE_CONNECTING, Call.STATE_PULLING_CALL) }
        val held = top.firstOrNull { it.stateCompat() == Call.STATE_HOLDING }
        return when {
            ringing != null -> (active ?: dialing ?: held ?: top.first { it != ringing }) to ringing
            dialing != null -> dialing to (active ?: held ?: top.first { it != dialing })
            active != null -> active to (held ?: top.first { it != active })
            else -> top[0] to top[1]
        }
    }

    private fun publish() {
        val (primary, other) = pair()
        val audio = service?.callAudioState
        val routes = audio?.let { a -> routeMap.filter { (mask, _) -> a.supportedRouteMask and mask == mask }.map { it.value } }.orEmpty()
        val canMerge = primary != null && (primary.conferenceableCalls.isNotEmpty() ||
            primary.details.can(Call.Details.CAPABILITY_MERGE_CONFERENCE))
        val canSwap = (other != null && other.stateCompat() == Call.STATE_HOLDING) ||
            primary?.details?.can(Call.Details.CAPABILITY_SWAP_CONFERENCE) == true
        _ui.value = InCallUi(
            primary = primary?.let(::toUi),
            secondary = other?.let(::toUi),
            muted = audio?.isMuted == true,
            route = audio?.route?.let(routeMap::get) ?: AudioRouteUi.Earpiece,
            routes = routes,
            canMerge = canMerge,
            canSwap = canSwap,
        )
    }

    private val routeMap = linkedMapOf(
        CallAudioState.ROUTE_EARPIECE to AudioRouteUi.Earpiece,
        CallAudioState.ROUTE_SPEAKER to AudioRouteUi.Speaker,
        CallAudioState.ROUTE_WIRED_HEADSET to AudioRouteUi.Wired,
        CallAudioState.ROUTE_BLUETOOTH to AudioRouteUi.Bluetooth,
    )

    private fun toUi(call: Call): CallUi {
        val num = number(call)
        val d = call.details
        val connectTime = d.connectTimeMillis.takeIf { it > 0 }
        return CallUi(
            id = callId(call),
            name = d.contactDisplayName?.takeIf { it.isNotBlank() } ?: names[num].orEmpty().ifBlank { d.callerDisplayName.orEmpty() },
            number = num,
            phase = when (call.stateCompat()) {
                Call.STATE_RINGING, Call.STATE_NEW -> CallPhase.Ringing
                Call.STATE_DIALING, Call.STATE_SELECT_PHONE_ACCOUNT, Call.STATE_PULLING_CALL -> CallPhase.Dialing
                Call.STATE_CONNECTING -> CallPhase.Connecting
                Call.STATE_ACTIVE -> CallPhase.Active
                Call.STATE_HOLDING -> CallPhase.Holding
                Call.STATE_DISCONNECTING -> CallPhase.Disconnecting
                else -> CallPhase.Ended
            },
            connectedAt = connectTime,
            sim = simLabel(call),
            conference = d.hasProperty(Call.Details.PROPERTY_CONFERENCE),
            children = call.children.map(::toUi),
            canHold = d.can(Call.Details.CAPABILITY_HOLD) || d.can(Call.Details.CAPABILITY_SUPPORT_HOLD),
            canSplit = d.can(Call.Details.CAPABILITY_SEPARATE_FROM_CONFERENCE),
            canDisconnectChild = d.can(Call.Details.CAPABILITY_DISCONNECT_FROM_CONFERENCE),
        )
    }

    /** The SIM's label, only when the phone has several call-capable SIMs. */
    private fun simLabel(call: Call): String {
        val svc = service ?: return ""
        val handle = call.details.accountHandle ?: return ""
        return runCatching {
            val tm = svc.getSystemService(TelecomManager::class.java)
            if (tm.callCapablePhoneAccounts.size < 2) "" else tm.getPhoneAccount(handle)?.label?.toString().orEmpty()
        }.getOrDefault("")
    }

    /** The front call's number and when it began, for its live transcript. */
    fun primaryNumberAndStart(): Pair<String, Long>? = pair().first?.let { number(it) to it.details.creationTimeMillis }

    fun callId(call: Call): String = System.identityHashCode(call).toString()

    fun number(call: Call): String = call.details.handle?.schemeSpecificPart.orEmpty()

    /** The name on the phone's contact card for [number], if contacts may be read. */
    private fun lookUpName(context: Context, number: String) {
        if (number.isBlank() || names.containsKey(number)) return
        Thread {
            val name = runCatching {
                val uri = Uri.withAppendedPath(ContactsContract.PhoneLookup.CONTENT_FILTER_URI, Uri.encode(number))
                context.contentResolver.query(uri, arrayOf(ContactsContract.PhoneLookup.DISPLAY_NAME), null, null, null)?.use {
                    if (it.moveToFirst()) it.getString(0) else null
                }
            }.getOrNull()
            if (!name.isNullOrBlank()) {
                names[number] = name
                main.post { publish() }
            }
        }.start()
    }

    // The actions, each from a user's tap.

    fun answer(id: String) { byId(id)?.answer(VideoProfile.STATE_AUDIO_ONLY) }

    fun decline(id: String) {
        val call = byId(id) ?: return
        if (call.stateCompat() == Call.STATE_RINGING) call.reject(false, null) else call.disconnect()
    }

    fun end(id: String) {
        val call = byId(id) ?: return
        if (call.stateCompat() == Call.STATE_RINGING) call.reject(false, null) else call.disconnect()
    }

    fun hold(id: String, on: Boolean) { byId(id)?.let { if (on) it.hold() else it.unhold() } }

    fun mute(on: Boolean) { service?.setMuted(on) }

    fun route(r: AudioRouteUi) {
        val mask = routeMap.entries.firstOrNull { it.value == r }?.key ?: return
        service?.setAudioRoute(mask)
    }

    fun dtmf(key: Char) {
        val call = pair().first ?: return
        call.playDtmfTone(key)
        main.postDelayed({ call.stopDtmfTone() }, DTMF_MS)
    }

    fun merge() {
        val call = pair().first ?: return
        val other = call.conferenceableCalls.firstOrNull()
        if (other != null) call.conference(other)
        else if (call.details.can(Call.Details.CAPABILITY_MERGE_CONFERENCE)) call.mergeConference()
    }

    fun swap() {
        val (primary, other) = pair()
        if (primary?.details?.can(Call.Details.CAPABILITY_SWAP_CONFERENCE) == true) primary.swapConference()
        else if (other?.stateCompat() == Call.STATE_HOLDING) other.unhold()
    }

    fun split(childId: String) { byId(childId)?.splitFromConference() }

    fun holdAndAnswer(waitingId: String) {
        // Answering a waiting call holds the active one where the network allows it.
        pair().first?.takeIf { it.details.can(Call.Details.CAPABILITY_HOLD) }?.hold()
        answer(waitingId)
    }

    fun endAndAnswer(waitingId: String) {
        pair().first?.disconnect()
        answer(waitingId)
    }

    private fun Call.stateCompat(): Int = if (android.os.Build.VERSION.SDK_INT >= 31) details.state else @Suppress("DEPRECATION") state
}
