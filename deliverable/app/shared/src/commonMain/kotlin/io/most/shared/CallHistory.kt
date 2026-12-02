package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.put

// The phone's call history (phone.md): the platform reads it; shared screens offer the opt-in, show
// call rows in timelines and open the dialer for Call back.

/** Whether the phone's call history is used. */
enum class CallHistoryAccess { Unavailable, NotGranted, Restricted, On }

/** The platform's side of the call history. Android sets it at start; elsewhere it stays unavailable. */
object CallHistoryHook {
    val access = MutableStateFlow(CallHistoryAccess.Unavailable)

    /** Asks for READ_CALL_LOG and, once granted, syncs. Called only from a "Use phone call history" tap. */
    var request: (() -> Unit)? = null

    /** Opens the app's system settings page, for "Allow restricted settings". */
    var openAppSettings: (() -> Unit)? = null
}

suspend fun Api.callHistoryNotifyMissed(): Boolean =
    ((client.call("calllog.state") as? JsonObject)?.get("notify_missed") as? JsonPrimitive)?.booleanOrNull == true

suspend fun Api.setCallHistoryNotifyMissed(on: Boolean) {
    client.call("calllog.set_notify", buildJsonObject { put("on", on) })
}

/** Whether ringing calls raise the incoming-call alert at all (chat-networks.md "Incoming calls"). */
suspend fun Api.callAlerts(): Boolean =
    ((client.call("calls.settings") as? JsonObject)?.get("alerts") as? JsonPrimitive)?.booleanOrNull != false

suspend fun Api.setCallAlerts(on: Boolean) {
    client.call("calls.set_settings", buildJsonObject { put("alerts", on) })
}

/** Turns one account's incoming-call alerts on or off. */
suspend fun Api.setAccountCallAlerts(accountId: String, on: Boolean) {
    client.call("account.set_prefs", buildJsonObject { put("account_id", accountId); put("call_alerts", on) })
}

/** Whether the account's network can ring, so its settings offer Incoming calls (networks.md). */
fun accountCanRing(acc: Account): Boolean = networkSpec(acc.network)?.incomingCalls?.supported == true

/** Whether the Accounts Phone card has something to offer before or besides its account. */
fun callHistoryPromptShown(access: CallHistoryAccess): Boolean =
    access == CallHistoryAccess.NotGranted || access == CallHistoryAccess.Restricted

/**
 * The call history's prompt inside the Accounts Phone card: "Use phone call history" while not
 * granted, and the restricted-settings steps when Android blocked the permission (phone.md "Access").
 */
@Composable
fun CallHistoryPrompt(modifier: Modifier = Modifier) {
    val access by CallHistoryHook.access.collectAsState()
    if (!callHistoryPromptShown(access)) return
    Column(modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
        if (access == CallHistoryAccess.Restricted) {
            Text(
                "Android blocked call history access for mux, because it was not installed from a store. To allow it:\n" +
                    "1. Tap Open app settings.\n" +
                    "2. Tap ⋮ at the top right, then Allow restricted settings, and confirm.\n" +
                    "3. Tap Permissions → Call logs → Allow.\n" +
                    "4. Come back here.",
                style = MaterialTheme.typography.bodySmall,
            )
            Row {
                Button(onClick = { CallHistoryHook.openAppSettings?.invoke() }, modifier = Modifier.padding(top = 6.dp, end = 8.dp)) {
                    Text("Open app settings")
                }
                TextButton(onClick = { CallHistoryHook.request?.invoke() }, modifier = Modifier.padding(top = 6.dp)) { Text("Try again") }
            }
        } else {
            Text("See who called and when in each person's timeline, beside their chats. The call history stays on this phone.",
                style = MaterialTheme.typography.bodySmall)
            Button(onClick = { CallHistoryHook.request?.invoke() }, modifier = Modifier.padding(top = 6.dp)) {
                Text("Use phone call history")
            }
        }
    }
}

/** Opens the phone's dialer with a number filled in; it never places the call (phone.md). */
@Composable
expect fun rememberDialer(): ((String) -> Unit)?

/** Opens the system's blocked-number settings when the current user can manage them. */
@Composable
internal expect fun rememberBlockedNumbersSettings(): (() -> Boolean)?

private fun JsonObject.str(key: String) = (this[key] as? JsonPrimitive)?.content.orEmpty()

/** The parts of a call item a row needs, from its payload. */
data class CallRowInfo(val state: String, val direction: String, val video: Boolean, val durationSec: Int, val number: String)

fun callRowInfo(item: Item): CallRowInfo {
    val p = item.payload as? JsonObject
    val action = p?.get("com.beeper.action_message") as? JsonObject
    return CallRowInfo(
        // Call items stored before the core wrote most.call_state keep their state in the summary
        // (localmx CallSummary): "Missed …", "Declined …", "Incoming …".
        state = p?.str("most.call_state").orEmpty().ifBlank {
            when {
                item.summary.startsWith("Missed") -> "missed"
                item.summary.startsWith("Declined") -> "rejected"
                item.summary.startsWith("Incoming") -> "ringing"
                else -> ""
            }
        },
        direction = p?.str("most.call_direction").orEmpty().ifBlank { if (item.fromMe) "outgoing" else "incoming" },
        video = action?.str("call_type") == "video",
        durationSec = (p?.get("most.call_duration") as? JsonPrimitive)?.intOrNull ?: 0,
        number = p?.str("most.call_number").orEmpty(),
    )
}

/** Whether a call state reads as missed: shown in the error colour, here and in the hub. */
fun callMissed(state: String): Boolean = state == "missed" || state == "rejected" || state == "blocked"

/** A call's direction arrow: ↗ for an outgoing call, ↙ for an incoming or missed one. */
fun callArrow(state: String, direction: String): String =
    if (!callMissed(state) && direction == "outgoing") "↗︎" else "↙︎"

/** A call's length for a preview: "45 s", "4 min", "1 h 5 min". */
fun callDuration(seconds: Int): String = when {
    seconds < 60 -> "$seconds s"
    seconds < 3600 -> "${((seconds + 30) / 60).coerceAtLeast(1)} min"
    else -> {
        val minutes = (seconds + 30) / 60
        if (minutes % 60 == 0) "${minutes / 60} h" else "${minutes / 60} h ${minutes % 60} min"
    }
}

/** A hub row's preview of a call (views.md "Hub list"): the mark's arrow and glyph, its text, and whether it is missed. */
data class CallPreviewLine(val arrow: String, val video: Boolean, val missed: Boolean, val text: String)

fun callPreviewLine(call: CallPreview, network: String = ""): CallPreviewLine {
    // With the row's network, the line names it as the timeline does: "Missed WhatsApp video call".
    val where = when (network) {
        "" -> ""
        PhoneNetwork -> "phone "
        else -> networkLabel(network) + " "
    }
    val kind = if (call.video) "video call" else if (where.isNotEmpty() && network != PhoneNetwork) "voice call" else "call"
    val what = where + kind
    val text = when (call.state) {
        "missed" -> "Missed $what"
        "rejected" -> "Declined $what"
        "blocked" -> "Blocked $what"
        "voicemail" -> "Voicemail"
        "group" -> (if (where.isEmpty()) "Group call" else where + "group call") +
            (if (call.durationSec > 0) " · " + callDuration(call.durationSec) else "")
        else -> (if (call.direction == "outgoing") "Outgoing $what" else "Incoming $what") +
            (if (call.durationSec > 0) " · " + callDuration(call.durationSec) else "")
    }
    return CallPreviewLine(callArrow(call.state, call.direction), call.video, callMissed(call.state), text)
}

/**
 * A timeline call row's text (views.md "Bubbles"): the state, the network and the kind, then the
 * time for a missed call or the length when known, then the account when the user has several on
 * that network. "Missed WhatsApp video call · 2 min ago", "Incoming Messenger voice call · 4 min ·
 * Work", "Outgoing phone call · 45 s".
 */
fun callRowText(info: CallRowInfo, network: String, account: String?, ago: String): String {
    val phone = network == PhoneNetwork
    val kind = when {
        info.video -> "video call"
        phone -> "call"
        else -> "voice call"
    }
    val what = (if (phone) "phone" else networkLabel(network)) + " " + kind
    val head = when (info.state) {
        "missed" -> "Missed $what"
        "rejected" -> "Declined $what"
        "blocked" -> "Blocked $what"
        "voicemail" -> "Voicemail · ${if (phone) "phone" else networkLabel(network)}"
        "ringing" -> "Incoming $what"
        "group" -> (if (phone) "Phone" else networkLabel(network)) + " group call"
        else -> (if (info.direction == "outgoing") "Outgoing " else "Incoming ") + what
    }
    val detail = when {
        callMissed(info.state) -> ago
        info.durationSec > 0 -> callDuration(info.durationSec)
        else -> ""
    }
    return listOf(head, detail, account.orEmpty()).filter { it.isNotBlank() }.joinToString(" · ")
}

/**
 * A call's mark, the same in timelines and hub previews: the direction arrow and a phone or video
 * glyph, in the error colour for a missed call.
 */
@Composable
fun CallMark(arrow: String, video: Boolean, missed: Boolean, size: Int = 14) {
    val tint = if (missed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(arrow, color = tint, style = MaterialTheme.typography.bodyMedium)
        Icon(if (video) Glyphs.Video else Glyphs.Phone, contentDescription = null, tint = tint, modifier = Modifier.size(size.dp))
    }
}

/**
 * A call in a timeline, as a compact row rather than a bubble (views.md "Bubbles"): its direction
 * and state, with the time for a missed call and the duration for others. A phone call offers Call
 * back, which opens the dialer.
 */
@Composable
fun CallRow(item: Item, network: String) {
    val info = remember(item.id) { callRowInfo(item) }
    val account = accountLabel(LocalAccounts.current, item.accountId)
    val dial = rememberDialer()
    var ask by remember { mutableStateOf(false) }
    val canCallBack = network == "androidcalllog" && info.number.isNotBlank() && dial != null
    val missed = callMissed(info.state)
    val text = callRowText(info, network, account, friendlyTime(item.ts, MinuteClock.now))
    Row(
        Modifier.fillMaxWidth().then(if (canCallBack) Modifier.clickable { ask = true } else Modifier).padding(vertical = 6.dp, horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        CallMark(callArrow(info.state, info.direction), info.video, missed)
        Spacer(Modifier.width(6.dp))
        // The network's mark, so a call says where it came from in a merged person thread.
        NetworkIcon(network, 14)
        Spacer(Modifier.width(6.dp))
        Text(text, style = MaterialTheme.typography.bodySmall, fontWeight = if (missed) FontWeight.SemiBold else FontWeight.Normal,
            color = if (missed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (ask && dial != null) {
        val manageBlockedNumbers = rememberBlockedNumbersSettings()
        var settingsError by remember { mutableStateOf(false) }
        AlertDialog(
            onDismissRequest = { ask = false },
            title = { Text(if (manageBlockedNumbers != null) "Phone call" else "Call back?") },
            text = {
                Column {
                    Text("${info.number} opens in your phone's dialer, where you place the call.")
                    if (manageBlockedNumbers != null) {
                        TextButton(
                            modifier = Modifier.padding(top = 8.dp),
                            onClick = {
                                if (manageBlockedNumbers()) ask = false else settingsError = true
                            },
                        ) { Text("Manage blocked numbers") }
                    }
                    if (settingsError) Text("Couldn't open Android's blocked numbers.",
                        color = MaterialTheme.colorScheme.error)
                }
            },
            confirmButton = { TextButton(onClick = { ask = false; dial(info.number) }) { Text("Call back") } },
            dismissButton = { OutlinedButton(onClick = { ask = false }) { Text("Cancel") } },
        )
    }
}
