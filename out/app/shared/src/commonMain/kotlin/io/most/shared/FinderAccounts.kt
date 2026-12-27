package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal enum class FinderProvider(val network: String, val label: String, val dashboard: String) {
    Google("googlefindhub", "Google Find Hub", "https://www.google.com/android/find/"),
    Apple("applefindmy", "Apple Find My", "https://www.icloud.com/find/");

    companion object {
        fun fromNetwork(network: String): FinderProvider? = entries.firstOrNull { it.network == network }
    }
}

@Serializable
internal data class FinderLocation(val lat: Double, val lng: Double)

@Serializable
internal data class FinderStatusObservation(val status: String = "unknown", val recordedAt: Long = 0, val lastSeenAt: Long = 0)

@Serializable
internal data class FinderDeviceSummary(
    val accountId: String,
    val provider: String,
    val deviceId: String,
    val name: String,
    val status: String = "unknown",
    val lastSeenAt: Long = 0,
    val recordedAt: Long = 0,
    val location: FinderLocation? = null,
    val conversationId: Long = 0,
    val identityId: Long = 0,
    val personId: Long = 0,
    val source: String = "manual",
    val history: List<FinderStatusObservation> = emptyList(),
)

@Composable
internal fun rememberOpenFinderDashboard(provider: FinderProvider): () -> String? {
    val links = rememberLinkPlatform()
    return { links.open(provider.dashboard, LinkOpenHow.BrowserApp, inAppBrowser = false) }
}

internal suspend fun Api.finderAccounts(profileId: String): List<Account> =
    client.request("finder.accounts.list", buildJsonObject { put("profile_id", profileId) })

private suspend fun Api.createFinderAccount(provider: FinderProvider, label: String, profileId: String): Account =
    client.request("finder.accounts.create", buildJsonObject {
        put("provider", provider.network)
        put("name", label)
        put("profile_id", profileId)
    })

private suspend fun Api.finderAccountDevices(accountId: String, profileId: String): List<FinderDeviceSummary> =
    client.request("finder.devices.list", buildJsonObject {
        put("account_id", accountId)
        put("profile_id", profileId)
    })

private suspend fun Api.saveFinderDevice(
    accountId: String,
    profileId: String,
    deviceId: String?,
    name: String,
    status: String,
    lastSeenAt: Long,
    location: FinderLocation?,
): FinderDeviceSummary = client.request("finder.devices.save", buildJsonObject {
    put("account_id", accountId)
    put("profile_id", profileId)
    deviceId?.let { put("device_id", it) }
    put("name", name)
    put("status", status)
    if (lastSeenAt > 0) put("last_seen_at", lastSeenAt)
    location?.let {
        put("location", buildJsonObject {
            put("lat", it.lat)
            put("lng", it.lng)
        })
    }
})

private val FinderCoordinate = Regex("[+-]?\\d+(?:\\.\\d+)?\\s*,\\s*[+-]?\\d+(?:\\.\\d+)?")
private const val AppleMapPlace = "https://maps.apple.com/place?"
private const val GoogleMapSearch = "https://www.google.com/maps/search/?"

/** A coordinate pair or a documented ordinary Maps URL containing that exact point. */
internal fun finderLocation(input: String): FinderLocation? {
    val value = input.trim()
    if (value.length > 512 || value.any { it.isISOControl() }) return null
    val query = when {
        value.startsWith(AppleMapPlace) -> value.removePrefix(AppleMapPlace) to "coordinate"
        value.startsWith(GoogleMapSearch) -> value.removePrefix(GoogleMapSearch) to "query"
        else -> null
    }
    val pair = if (query == null) value else {
        if ('#' in query.first) return null
        val parameters = query.first.split('&')
        if (query.second == "query" && parameters.filter { it.startsWith("api=") } != listOf("api=1")) return null
        parameters.filter { it.startsWith("${query.second}=") }.singleOrNull()?.substringAfter('=')
            ?.replace('+', ' ')?.replace("%20", " ")?.replace("%2C", ",", ignoreCase = true)
            ?.replace("%2B", "+", ignoreCase = true) ?: return null
    }.trim()
    if (!FinderCoordinate.matches(pair)) return null
    val lat = pair.substringBefore(',').trim().toDoubleOrNull() ?: return null
    val lng = pair.substringAfter(',').trim().toDoubleOrNull() ?: return null
    return FinderLocation(lat, lng).takeIf { lat in -90.0..90.0 && lng in -180.0..180.0 }
}

@Serializable
private data class FinderSelection(val type: String, val version: Int, val provider: String, val text: String)

internal data class FinderDeviceDraft(
    val name: String?,
    val status: String?,
    val location: FinderLocation?,
    val lastSeenAt: Long?,
)

/** The selected text is user input. It may prefill a form only after the user chooses an account. */
internal fun finderBrowserDraft(provider: FinderProvider, input: String): FinderDeviceDraft? {
    if (input.length > 2_400) return null
    val capture = runCatching { MostJson.decodeFromString<FinderSelection>(input) }.getOrNull() ?: return null
    if (capture.type != "mux.finder.selection" || capture.version != 1 || capture.provider != provider.network ||
        capture.text.length > 320 || capture.text.any { it.isISOControl() && it != '\n' && it != '\t' }) return null
    val lines = capture.text.lineSequence().map(String::trim).filter(String::isNotEmpty).toList()
    val statuses = lines.mapNotNull { line ->
        line.lowercase().takeIf { it == "online" || it == "offline" }
    }.distinct()
    if (statuses.size > 1) return null
    val points = lines.mapNotNull(::finderLocation).distinct()
    if (points.size > 1) return null
    val times = lines.mapNotNull { line ->
        if (line.startsWith("Last seen ", ignoreCase = true)) goTimeMillis(line.substring(10))?.takeIf { it > 0 } else null
    }.distinct()
    if (times.size > 1) return null
    val names = lines.filter { line ->
        line.length <= 80 && line.any(Char::isLetter) && '@' !in line && ':' !in line &&
            finderLocation(line) == null && line.lowercase() !in setOf("online", "offline", "no location found", "sign in", "all devices") &&
            !line.startsWith("last seen ", ignoreCase = true)
    }.distinct()
    if (names.size > 1) return null
    return FinderDeviceDraft(names.firstOrNull(), statuses.firstOrNull(), points.firstOrNull(), times.firstOrNull())
        .takeIf { it.name != null || it.status != null || it.location != null || it.lastSeenAt != null }
}

internal fun finderReportedStatus(status: String): String = when (status) {
    "online" -> "Reported online"
    "offline" -> "Reported offline"
    else -> "Status unknown"
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun FinderAccountSetup(
    api: Api,
    provider: FinderProvider,
    profileId: String,
    onDismiss: () -> Unit,
    onAdded: (String) -> Unit,
) {
    var label by remember(provider, profileId) { mutableStateOf("") }
    var saving by remember(provider, profileId) { mutableStateOf(false) }
    var error by remember(provider, profileId) { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    ModalBottomSheet(onDismissRequest = { if (!saving) onDismiss() }) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text("Add ${provider.label}", style = MaterialTheme.typography.titleLarge)
            Text("Save your device details in Mux. Sign in and check current locations in ${provider.label}.")
            OutlinedTextField(label, { label = it.take(80) }, label = { Text("Account label") },
                placeholder = { Text("Personal") }, enabled = !saving, singleLine = true, modifier = Modifier.fillMaxWidth())
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Button(enabled = label.isNotBlank() && !saving, onClick = {
                saving = true
                error = null
                scope.launch {
                    try { onAdded(api.createFinderAccount(provider, label.trim(), profileId).id) }
                    catch (failure: Exception) {
                        failure.rethrowCancellation()
                        error = failure.message ?: "Couldn't save the account. Try again."
                    } finally { saving = false }
                }
            }) { Text(if (saving) "Saving…" else "Save account") }
        }
    }
}

@Composable
internal fun FinderAccountDevices(
    api: Api,
    account: Account,
    provider: FinderProvider,
    profileId: String,
    onRemoved: () -> Unit,
) {
    val openDashboard = rememberOpenFinderDashboard(provider)
    val scope = rememberCoroutineScope()
    val foreground by AppForeground.visible.collectAsState()
    val active = foreground && LocalScreenActive.current
    var devices by remember(account.id, profileId) { mutableStateOf<List<FinderDeviceSummary>?>(null) }
    var edit by remember(account.id, profileId) { mutableStateOf<FinderDeviceSummary?>(null) }
    var adding by remember(account.id, profileId) { mutableStateOf(false) }
    var remove by remember(account.id, profileId) { mutableStateOf(false) }
    var removing by remember(account.id, profileId) { mutableStateOf(false) }
    var loadError by remember(account.id, profileId) { mutableStateOf<String?>(null) }
    var actionError by remember(account.id, profileId) { mutableStateOf<String?>(null) }
    var reload by remember(account.id, profileId) { mutableStateOf(0) }

    LaunchedEffect(api, account.id, profileId, active, reload) {
        if (!active) return@LaunchedEffect
        observeAccountReads(api.client.events, eventTypes = AccountListEvents + "finder.devices.changed",
            read = { api.finderAccountDevices(account.id, profileId) }, onValue = {
                devices = it
                loadError = null
            }, onError = { loadError = it.message ?: "Couldn't read saved devices." })
    }

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text("Devices", style = MaterialTheme.typography.titleMedium)
        Text("Open ${provider.label} to check your devices or play a sound. Saved details in Mux are snapshots.",
            style = MaterialTheme.typography.bodyMedium)
        OutlinedButton(onClick = { actionError = openDashboard() }) { Text("Open ${provider.label}") }
        loadError?.let {
            Text(it, color = MaterialTheme.colorScheme.error)
            TextButton(onClick = { reload++ }) { Text("Try again") }
        }
        actionError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        val saved = devices
        if (saved == null && loadError == null) Text("Loading saved devices…")
        if (saved?.isEmpty() == true) Text("Choose Add device to save one from this account.")
        for (device in saved.orEmpty()) {
            Row(Modifier.fillMaxWidth()) {
                Column(Modifier.weight(1f)) {
                    Text(device.name, style = MaterialTheme.typography.bodyLarge)
                    Text(finderReportedStatus(device.status), style = MaterialTheme.typography.bodySmall)
                    if (device.recordedAt > 0) Text("Saved ${shortDate(device.recordedAt)}", style = MaterialTheme.typography.bodySmall)
                    if (device.conversationId > 0) TextButton(onClick = {
                        AppNavigation.request(NavRequest.Conversation(device.conversationId, device.name))
                    }) { Text("Open device") }
                }
                TextButton(onClick = { edit = device }) { Text("Edit") }
            }
        }
        Button(onClick = { adding = true }) { Text("Add device") }
        if (account.canRemove) TextButton(enabled = !removing, onClick = { remove = true }) {
            Text("Remove account", color = MaterialTheme.colorScheme.error)
        }
    }
    if (adding || edit != null) FinderDeviceEditor(api, account.id, profileId, provider, edit,
        onDismiss = { adding = false; edit = null }, onSaved = { adding = false; edit = null; reload++ })
    if (remove) AlertDialog(
        title = { Text("Remove ${accountDisplayName(account)}?") },
        text = { Text("Mux will delete the saved device details for this account.") },
        onDismissRequest = { if (!removing) remove = false },
        dismissButton = { TextButton(enabled = !removing, onClick = { remove = false }) { Text("Cancel") } },
        confirmButton = {
            TextButton(enabled = !removing, onClick = {
                removing = true
                scope.launch {
                    try { api.removeAccount(account.id); onRemoved() }
                    catch (failure: Exception) {
                        failure.rethrowCancellation()
                        actionError = failure.message ?: "Couldn't remove the account. Try again."
                    } finally { remove = false; removing = false }
                }
            }) { Text("Remove", color = MaterialTheme.colorScheme.error) }
        },
    )
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FinderDeviceEditor(
    api: Api,
    accountId: String,
    profileId: String,
    provider: FinderProvider,
    device: FinderDeviceSummary?,
    onDismiss: () -> Unit,
    onSaved: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    val clipboard = LocalClipboardManager.current
    var name by remember(device?.deviceId) { mutableStateOf(device?.name.orEmpty()) }
    var status by remember(device?.deviceId) { mutableStateOf(device?.status ?: "unknown") }
    var point by remember(device?.deviceId) { mutableStateOf(device?.location?.let { "${it.lat}, ${it.lng}" }.orEmpty()) }
    var lastSeenAt by remember(device?.deviceId) { mutableStateOf(device?.lastSeenAt ?: 0) }
    var saving by remember(device?.deviceId) { mutableStateOf(false) }
    var error by remember(device?.deviceId) { mutableStateOf<String?>(null) }
    val location = finderLocation(point)
    val invalidPoint = point.isNotBlank() && location == null

    ModalBottomSheet(onDismissRequest = { if (!saving) onDismiss() }) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp).padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Text(if (device == null) "Add device" else "Edit device", style = MaterialTheme.typography.titleLarge)
            Text("Save details for one device from ${provider.label}.")
            TextButton(enabled = !saving, onClick = {
                val draft = finderBrowserDraft(provider, clipboard.getText()?.text.orEmpty())
                if (draft == null) {
                    error = "Copy one device’s details with Mux Finder capture, or enter them below."
                } else {
                    draft.name?.let { name = it }
                    draft.status?.let { status = it }
                    draft.location?.let { point = "${it.lat}, ${it.lng}" }
                    draft.lastSeenAt?.takeIf { it <= nowMillis() }?.let { lastSeenAt = it }
                    error = null
                }
            }) { Text("Paste browser capture") }
            OutlinedTextField(name, { name = it.take(80) }, label = { Text("Device name") }, singleLine = true,
                enabled = !saving, modifier = Modifier.fillMaxWidth())
            Text("Reported status", style = MaterialTheme.typography.labelLarge)
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                for ((value, caption) in listOf("unknown" to "Unknown", "online" to "Online", "offline" to "Offline")) {
                    FilterChip(selected = status == value, enabled = !saving, onClick = {
                        if (status != value) lastSeenAt = 0
                        status = value
                    }, label = { Text(caption) })
                }
            }
            if (lastSeenAt > 0) Row {
                Text("Last seen ${shortDate(lastSeenAt)}", modifier = Modifier.weight(1f),
                    style = MaterialTheme.typography.bodySmall)
                TextButton(enabled = !saving, onClick = { lastSeenAt = 0 }) { Text("Clear") }
            }
            OutlinedTextField(point, { point = it.take(512) }, label = { Text("Map point (optional)") },
                supportingText = { Text(if (invalidPoint) "Enter latitude, longitude or a Maps link with coordinates."
                    else "For example: 45.42, -75.69") },
                enabled = !saving, singleLine = true, isError = invalidPoint, modifier = Modifier.fillMaxWidth())
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            Button(enabled = !saving && name.isNotBlank() && !invalidPoint, onClick = {
                saving = true
                error = null
                scope.launch {
                    try {
                        api.saveFinderDevice(accountId, profileId, device?.deviceId, name.trim(), status, lastSeenAt, location)
                        onSaved()
                    } catch (failure: Exception) {
                        failure.rethrowCancellation()
                        error = failure.message ?: "Couldn't save the device. Try again."
                    } finally { saving = false }
                }
            }) { Text(if (saving) "Saving…" else "Save device") }
        }
    }
}
