package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal fun String.isFinderNetwork(): Boolean = networkSpec(this)?.kind == NetworkKind.Locator

internal fun Thread.singleFinderConversation(): Long? {
    if (networks.singleOrNull()?.isFinderNetwork() != true) return null
    val channels = conversationIds.ifEmpty { listOf(conversationId) }
    return channels.singleOrNull()?.takeIf { it > 0 }
}

internal fun FinderDeviceSummary.belongsTo(conversation: Conversation): Boolean =
    conversationId == conversation.id && accountId == conversation.accountId && provider == conversation.network

private fun JsonObject.isFinderDeviceEvent(): Boolean = isPeopleEvent() ||
    type() in setOf("finder.devices.changed", "account.changed", "account.removed", "profiles.changed", "core.ready")

internal data class FinderDevicesState(
    val devices: List<FinderDeviceSummary> = emptyList(),
    val loading: Boolean = false,
    val failed: Boolean = false,
)

@Composable
internal fun rememberFinderDevices(
    api: Api, profileId: String, enabled: Boolean, personId: Long? = null, retry: Int = 0,
): FinderDevicesState {
    if (!enabled) return FinderDevicesState()
    val foreground by AppForeground.visible.collectAsState()
    val active = LocalScreenActive.current && foreground
    var state by remember(api, personId, profileId) { mutableStateOf(FinderDevicesState(loading = true)) }
    LaunchedEffect(api, personId, profileId, active, retry) {
        if (!active) return@LaunchedEffect
        api.client.refreshOnEvents(JsonObject::isFinderDeviceEvent) {
            if (state.devices.isEmpty()) state = FinderDevicesState(loading = true)
            try {
                val devices = api.client.request<List<FinderDeviceSummary>>("finder.devices.list", buildJsonObject {
                    personId?.let { put("person_id", it) }
                    put("profile_id", profileId)
                }).filter { (personId == null || it.personId == personId) && it.conversationId > 0 && it.provider.isFinderNetwork() }
                state = FinderDevicesState(devices)
            } catch (e: Exception) {
                e.rethrowCancellation()
                state = FinderDevicesState(failed = true)
            }
        }
    }
    return state
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
internal fun FinderDeviceChat(
    api: Api,
    conversation: Conversation,
    provider: FinderProvider,
    profileId: String?,
    onBack: () -> Unit,
    onOpenProfile: (Long) -> Unit,
    onOpenAccount: ((String) -> Unit)?,
    onOpenMap: ((Long) -> Unit)?,
    onOpenConversation: (Long) -> Unit,
) {
    val foreground by AppForeground.visible.collectAsState()
    val active = LocalScreenActive.current && foreground
    var device by remember(api, conversation.id, profileId) { mutableStateOf<FinderDeviceSummary?>(null) }
    var loading by remember(api, conversation.id, profileId) { mutableStateOf(true) }
    var failed by remember(api, conversation.id, profileId) { mutableStateOf(false) }
    var retry by remember(api, conversation.id, profileId) { mutableStateOf(0) }
    var openError by remember(api, conversation.id, profileId) { mutableStateOf<String?>(null) }
    var playingSound by remember(api, conversation.id, profileId) { mutableStateOf(false) }
    var soundMessage by remember(api, conversation.id, profileId) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val openDashboard = rememberOpenFinderDashboard(provider)

    LaunchedEffect(api, conversation.id, conversation.accountId, profileId, active, retry) {
        if (!active) return@LaunchedEffect
        api.client.refreshOnEvents(JsonObject::isFinderDeviceEvent) {
            if (device == null) loading = true
            try {
                device = api.client.request<FinderDeviceSummary?>("finder.devices.thread", buildJsonObject {
                    put("conversation_id", conversation.id)
                    profileId?.let { put("profile_id", it) }
                })?.takeIf { it.belongsTo(conversation) }
                failed = false
            } catch (e: Exception) {
                e.rethrowCancellation()
                device = null
                failed = true
            } finally {
                loading = false
            }
        }
    }

    val snapshot = device
    val title = snapshot?.name.orEmpty().ifBlank { conversation.title }.ifBlank { "Find device" }
    val accountName = LocalAccounts.current.firstOrNull { it.id == conversation.accountId }?.remoteName.orEmpty()
    Scaffold(topBar = {
        TopAppBar(
            title = {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    NetworkIcon(provider.network, 28)
                    Column {
                        Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(provider.label, style = MaterialTheme.typography.bodySmall)
                    }
                }
            },
            navigationIcon = { if (LocalConversationBackVisible.current) BackIconButton(onBack) },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
            LazyColumn(
                Modifier.fillMaxSize().padding(horizontal = 16.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                if (snapshot == null && !loading) {
                    item {
                        Column(Modifier.fillMaxWidth().padding(vertical = 12.dp)) {
                            Text(if (failed) "Couldn’t load the saved device status." else "This device is unavailable in this profile.")
                            TextButton(onClick = { retry++ }) { Text("Retry") }
                        }
                    }
                }
                if (snapshot != null) {
                    item {
                        Card(Modifier.padding(top = 12.dp).widthIn(max = 640.dp).fillMaxWidth()) {
                            Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                Text(if (snapshot.source == "provider") "Device status" else "Saved status",
                                    style = MaterialTheme.typography.labelLarge)
                                Text(finderReportedStatus(snapshot.status), style = MaterialTheme.typography.titleLarge)
                                Text(listOf(provider.label, accountName).filter { it.isNotBlank() }.distinct().joinToString(" · "),
                                    style = MaterialTheme.typography.bodySmall)
                                FinderObservationTimes(snapshot.recordedAt, snapshot.lastSeenAt)
                                Button(onClick = { openError = openDashboard() }) {
                                    Icon(Glyphs.OpenExternal, null, Modifier.size(18.dp))
                                    Text("Open in ${provider.label}", Modifier.padding(start = 8.dp))
                                }
                                if (snapshot.source == "provider" && snapshot.canPlaySound) {
                                    Button(enabled = active && !playingSound, onClick = {
                                        playingSound = true
                                        soundMessage = null
                                        openError = null
                                        scope.launch {
                                            try {
                                                val result = api.client.request<Map<String, Boolean>>("finder.devices.play_sound",
                                                    buildJsonObject {
                                                        put("conversation_id", snapshot.conversationId)
                                                        profileId?.let { put("profile_id", it) }
                                                    })
                                                if (result["accepted"] == true) soundMessage = "${provider.label} accepted the request."
                                            } catch (failure: Exception) {
                                                failure.rethrowCancellation()
                                                openError = failure.message ?: "Couldn’t confirm Play Sound."
                                            } finally { playingSound = false }
                                        }
                                    }) { Text(if (playingSound) "Requesting sound…" else "Play Sound") }
                                } else {
                                    Text("Select this device in ${provider.label} to use Play Sound if available.",
                                        style = MaterialTheme.typography.bodySmall)
                                }
                                soundMessage?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
                                openError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    if (onOpenAccount != null) {
                                        TextButton(onClick = { onOpenAccount(snapshot.accountId) }) { Text("Account settings") }
                                    }
                                    if (snapshot.personId > 0) {
                                        TextButton(onClick = { onOpenProfile(snapshot.personId) }) { Text("Contact profile") }
                                    }
                                    if (onOpenMap != null && snapshot.savedMapPoint() != null) {
                                        TextButton(onClick = { onOpenMap(snapshot.conversationId) }) { Text("Show on map") }
                                    }
                                }
                            }
                        }
                    }
                    item { FinderPairedActions(api, snapshot.conversationId, profileId, onOpenConversation) }
                    if (snapshot.history.isNotEmpty()) {
                        item {
                            Text("Status history", Modifier.widthIn(max = 640.dp).fillMaxWidth(),
                                style = MaterialTheme.typography.titleMedium)
                        }
                        items(snapshot.history) { status ->
                            Column(Modifier.widthIn(max = 640.dp).fillMaxWidth().padding(vertical = 4.dp)) {
                                Text(finderReportedStatus(status.status))
                                FinderObservationTimes(status.recordedAt, status.lastSeenAt)
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
internal fun FinderObservationTimes(recordedAt: Long, lastSeenAt: Long) {
    val style = MaterialTheme.typography.bodySmall
    val colour = MaterialTheme.colorScheme.onSurfaceVariant
    if (recordedAt > 0) FriendlyTime(recordedAt, style = style, color = colour, prefix = "Saved ")
    if (lastSeenAt > 0) FriendlyTime(lastSeenAt, style = style, color = colour, prefix = "Device last seen ")
}
