package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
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
import androidx.compose.ui.semantics.Role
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
}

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
internal fun FinderPairedActions(api: Api, conversationId: Long, profileId: String?, onOpenConversation: (Long) -> Unit) {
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
            null
        }
    }

    val current = routes
    if (current == null && !failed) return
    val route = current?.linked
    Card(Modifier.widthIn(max = 640.dp).fillMaxWidth()) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text("Paired device", style = MaterialTheme.typography.labelLarge)
            if (failed) {
                Text("Couldn’t load device pairings.", style = MaterialTheme.typography.bodySmall)
                TextButton(onClick = { revision++ }, enabled = !busy && active) { Text("Retry") }
            } else if (route == null && current?.choices.isNullOrEmpty()) {
                Text("Pair with KDE Connect or Mux to use device actions here.", style = MaterialTheme.typography.bodySmall)
            } else {
                if (route != null) {
                    Text("${route.name} · ${networkLabel(route.network)}")
                    route.pairingLabel?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                    if (route.reason.isNotBlank()) Text(route.reason, style = MaterialTheme.typography.bodySmall)
                }
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (route?.pingAvailable == true) {
                        TextButton(enabled = !busy && active, onClick = {
                            act {
                                val item = api.client.request<Item>("finder.routes.ping",
                                    finderRouteArgs(conversationId, profileId, route.routeId))
                                when (item.sendStatus) {
                                    "sent", "delivered" -> "Ping sent."
                                    "failed" -> item.sendError.ifBlank { "Couldn’t send Ping." }
                                    else -> "Ping delivery couldn’t be confirmed."
                                }
                            }
                        }) { Text("Ping") }
                    }
                    if (route?.openAvailable == true) {
                        TextButton(enabled = !busy && active, onClick = {
                            act {
                                val target = api.client.request<FinderPairedDestination>("finder.routes.open",
                                    finderRouteArgs(conversationId, profileId, route.routeId))
                                if (target.conversationId <= 0) "Couldn’t open the paired chat."
                                else {
                                    if (activeNow) onOpenConversation(target.conversationId)
                                    null
                                }
                            }
                        }) { Text("Open paired chat") }
                    }
                    if (current?.choices?.isNotEmpty() == true) {
                        TextButton(enabled = !busy && active, onClick = { choosing = true }) {
                            Text(if (route == null) "Link paired device" else "Change pairing")
                        }
                    }
                    if (route != null) {
                        TextButton(enabled = !busy && active, onClick = { setRoute("") }) { Text("Unlink paired device") }
                    }
                }
            }
            notice?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
        }
    }
    if (choosing && active && current != null) {
        var selected by remember(current.linked?.routeId) { mutableStateOf(current.linked?.routeId) }
        val choice = current.choices.singleOrNull { it.routeId == selected }
        AlertDialog(
            onDismissRequest = { if (!busy) choosing = false },
            title = { Text("Link paired device") },
            text = {
                Column(Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState())) {
                    for (candidate in current.choices) {
                        Row(Modifier.fillMaxWidth().selectable(selected = selected == candidate.routeId, enabled = !busy,
                            role = Role.RadioButton, onClick = { selected = candidate.routeId }).padding(vertical = 8.dp),
                            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            RadioButton(selected = selected == candidate.routeId, onClick = null)
                            Column {
                                Text(candidate.name)
                                Text(networkLabel(candidate.network), style = MaterialTheme.typography.bodySmall)
                                candidate.pairingLabel?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                            }
                        }
                    }
                }
            },
            confirmButton = {
                TextButton(enabled = choice != null && !busy, onClick = { choice?.let { setRoute(it.routeId) } }) { Text("Link") }
            },
            dismissButton = { TextButton(enabled = !busy, onClick = { choosing = false }) { Text("Cancel") } },
        )
    }
}
