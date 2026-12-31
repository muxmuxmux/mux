package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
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
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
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
    type() in setOf("finder.devices.changed", "account.changed", "account.removed", "profiles.changed", "graph.changed", "discovery.changed", "core.ready")

internal data class FinderDevicesState(
    val devices: List<FinderDeviceSummary> = emptyList(),
    val loading: Boolean = false,
    val failed: Boolean = false,
)

@Composable
internal fun rememberFinderDevices(
    api: Api, profileId: String, enabled: Boolean, personId: Long? = null, retry: Int = 0,
    conversationId: Long? = null, withMapContact: Boolean = false,
    sharedAccess: androidx.compose.runtime.State<Int>? = null,
): FinderDevicesState {
    if (!enabled) return FinderDevicesState()
    val foreground by AppForeground.visible.collectAsState()
    val active = LocalScreenActive.current && foreground
    val access = sharedAccess ?: rememberMapLocationAccess(api, enabled = withMapContact, protectSources = withMapContact)
    val revision = access.value
    var state by remember(api, personId, profileId, conversationId, withMapContact, revision) {
        mutableStateOf(FinderDevicesState(loading = true))
    }
    LaunchedEffect(api, personId, profileId, conversationId, withMapContact, active, retry, revision) {
        if (!active) return@LaunchedEffect
        api.client.refreshOnEvents(changed = { event ->
            (!withMapContact || event.type() != "profiles.changed") && event.isFinderDeviceEvent()
        }) {
            if (access.value != revision) return@refreshOnEvents
            if (state.devices.isEmpty()) state = FinderDevicesState(loading = true)
            try {
                val devices = if (conversationId == null) {
                    api.client.request<List<FinderDeviceSummary>>("finder.devices.list", buildJsonObject {
                        personId?.let { put("person_id", it) }
                        put("profile_id", profileId)
                        if (withMapContact) put("with_map_contact", true)
                    })
                } else {
                    listOfNotNull(api.client.request<FinderDeviceSummary?>("finder.devices.thread", buildJsonObject {
                        put("conversation_id", conversationId)
                        put("profile_id", profileId)
                        if (withMapContact) put("with_map_contact", true)
                    }))
                }
                currentCoroutineContext().ensureActive()
                if (access.value != revision) return@refreshOnEvents
                state = FinderDevicesState(devices.filter {
                    (personId == null || it.personId == personId) &&
                        (conversationId == null || it.conversationId == conversationId) &&
                        it.conversationId > 0 && it.provider.isFinderNetwork()
                })
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (access.value == revision) state = state.copy(loading = false, failed = true)
            }
        }
    }
    return state
}

internal fun FinderDeviceSummary.statusTimeline(): List<FinderStatusObservation> {
    val rows = (listOf(FinderStatusObservation(status, recordedAt, lastSeenAt)) + history).distinct()
        .sortedByDescending(FinderStatusObservation::recordedAt)
    if (source != "provider") return rows
    return rows.filterIndexed { i, row -> i == 0 || row.status != rows[i - 1].status }
}

@OptIn(ExperimentalMaterial3Api::class)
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
    val activeNow by rememberUpdatedState(active)
    val access = rememberMapLocationAccess(api, active)
    val revision = access.value
    var device by remember(api, conversation.id, profileId, revision) { mutableStateOf<FinderDeviceSummary?>(null) }
    var loading by remember(api, conversation.id, profileId, revision) { mutableStateOf(true) }
    var failed by remember(api, conversation.id, profileId, revision) { mutableStateOf(false) }
    var retry by remember(api, conversation.id, profileId) { mutableStateOf(0) }
    var actionNotice by remember(api, conversation.id, profileId, revision) { mutableStateOf<String?>(null) }
    var menu by remember(api, conversation.id, profileId) { mutableStateOf(false) }
    var showShortcut by remember(api, conversation.id, profileId) { mutableStateOf(false) }
    val openDashboard = rememberOpenFinderDashboard(provider)

    LaunchedEffect(api, conversation.id, conversation.accountId, profileId, active, retry, revision) {
        if (!active) return@LaunchedEffect
        api.client.refreshOnEvents({ it.type() != "profiles.changed" && it.isFinderDeviceEvent() }) {
            if (access.value != revision) return@refreshOnEvents
            if (device == null) loading = true
            try {
                val current = api.client.request<FinderDeviceSummary?>("finder.devices.thread", buildJsonObject {
                    put("conversation_id", conversation.id)
                    profileId?.let { put("profile_id", it) }
                })?.takeIf { it.belongsTo(conversation) }
                currentCoroutineContext().ensureActive()
                if (access.value != revision) return@refreshOnEvents
                device = current
                failed = false
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (access.value != revision) return@refreshOnEvents
                device = null
                failed = true
            } finally {
                if (access.value == revision) loading = false
            }
        }
    }

    val snapshot = device
    val reportTime = finderMapTime(listOfNotNull(snapshot), active)
    val title = snapshot?.name.orEmpty().ifBlank { conversation.title }.ifBlank { "Find device" }
    val timeline = remember(snapshot) { snapshot?.statusTimeline().orEmpty() }
    val dayStarts = remember(timeline) { chatDayStarts(timeline.asReversed(), { it }, FinderStatusObservation::recordedAt) }
    val listState = rememberLazyListState()
    val reveal = rememberTimeReveal()
    Scaffold(topBar = {
        TopAppBar(
            title = {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Avatar(title, provider.network, snapshot?.avatar ?: conversation.avatar, api, size = 34,
                        fallback = snapshot?.deviceAvatar())
                    ChannelProfileTitle(snapshot?.personId?.takeIf { it > 0 }, onOpenProfile) {
                        Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(listOfNotNull(provider.label, snapshot?.relationshipLabel()).joinToString(" · "),
                            style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            },
            navigationIcon = { if (LocalConversationBackVisible.current) BackIconButton(onBack) },
            actions = {
                if (snapshot != null) Box {
                    IconButton(onClick = { menu = true }) {
                        Icon(Glyphs.More, contentDescription = "Device chat actions", modifier = Modifier.size(22.dp))
                    }
                    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                        DropdownMenuItem(text = { Text("Open in ${provider.label}") }, onClick = {
                            menu = false
                            actionNotice = openDashboard()
                        })
                        DropdownMenuItem(text = { Text("Paired device shortcut") }, onClick = {
                            menu = false
                            showShortcut = true
                        })
                        if (snapshot.personId > 0) DropdownMenuItem(text = { Text("Contact profile") }, onClick = {
                            menu = false
                            onOpenProfile(snapshot.personId)
                        })
                        if (onOpenAccount != null) DropdownMenuItem(text = { Text("Account settings") }, onClick = {
                            menu = false
                            onOpenAccount(snapshot.accountId)
                        })
                    }
                }
            },
        )
    }) { padding ->
        ChatThreadBody(padding, acceptsFileDrop = false) {
            if (loading) ChatHistoryProgress("Loading device status")
            ChatMessageTimeline(listState, reveal, Modifier.weight(1f).fillMaxWidth()) {
                if (snapshot == null && !loading) {
                    item {
                        Column(Modifier.fillMaxWidth().padding(12.dp)) {
                            Text(if (failed) "Couldn’t load the saved device status." else "This device is unavailable in this profile.")
                            TextButton(onClick = { retry++ }) { Text("Retry") }
                        }
                    }
                }
                items(timeline, key = { row -> "${row.recordedAt}:${row.lastSeenAt}:${row.status}" }) { status ->
                    Column {
                        ChatDayDivider(dayStarts[status])
                        if (status.recordedAt > 0) RevealRow(reveal, status.recordedAt) { FinderStatusBubble(status) }
                        else FinderStatusBubble(status)
                    }
                }
            }
            if (snapshot != null) {
                if (snapshot.source == "provider") {
                    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp)) {
                        FinderLocationStatus(snapshot, snapshot.hasLiveLocation(reportTime))
                    }
                }
                FinderDeviceActionBar(api, snapshot.conversationId, profileId, showShortcut,
                    onCloseShortcut = { showShortcut = false }, onOpenConversation = onOpenConversation,
                    deviceNotice = actionNotice ?: snapshot.soundUnavailable()) {
                    FinderPlaySoundButton(api, snapshot, profileId, enabled = active,
                        stillAllowed = { activeNow && access.value == revision },
                        onNotice = { actionNotice = it })
                    if (onOpenMap != null && snapshot.savedMapPoint() != null) {
                        TextButton(onClick = { onOpenMap(snapshot.conversationId) }) { Text("Show on map") }
                    }
                }
            }
        }
    }
}

internal fun FinderDeviceSummary.hasAppleSoundControl(): Boolean =
    provider == FinderProvider.Apple.network && source == "provider"

internal fun FinderDeviceSummary.soundUnavailable(): String? = when {
    !hasAppleSoundControl() -> null
    relationship == "family_shared" -> "Use Apple Find My to play sound on shared devices."
    !canPlaySound -> "Play Sound is unavailable for this device in Mux."
    else -> null
}

@Composable
internal fun FinderPlaySoundButton(
    api: Api,
    device: FinderDeviceSummary,
    profileId: String?,
    enabled: Boolean,
    stillAllowed: () -> Boolean,
    onNotice: (String?) -> Unit,
) {
    if (!device.hasAppleSoundControl()) return
    val scope = rememberCoroutineScope()
    var requesting by remember(api, device.conversationId, device.accountId, device.deviceId, profileId) {
        mutableStateOf(false)
    }
    val allowed by rememberUpdatedState(stillAllowed)
    val notice by rememberUpdatedState(onNotice)
    val canRequest = enabled && device.canPlaySound && device.relationship != "family_shared"
    val canRequestNow by rememberUpdatedState(canRequest)
    TextButton(enabled = canRequest && !requesting, onClick = {
        if (requesting || !canRequestNow || !allowed()) return@TextButton
        requesting = true
        notice(null)
        scope.launch {
            try {
                if (!canRequestNow || !allowed()) return@launch
                val result = api.client.request<Map<String, Boolean>>("finder.devices.play_sound", buildJsonObject {
                    put("conversation_id", device.conversationId)
                    profileId?.let { put("profile_id", it) }
                })
                if (allowed()) {
                    notice(if (result["accepted"] == true) "Apple Find My accepted the request."
                        else "Apple Find My could not confirm the request.")
                }
            } catch (failure: Exception) {
                failure.rethrowCancellation()
                if (allowed()) notice(failure.message ?: "Couldn’t confirm Play Sound.")
            } finally {
                requesting = false
            }
        }
    }) { Text(if (requesting) "Requesting sound…" else "Play Sound") }
}

@Composable
private fun FinderStatusBubble(status: FinderStatusObservation) {
    Surface(Modifier.widthIn(max = 480.dp), shape = MaterialTheme.shapes.medium, color = MaterialTheme.colorScheme.surfaceVariant) {
        Column(Modifier.padding(horizontal = 12.dp, vertical = 8.dp)) {
            Text(finderReportedStatus(status.status), style = MaterialTheme.typography.bodyMedium)
            FinderObservationTimes(status.recordedAt, status.lastSeenAt)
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
