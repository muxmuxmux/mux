package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class FileImportStatus(
    val people: Int = 0,
    val at: Long = 0,
    val messages: Int = 0,
    val invitations: Int = 0,
) {
    fun label(): String {
        if (at == 0L) return "Set up import"
        val records = buildList {
            if (people > 0 || messages == 0 && invitations == 0) {
                add("$people ${if (people == 1) "person" else "people"}")
            }
            if (messages > 0) add("$messages ${if (messages == 1) "message" else "messages"}")
            if (invitations > 0) add("$invitations ${if (invitations == 1) "invitation" else "invitations"}")
        }
        return (records + friendlyTime(at, MinuteClock.now)).joinToString(" · ")
    }
}

internal fun fileImportNetwork(network: String): String? = when (network) {
    "linkedin", "linkedinexport" -> "linkedin"
    "messenger", "fbexport" -> "messenger"
    "instagram" -> "instagram"
    else -> null
}

internal fun isLegacyFileImport(network: String): Boolean = network == "fbexport" || network == "linkedinexport"

@Composable
internal expect fun rememberExportPicker(onPick: suspend (Int) -> Unit, onError: (String) -> Unit): () -> Unit

@Composable
internal expect fun ExportFolderControls(api: Api, accountId: String, network: String, enabled: Boolean): suspend () -> Unit

internal expect suspend fun importDirectoryFile(api: Api, accountId: String, fd: Int): FileImportStatus

private suspend fun Api.fileImportStatus(id: String): FileImportStatus =
    client.request("directory.import_status", buildJsonObject { put("account_id", id) })

@Composable
internal fun FileImportRow(api: Api, owner: Account, network: String, onOpen: () -> Unit) {
    var status by remember(owner.id) { mutableStateOf<FileImportStatus?>(null) }
    LaunchedEffect(api, owner.id) {
        suspend fun load() {
            status = try { api.fileImportStatus(owner.id) } catch (e: Exception) { e.rethrowCancellation(); null }
        }
        load()
        api.client.events.collect { if (it.type() == "directory.import_changed") load() }
    }
    val title = if (isLegacyFileImport(owner.network)) "Earlier ${networkLabel(network)} Import" else "${networkLabel(network)} Import"
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).clickable(onClick = onOpen).padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        NetworkIcon(network, 20)
        Column(Modifier.weight(1f).padding(start = 14.dp)) {
            Text(title, style = MaterialTheme.typography.bodyLarge)
            Text(listOfNotNull(owner.remoteName.takeIf { !isLegacyFileImport(owner.network) && it.isNotBlank() }, status?.label()).joinToString(" · "),
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Icon(SettingsGlyphs.Chevron, contentDescription = null, modifier = Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
internal fun FileImportPanel(api: Api, accountId: String, network: String, onDone: () -> Unit,
    legacy: Boolean = false) {
    var status by remember(accountId) { mutableStateOf(FileImportStatus()) }
    var error by remember(accountId) { mutableStateOf<String?>(null) }
    var busy by remember(accountId) { mutableStateOf(false) }
    var forgetting by remember(accountId) { mutableStateOf(false) }
    var viewArchive by remember(accountId) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(api, accountId) {
        suspend fun load() {
            try { status = api.fileImportStatus(accountId) } catch (e: Exception) { e.rethrowCancellation(); error = "Couldn't read import status" }
        }
        load()
        api.client.events.collect { if (it.type() == "directory.import_changed") load() }
    }
    val pick = rememberExportPicker(onPick = { fd ->
        busy = true
        error = null
        try {
            status = importDirectoryFile(api, accountId, fd)
        } finally {
            busy = false
        }
    }, onError = { error = it })
    val browser = LocalUriHandler.current
    val title = "${networkLabel(network)} Import"

    if (viewArchive) {
        LinkedInArchivePanel(api, accountId, status, onBack = { viewArchive = false })
        return
    }
    var stopWatching: suspend () -> Unit = {}
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text(title, style = MaterialTheme.typography.titleMedium)
        if (legacy) {
            Text("This import was saved before imports belonged to individual accounts.")
        } else if (network == "linkedin") {
            Text("Choose Download larger data archive, then Request archive. It includes Connections. If LinkedIn asks you to use a desktop, go to Settings › Data Privacy › Download your data there.")
            Text("Mux imports connections, messages and invitations from the ZIP. New exports may omit connection emails, companies and job titles.")
            Text("When LinkedIn emails you, download the archive within 72 hours. Save it in your export folder or choose the ZIP or Connections.csv below.")
            TextButton(onClick = {
                runCatching { browser.openUri("https://www.linkedin.com/mypreferences/m/download-my-data/") }
                    .onFailure { error = "Couldn't open the LinkedIn export page" }
            }, enabled = !busy) { Text("Open LinkedIn export page") }
        } else if (network == "instagram") {
            Text("In Accounts Center, open Your information and permissions › Export your information. Choose this Instagram profile and Export to device. Set the date range to All time, select JSON, and include Followers and following.")
            Text("When Meta has prepared the export, save the ZIP in your export folder or choose it below.")
            TextButton(onClick = {
                runCatching { browser.openUri("https://accountscenter.instagram.com/info_and_permissions/") }
                    .onFailure { error = "Couldn't open Instagram Accounts Center" }
            }, enabled = !busy) { Text("Open Instagram Accounts Center") }
        } else {
            Text("In Accounts Center, open Your information and permissions › Export your information. Confirm the Facebook profile for this Messenger account. Choose a device export in JSON, with Friends and followers if offered.")
            Text("When Facebook makes the archive available, save it in your export folder or choose the ZIP or friends JSON below.")
            TextButton(onClick = {
                runCatching { browser.openUri("https://accountscenter.facebook.com/info_and_permissions/") }
                    .onFailure { error = "Couldn't open Facebook Accounts Center" }
            }, enabled = !busy) { Text("Open Facebook Accounts Center") }
        }
        if (!legacy) stopWatching = ExportFolderControls(api, accountId, network, enabled = !busy)
        if (status.at > 0L) Text(status.label(), style = MaterialTheme.typography.bodySmall)
        if (network == "linkedin" && (status.messages > 0 || status.invitations > 0)) {
            TextButton(onClick = { viewArchive = true }, enabled = !busy) { Text("View archive") }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        Row(verticalAlignment = Alignment.CenterVertically) {
            if (!legacy) Button(onClick = pick, enabled = !busy) { Text(if (busy) "Reading…" else "Choose file") }
            if (status.at > 0L) TextButton(onClick = { forgetting = true }, enabled = !busy) { Text("Forget") }
            TextButton(onClick = onDone, enabled = !busy) { Text("Done") }
        }
    }
    if (forgetting) AlertDialog(
        onDismissRequest = { forgetting = false },
        title = { Text("Forget this import?") },
        text = { Text("Imported people, facts and archive history will be removed. Your live chats stay here.") },
        confirmButton = { TextButton(onClick = {
            forgetting = false
            busy = true
            error = null
            scope.launch {
                try {
                    stopWatching()
                    status = api.client.request("directory.remove_import", buildJsonObject { put("account_id", accountId) })
                    if (legacy) onDone()
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = "Couldn't forget this import"
                } finally {
                    busy = false
                }
            }
        }) { Text("Forget") } },
        dismissButton = { TextButton(onClick = { forgetting = false }) { Text("Cancel") } },
    )
}
