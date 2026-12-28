package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class FinderPairedRoute(
    val routeId: String,
    val network: String,
    val name: String,
    val canOpen: Boolean = false,
    val canPing: Boolean = false,
    val reason: String = "",
    val verification: String = "",
) {
    val openAvailable: Boolean get() = routeId.isNotBlank() && network == "muxchat" && canOpen
    val pingAvailable: Boolean get() = routeId.isNotBlank() && network == "kdeconnect" && canPing
    val pairingLabel: String? get() = verification.takeIf { it.isNotBlank() }?.let { "Pairing ID $it" }
    val shortcutLabel: String get() = when (network) {
        "muxchat" -> "Open Mux chat"
        "kdeconnect" -> "Send KDE Connect Ping"
        else -> networkLabel(network)
    }
}

internal fun finderPairingLabels(choices: List<FinderPairedRoute>): Map<String, String> =
    choices.groupBy { it.name.trim().lowercase() to it.shortcutLabel }.values
        .filter { it.size > 1 }
        .flatten()
        .mapNotNull { route -> route.pairingLabel?.let { route.routeId to it } }
        .toMap()

@Serializable
private data class FinderPairedRoutes(val linked: FinderPairedRoute? = null, val choices: List<FinderPairedRoute> = emptyList())

@Serializable
private data class FinderPairedDestination(val conversationId: Long = 0)

private fun finderRouteArgs(conversationId: Long, profileId: String?, routeId: String? = null) = buildJsonObject {
    put("conversation_id", conversationId)
    profileId?.let { put("profile_id", it) }
    routeId?.let { put("route_id", it) }
}

private fun JsonObject.isFinderRouteEvent(): Boolean = isPeopleEvent() ||
    type() in setOf("finder.routes.changed", "finder.devices.changed", "kdeconnect.state", "kdeconnect.paired",
        "devicesync.changed", "account.changed", "account.removed", "profiles.changed", "core.ready")

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun FinderDeviceActionBar(
    api: Api,
    conversationId: Long,
    profileId: String?,
    showShortcut: Boolean,
    onCloseShortcut: () -> Unit,
    onOpenConversation: (Long) -> Unit,
    deviceNotice: String?,
    deviceActions: @Composable () -> Unit,
) {
    val foreground by AppForeground.visible.collectAsState()
    val active = foreground && LocalScreenActive.current
    val activeNow by rememberUpdatedState(active)
    val scope = rememberCoroutineScope()
    var routes by remember(api, conversationId, profileId) { mutableStateOf<FinderPairedRoutes?>(null) }
    var busy by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var failed by remember(api, conversationId, profileId) { mutableStateOf(false) }
    var revision by remember(api, conversationId, profileId) { mutableStateOf(0) }
    var notice by remember(api, conversationId, profileId) { mutableStateOf<String?>(null) }
    var choosing by remember(api, conversationId, profileId) { mutableStateOf(false) }
    val refreshArgs = remember(conversationId, profileId) { finderRouteArgs(conversationId, profileId) }

    LaunchedEffect(api, conversationId, profileId, active, revision, busy) {
        if (!active || busy) return@LaunchedEffect
        api.client.refreshOnEvents(JsonObject::isFinderRouteEvent) {
            try {
                routes = api.client.request("finder.routes.list", refreshArgs)
                failed = false
            } catch (e: Exception) {
                e.rethrowCancellation()
                routes = null
                failed = true
            }
        }
    }
    fun act(block: suspend () -> String?) {
        if (busy || !activeNow) return
        busy = true
        notice = null
        scope.launch {
            try {
                notice = block()
            } catch (e: Exception) {
                e.rethrowCancellation()
                notice = e.message?.takeIf { it.isNotBlank() } ?: "Couldn’t update the paired device."
            } finally {
                busy = false
                revision++
            }
        }
    }
    fun setRoute(id: String) {
        act {
            routes = api.client.request("finder.routes.set", finderRouteArgs(conversationId, profileId, id))
            choosing = false
            if (id.isNotEmpty()) onCloseShortcut()
            null
        }
    }

    val current = routes
    val route = current?.linked
    val pairingLabels = remember(current) { finderPairingLabels(current?.choices.orEmpty()) }
    Surface(Modifier.fillMaxWidth(), tonalElevation = 2.dp) {
        Column {
            HorizontalDivider()
            FlowRow(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                deviceActions()
                if (route?.network == "kdeconnect") {
                    TextButton(enabled = !busy && active && route.pingAvailable, onClick = {
                        act {
                            val item = api.client.request<Item>("finder.routes.ping",
                                finderRouteArgs(conversationId, profileId, route.routeId))
                            when (item.sendStatus) {
                                "sent", "delivered" -> "Ping sent."
                                "failed" -> "Couldn’t send Ping."
                                else -> "Ping delivery couldn’t be confirmed."
                            }
                        }
                    }) { Text("Send Ping") }
                }
                if (route?.network == "muxchat") {
                    TextButton(enabled = !busy && active && route.openAvailable, onClick = {
                        act {
                            val target = api.client.request<FinderPairedDestination>("finder.routes.open",
                                finderRouteArgs(conversationId, profileId, route.routeId))
                            if (target.conversationId <= 0) "Couldn’t open the paired chat."
                            else {
                                if (activeNow) onOpenConversation(target.conversationId)
                                null
                            }
                        }
                    }) { Text("Open Mux chat") }
                }
            }
            for (message in listOfNotNull(deviceNotice, notice ?: route?.reason?.takeIf { it.isNotBlank() }).distinct()) {
                Text(message,
                    style = MaterialTheme.typography.bodySmall,
                    modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 8.dp)
                        .semantics { liveRegion = LiveRegionMode.Polite })
            }
        }
    }
    if (showShortcut && !choosing && active) {
        AlertDialog(
            onDismissRequest = { if (!busy) onCloseShortcut() },
            title = { Text("Paired device shortcut") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    val explanation = when {
                        failed -> "Couldn’t load device pairings."
                        current == null -> "Loading paired devices…"
                        route != null -> "${route.name} · ${route.shortcutLabel}"
                        current.choices.isEmpty() -> "Pair a device in Mux or KDE Connect to add a shortcut here."
                        else -> "Open a paired Mux chat or send a KDE Connect Ping from this device chat."
                    }
                    Text(explanation)
                    route?.let { pairingLabels[it.routeId] }?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                    route?.reason?.takeIf { it.isNotBlank() }?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                    if (failed) TextButton(onClick = { revision++ }) { Text("Retry") }
                    if (route != null) TextButton(enabled = !busy, onClick = { setRoute("") }) { Text("Remove shortcut") }
                }
            },
            confirmButton = {
                if (current?.choices?.isNotEmpty() == true) {
                    TextButton(enabled = !busy, onClick = { choosing = true }) {
                        Text(if (route == null) "Add shortcut" else "Change shortcut")
                    }
                } else TextButton(enabled = !busy, onClick = onCloseShortcut) { Text("Done") }
            },
            dismissButton = if (current?.choices?.isNotEmpty() == true) {
                { TextButton(enabled = !busy, onClick = onCloseShortcut) { Text("Done") } }
            } else null,
        )
    }
    if (choosing && active && current != null) {
        var selected by remember(current.linked?.routeId) { mutableStateOf(current.linked?.routeId) }
        val choice = current.choices.singleOrNull { it.routeId == selected }
        AlertDialog(
            onDismissRequest = { if (!busy) choosing = false },
            title = { Text("Choose a paired device") },
            text = {
                Column(Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState())) {
                    Text("Save a shortcut to a Mux chat or KDE Connect Ping. Location and contact grouping stay separate.",
                        style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(bottom = 8.dp))
                    for (candidate in current.choices) {
                        Row(Modifier.fillMaxWidth().selectable(selected = selected == candidate.routeId, enabled = !busy,
                            role = Role.RadioButton, onClick = { selected = candidate.routeId }).padding(vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            RadioButton(selected = selected == candidate.routeId, onClick = null)
                            Column {
                                Text(candidate.name)
                                Text(candidate.shortcutLabel, style = MaterialTheme.typography.bodySmall)
                                pairingLabels[candidate.routeId]?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                            }
                        }
                    }
                }
            },
            confirmButton = {
                TextButton(enabled = choice != null && !busy, onClick = { choice?.let { setRoute(it.routeId) } }) {
                    Text("Save shortcut")
                }
            },
            dismissButton = { TextButton(enabled = !busy, onClick = { choosing = false }) { Text("Cancel") } },
        )
    }
}
