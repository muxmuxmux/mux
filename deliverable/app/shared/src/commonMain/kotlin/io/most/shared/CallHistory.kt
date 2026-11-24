package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Card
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

/**
 * The Accounts card for the call history: "Use phone call history" while not granted, and the
 * restricted-settings steps when Android blocked the permission (phone.md "Access").
 */
@Composable
fun CallHistoryCard(modifier: Modifier = Modifier) {
    val access by CallHistoryHook.access.collectAsState()
    if (access == CallHistoryAccess.Unavailable || access == CallHistoryAccess.On) return
    Card(modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
        Column(Modifier.padding(12.dp)) {
            Text("Phone call history", style = MaterialTheme.typography.titleSmall)
            if (access == CallHistoryAccess.Restricted) {
                Text(
                    "Android blocked call history access for most, because it was not installed from a store. To allow it:\n" +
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
}

/** Opens the phone's dialer with a number filled in; it never places the call (phone.md). */
@Composable
expect fun rememberDialer(): ((String) -> Unit)?

private fun JsonObject.str(key: String) = (this[key] as? JsonPrimitive)?.content.orEmpty()

/** The parts of a call item a row needs, from its payload. */
data class CallRowInfo(val state: String, val direction: String, val video: Boolean, val durationSec: Int, val number: String)

fun callRowInfo(item: Item): CallRowInfo {
    val p = item.payload as? JsonObject
    val action = p?.get("com.beeper.action_message") as? JsonObject
    return CallRowInfo(
        state = p?.str("most.call_state").orEmpty(),
        direction = p?.str("most.call_direction").orEmpty().ifBlank { if (item.fromMe) "outgoing" else "incoming" },
        video = action?.str("call_type") == "video",
        durationSec = (p?.get("most.call_duration") as? JsonPrimitive)?.intOrNull ?: 0,
        number = p?.str("most.call_number").orEmpty(),
    )
}

/**
 * A call in a timeline, as a compact row rather than a bubble (views.md "Bubbles"): its direction
 * and state, with the time for a missed call and the duration for others. A phone call offers Call
 * back, which opens the dialer.
 */
@Composable
fun CallRow(item: Item, network: String) {
    val info = remember(item.id) { callRowInfo(item) }
    val dial = rememberDialer()
    var ask by remember { mutableStateOf(false) }
    val canCallBack = network == "androidcalllog" && info.number.isNotBlank() && dial != null
    val missed = info.state == "missed" || info.state == "rejected" || info.state == "blocked"
    val arrow = when {
        missed -> "↙︎"
        info.direction == "outgoing" -> "↗︎"
        else -> "↙︎"
    }
    val text = when {
        info.state == "missed" -> item.summary.ifBlank { "Missed call" } + " · " + friendlyTime(item.ts, MinuteClock.now)
        else -> item.summary.ifBlank { "Call" }
    }
    Row(
        Modifier.fillMaxWidth().then(if (canCallBack) Modifier.clickable { ask = true } else Modifier).padding(vertical = 6.dp, horizontal = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(arrow, color = if (missed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        Spacer(Modifier.width(8.dp))
        Text(text, style = MaterialTheme.typography.bodySmall, fontWeight = if (missed) FontWeight.SemiBold else FontWeight.Normal,
            color = if (missed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
    }
    if (ask && dial != null) {
        AlertDialog(
            onDismissRequest = { ask = false },
            title = { Text("Call back?") },
            text = { Text("${info.number} opens in your phone's dialer, where you place the call.") },
            confirmButton = { TextButton(onClick = { ask = false; dial(info.number) }) { Text("Call back") } },
            dismissButton = { OutlinedButton(onClick = { ask = false }) { Text("Cancel") } },
        )
    }
}
