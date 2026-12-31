package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp

internal data class FinderActionTarget(val conversationId: Long, val accountId: String, val provider: String, val deviceId: String)

internal fun FinderDeviceSummary.actionTarget(): FinderActionTarget =
    FinderActionTarget(conversationId, accountId, provider, deviceId)

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun MergedFinderDeviceActions(
    api: Api,
    devices: List<FinderDeviceSummary>,
    personId: Long,
    profileId: String,
    access: State<Int>,
    onOpenConversation: (Long, String) -> Unit,
    onOpenMap: ((Long) -> Unit)?,
) {
    val foreground by AppForeground.visible.collectAsState()
    val active = LocalScreenActive.current && foreground && !IncognitoState.on
    val activeNow by rememberUpdatedState(active)
    if (!active || devices.isEmpty()) return

    val revision = access.value
    var expanded by remember(api, personId, profileId, revision) { mutableStateOf(false) }
    var selection by remember(api, personId, profileId, revision) { mutableStateOf<FinderActionTarget?>(null) }
    val listed = devices.firstOrNull { it.actionTarget() == selection }
    val currentDevices by rememberUpdatedState(devices)
    var retry by remember(selection, revision) { mutableStateOf(0) }
    val details = rememberFinderDevices(api, profileId, enabled = expanded && listed != null,
        personId = personId, retry = retry, conversationId = listed?.conversationId, sharedAccess = access)
    val exact = details.devices.singleOrNull()?.takeIf { it.actionTarget() == selection }
    val exactNow by rememberUpdatedState(exact)
    var notice by remember(selection, revision) { mutableStateOf<String?>(null) }
    val accounts = LocalAccounts.current
    val reportTime = finderMapTime(listOfNotNull(exact), active)
    val title = if (devices.any { it.provider == FinderProvider.Apple.network }) "Find My devices" else "Find devices"

    Surface(Modifier.fillMaxWidth(), tonalElevation = 1.dp) {
        Column {
            TextButton(
                enabled = active,
                onClick = {
                    if (activeNow && access.value == revision) {
                        expanded = !expanded
                        if (!expanded) selection = null
                        else if (devices.size == 1) selection = devices.single().actionTarget()
                    }
                },
                modifier = Modifier.padding(horizontal = 8.dp).semantics {
                    stateDescription = if (expanded) "Expanded" else "Collapsed"
                },
            ) {
                Text(title)
                Icon(SettingsGlyphs.Chevron, contentDescription = null,
                    modifier = Modifier.padding(start = 4.dp).size(16.dp).rotate(if (expanded) -90f else 90f))
            }
            if (expanded) Column(Modifier.heightIn(max = 212.dp).verticalScroll(rememberScrollState())) {
                for (device in devices) key(device.actionTarget()) {
                    val target = device.actionTarget()
                    val selected = target == selection
                    Row(Modifier.fillMaxWidth().selectable(selected = selected, role = Role.RadioButton, onClick = {
                        if (activeNow && access.value == revision) selection = target.takeUnless { selected }
                    }).padding(horizontal = 16.dp, vertical = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(10.dp), verticalAlignment = Alignment.CenterVertically) {
                        Avatar(device.name, device.provider, device.avatar, api, size = 32, fallback = device.deviceAvatar())
                        Column(Modifier.weight(1f)) {
                            Text(device.name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(listOfNotNull(device.mapTypeLabel(), networkWithAccount(accounts, device.provider, device.accountId))
                                .joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                        }
                    }
                    if (selected) Column(Modifier.padding(horizontal = 16.dp)) {
                        val snapshot = exact
                        if (snapshot == null) {
                            if (details.loading) ChatHistoryProgress("Loading device actions")
                            else {
                                Text(if (details.failed) "Couldn’t load device actions." else "This device is unavailable in this profile.",
                                    style = MaterialTheme.typography.bodySmall)
                                if (details.failed) TextButton(onClick = { retry++ }) { Text("Retry") }
                            }
                        } else {
                            fun stillAllowed() = activeNow && !IncognitoState.on && access.value == revision &&
                                selection == target && exactNow?.actionTarget() == target &&
                                currentDevices.any { it.actionTarget() == target && it.personId == personId }
                            FinderLocationStatus(snapshot, snapshot.hasLiveLocation(reportTime))
                            FlowRow(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                TextButton(onClick = {
                                    if (stillAllowed()) onOpenConversation(snapshot.conversationId, snapshot.name)
                                }) { Text("Open device chat") }
                                if (onOpenMap != null && snapshot.savedMapPoint() != null) {
                                    TextButton(onClick = {
                                        if (stillAllowed()) onOpenMap(snapshot.conversationId)
                                    }) { Text("Show on map") }
                                }
                                if (snapshot.hasAppleSoundControl() && snapshot.relationship == "family_shared") {
                                    val dashboard = rememberOpenFinderDashboard(FinderProvider.Apple)
                                    TextButton(onClick = {
                                        if (stillAllowed()) notice = dashboard()
                                    }) { Text("Open in Apple Find My") }
                                } else {
                                    FinderPlaySoundButton(api, snapshot, profileId, enabled = active,
                                        stillAllowed = ::stillAllowed, onNotice = { notice = it })
                                }
                            }
                            (notice ?: snapshot.soundUnavailable())?.let { text ->
                                Text(text, Modifier.padding(bottom = 8.dp).semantics { liveRegion = LiveRegionMode.Polite },
                                    style = MaterialTheme.typography.bodySmall)
                            }
                        }
                    }
                }
            }
        }
    }
}
