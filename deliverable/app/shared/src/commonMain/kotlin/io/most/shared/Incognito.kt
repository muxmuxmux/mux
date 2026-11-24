package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// The receipt policy in the UI (chat-networks.md "Incognito", views.md "Incognito"): the hub's quick
// toggle, the chat banner, the per-chat choice and the Incognito settings page.

/** The receipt policy as the UI last saw it. */
data class Privacy(
    val incognito: Boolean = false,
    /** The mode the toggle turns on: "never" (Incognito) or "manual". */
    val chosenMode: String = "never",
    val sendTyping: Boolean = true,
    val networkModes: Map<String, String> = emptyMap(),
    val banner: Boolean = true,
    /** Fetch link previews for links without one (chat-networks.md "Link previews"). */
    val linkPreviews: Boolean = false,
    /** One-time codes are shown with Copy (views.md "One-time codes"). */
    val otpCodes: Boolean = true,
    /** One-time codes are copied automatically. */
    val otpAutoCopy: Boolean = false,
)

private fun privacyOf(o: JsonObject?): Privacy {
    fun str(k: String) = (o?.get(k) as? JsonPrimitive)?.content
    val nets = (o?.get("network_receipt_modes") as? JsonObject)?.mapValues { (it.value as? JsonPrimitive)?.content.orEmpty() }.orEmpty()
    return Privacy(str("incognito") == "true", str("receipt_mode") ?: "never", str("send_typing") != "false", nets,
        str("receipt_banner") != "false", str("link_previews") == "true", str("otp_codes") != "false", str("otp_auto_copy") == "true")
}

object IncognitoState {
    var privacy by mutableStateOf(Privacy())
    /** Bumped on every change, so screens reload their chats' receipt modes. */
    var revision by mutableIntStateOf(0)
    val on: Boolean get() = privacy.incognito
    /** The Incognito page is open as a dialog. */
    var pageOpen by mutableStateOf(false)
}

suspend fun Api.privacy(): Privacy = privacyOf(client.call("settings.get") as? JsonObject)

suspend fun Api.setPrivacy(
    incognito: Boolean? = null, mode: String? = null, sendTyping: Boolean? = null, banner: Boolean? = null,
    networkModes: Map<String, String>? = null, linkPreviews: Boolean? = null,
    otpCodes: Boolean? = null, otpAutoCopy: Boolean? = null,
): Privacy = privacyOf(client.call("settings.set_privacy", buildJsonObject {
    incognito?.let { put("incognito", it) }
    mode?.let { put("receipt_mode", it) }
    sendTyping?.let { put("send_typing", it) }
    banner?.let { put("receipt_banner", it) }
    linkPreviews?.let { put("link_previews", it) }
    otpCodes?.let { put("otp_codes", it) }
    otpAutoCopy?.let { put("otp_auto_copy", it) }
    networkModes?.let { m -> put("network_receipt_modes", buildJsonObject { m.forEach { (k, v) -> put(k, v) } }) }
}) as? JsonObject)

/** Marks a chat read because it was opened: the receipt policy decides what that does. */
suspend fun Api.markReadOnOpen(conversationId: Long) {
    client.call("channel.mark_read", buildJsonObject { put("conversation_id", conversationId); put("auto", true) })
}

/** The user's Mark as read: marks it read, and sends the receipt unless the chat's mode is Incognito. */
suspend fun Api.markReadNow(conversationId: Long) {
    client.call("channel.mark_read", buildJsonObject { put("conversation_id", conversationId); put("auto", false) })
}

/** Sends a read receipt for this chat now, whatever the mode (an explicit tap). */
suspend fun Api.sendReceiptNow(conversationId: Long) {
    client.call("channel.send_receipt", buildJsonObject { put("conversation_id", conversationId) })
}

/** A chat's own receipt choice: "", "always" or "never". */
suspend fun Api.setChatReceipts(conversationId: Long, value: String) {
    client.call("chat.set_receipts", buildJsonObject { put("conversation_id", conversationId); put("value", value) })
}

/** Keeps [IncognitoState] in step with the core: loads it once and follows settings events. */
@Composable
fun IncognitoSync(api: Api) {
    LaunchedEffect(api) {
        try { IncognitoState.privacy = api.privacy() } catch (e: Exception) { e.rethrowCancellation() }
        api.client.events.collect { evt ->
            if (evt.type() == "settings.changed") {
                IncognitoState.privacy = privacyOf(evt["settings"] as? JsonObject)
                IncognitoState.revision++
            }
        }
    }
}

private fun modeName(mode: String) = when (mode) {
    "manual" -> "Manual"
    "never" -> "Incognito"
    else -> "Normal"
}

/** The hub overflow menu's quick toggle between the chosen mode and Normal (views.md "Top bar"). */
@Composable
fun IncognitoMenuItem(api: Api, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    val p = IncognitoState.privacy
    DropdownMenuItem(
        text = {
            Column {
                Text(if (p.chosenMode == "manual") "Incognito: Manual read" else "Incognito")
                Text(if (p.chosenMode == "manual") "Chats stay unread until Mark as read. WhatsApp still marks read when you send."
                    else "No read receipts or typing. WhatsApp still marks read when you send.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        trailingIcon = { if (p.incognito) Text("✓") },
        onClick = {
            onDone()
            val want = !p.incognito
            scope.launch { try { IncognitoState.privacy = api.setPrivacy(incognito = want) } catch (e: Exception) { e.rethrowCancellation() } }
        },
    )
}

/** The Incognito page as a full-screen dialog, opened from Settings' Privacy section. */
@Composable
fun IncognitoSettingsDialog(api: Api) {
    if (!IncognitoState.pageOpen) return
    val networks by androidx.compose.runtime.produceState(emptyList<String>()) {
        value = try { api.accounts().filter { it.kind == "chat" }.map { it.network }.distinct() } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    androidx.compose.ui.window.Dialog(onDismissRequest = { IncognitoState.pageOpen = false },
        properties = androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false)) {
        androidx.compose.material3.Surface(Modifier.fillMaxSize()) {
            IncognitoSettingsScreen(api, networks, onBack = { IncognitoState.pageOpen = false })
        }
    }
}

/** The small label in the hub's top bar while the toggle is on. */
@Composable
fun IncognitoBadge(api: Api) {
    IncognitoSync(api)
    val p = IncognitoState.privacy
    if (!p.incognito) return
    Text(if (p.chosenMode == "manual") "Manual" else "Incognito", style = MaterialTheme.typography.labelSmall,
        color = MaterialTheme.colorScheme.onSecondaryContainer,
        modifier = Modifier.padding(horizontal = 4.dp).clip(RoundedCornerShape(8.dp))
            .background(MaterialTheme.colorScheme.secondaryContainer).padding(horizontal = 6.dp, vertical = 2.dp))
}

/**
 * The receipts banner above a composer (views.md "Message bubbles"), for chats in Incognito or
 * Manual mode. [chats] are the conversations it acts on with their unread counts; [featuresOf] gives
 * each one's receipt mode.
 */
@Composable
fun ReceiptBanner(api: Api, chats: List<Pair<Long, Int>>, featuresOf: (Long) -> ChatFeatures, onError: (String?) -> Unit = {}) {
    IncognitoSync(api)
    val scope = rememberCoroutineScope()
    val modes = chats.map { (id, unread) -> Triple(id, unread, featuresOf(id)) }
    if (modes.isEmpty() || modes.none { it.third.receiptBanner }) return
    val manual = modes.filter { it.third.receiptMode == "manual" }
    val never = modes.filter { it.third.receiptMode == "never" }
    val unread = manual.sumOf { it.second }
    if (manual.isEmpty() && never.isEmpty()) return
    // The outcome of the last Send read receipt tap: a success shows for a few seconds, an error until
    // the next tap or another chat.
    var sending by remember { mutableStateOf(false) }
    var outcome by remember(chats.map { it.first }) { mutableStateOf<ReceiptOutcome?>(null) }
    LaunchedEffect(outcome) {
        if (outcome?.ok == true) {
            kotlinx.coroutines.delay(4000)
            outcome = null
        }
    }
    Column(Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 2.dp).clip(RoundedCornerShape(10.dp))
        .background(MaterialTheme.colorScheme.surfaceVariant).padding(start = 10.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(if (manual.isNotEmpty()) (if (unread > 0) "Manual read · $unread unread" else "Manual read") else "Receipts off",
                style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            if (manual.isNotEmpty() && unread > 0) {
                TextButton(onClick = { scope.launch { onError(runAction { manual.forEach { api.markReadNow(it.first) } }) } }) { Text("Mark as read") }
            } else {
                TextButton(enabled = !sending && outcome?.ok != true, onClick = {
                    scope.launch {
                        sending = true
                        outcome = sendReceipts(api, modes.map { it.first })
                        sending = false
                    }
                }) { Text(if (sending) "Sending…" else if (outcome?.ok == true) "Sent" else "Send read receipt") }
            }
        }
        outcome?.let { o ->
            Text(o.text, style = MaterialTheme.typography.bodySmall,
                color = if (o.ok) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error,
                modifier = Modifier.padding(end = 10.dp, bottom = 6.dp))
        }
    }
}

/** What the banner says after Send read receipt: [ok] when every chat's receipt went out. */
class ReceiptOutcome(val ok: Boolean, val text: String)

/** Sends the explicit receipt to each chat and sums up the outcome for the banner. */
suspend fun sendReceipts(api: Api, conversationIds: List<Long>): ReceiptOutcome {
    val errors = conversationIds.mapNotNull { runAction { api.sendReceiptNow(it) } }
    return when {
        errors.isEmpty() -> ReceiptOutcome(true, "Read receipt sent")
        errors.size == conversationIds.size -> ReceiptOutcome(false, "Read receipt not sent: ${errors.first()}")
        else -> ReceiptOutcome(false, "Read receipt sent to ${conversationIds.size - errors.size} of ${conversationIds.size} chats: ${errors.first()}")
    }
}

/** The chat menu's "Read receipts here" choice (views.md "Typing and read receipts"). */
@Composable
fun ChatReceiptsMenuItem(api: Api, conversationId: Long, features: ChatFeatures, dismiss: () -> Unit, onError: (String?) -> Unit = {}) {
    val scope = rememberCoroutineScope()
    var open by remember { mutableStateOf(false) }
    val label = when (features.receiptOverride) {
        "always" -> "Always send"
        "never" -> "Never send"
        else -> "Follow settings"
    }
    DropdownMenuItem(text = { Text("Read receipts here: $label") }, onClick = { open = true })
    DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
        for ((value, name) in listOf("" to "Follow settings", "always" to "Always send receipts here", "never" to "Never send receipts here")) {
            DropdownMenuItem(text = { Text(name) }, trailingIcon = { if (features.receiptOverride == value) Text("✓") }, onClick = {
                open = false
                dismiss()
                scope.launch { onError(runAction { api.setChatReceipts(conversationId, value) }) }
            })
        }
    }
}

/** What a network reveals whatever the mode (chat-networks.md "Incognito"). */
fun networkReceiptNote(network: String): String = when (network) {
    "whatsapp", "signal", "instagram" -> "Marks the chat read whenever you send anything in it."
    "messenger" -> "Marks end-to-end encrypted chats read when you send in them."
    "telegram" -> "Shows you online and your last seen while most is connected."
    "gmessages", "matrix" -> "Reads go only through receipts, so every mode covers it."
    else -> "Follows the mode."
}

/**
 * The Incognito page (views.md "Incognito") for Settings' Privacy section: the receipt mode, the
 * typing switch, per-network modes and the banner switch. [networks] are the connected networks.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun IncognitoSettingsScreen(api: Api, networks: List<String>, onBack: () -> Unit) {
    IncognitoSync(api)
    val scope = rememberCoroutineScope()
    var error by remember { mutableStateOf<String?>(null) }
    val p = IncognitoState.privacy
    fun save(block: suspend () -> Privacy) {
        scope.launch {
            try { IncognitoState.privacy = block(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
        }
    }
    val current = if (!p.incognito) "normal" else p.chosenMode
    Scaffold(topBar = { TopAppBar(title = { Text("Incognito") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } }) }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp)) {
            Text("Read receipts", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, modifier = Modifier.padding(top = 12.dp))
            for ((mode, name, what) in listOf(
                Triple("normal", "Normal", "Opening a chat marks it read and sends the read receipt."),
                Triple("never", "Incognito", "Never send read receipts or typing. Chats are marked read on this device only."),
                Triple("manual", "Manual", "Opening a chat leaves it unread. Mark as read marks it read and sends the receipt."),
            )) {
                Row(Modifier.fillMaxWidth().clickable { save { api.setPrivacy(mode = mode) } }.padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    RadioButton(selected = current == mode, onClick = { save { api.setPrivacy(mode = mode) } })
                    Column {
                        Text(name)
                        Text(what, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
            Text("The hub's Incognito switch turns between ${if (p.chosenMode == "manual") "Manual" else "Incognito"} and Normal.",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            HorizontalDivider(Modifier.padding(vertical = 12.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("Send typing")
                    Text(if (current == "never") "Off while Incognito is chosen." else "Others see when you are typing.",
                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = p.sendTyping, onCheckedChange = { on -> save { api.setPrivacy(sendTyping = on) } })
            }
            Spacer(Modifier.padding(4.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("Show the receipts banner in chats")
                    Text("\"Receipts off · Send read receipt\" above the composer.", style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = p.banner, onCheckedChange = { on -> save { api.setPrivacy(banner = on) } })
            }
            Spacer(Modifier.padding(4.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("Fetch link previews")
                    Text("For links without a preview from the network. The site sees your IP address and that you got the link. " +
                        "Never in Incognito, Manual or Bitchat chats.", style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(checked = p.linkPreviews, onCheckedChange = { on -> save { api.setPrivacy(linkPreviews = on) } })
            }
            HorizontalDivider(Modifier.padding(vertical = 12.dp))
            Text("Per network", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
            for (net in networks.distinct()) {
                var menu by remember(net) { mutableStateOf(false) }
                val m = p.networkModes[net].orEmpty()
                Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                    NetworkIcon(net, 20)
                    Column(Modifier.weight(1f).padding(start = 10.dp)) {
                        Text(networkLabel(net))
                        Text(networkReceiptNote(net), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    Column {
                        TextButton(onClick = { menu = true }) { Text(if (m.isBlank()) "Follow" else modeName(m)) }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            for ((value, name) in listOf("" to "Follow the setting", "normal" to "Normal", "never" to "Incognito", "manual" to "Manual")) {
                                DropdownMenuItem(text = { Text(name) }, trailingIcon = { if (m == value) Text("✓") }, onClick = {
                                    menu = false
                                    save { api.setPrivacy(networkModes = mapOf(net to value)) }
                                })
                            }
                        }
                    }
                }
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(vertical = 8.dp)) }
        }
    }
}

/** The line above a chat's composer, kept for callers that only need the mode's banner. */
@Composable
fun IncognitoChatNote(api: Api) {
    IncognitoSync(api)
}
