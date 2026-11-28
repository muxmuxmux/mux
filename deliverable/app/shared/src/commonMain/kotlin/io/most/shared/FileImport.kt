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
    val exportState: String = "",
    val exportIssue: String = "",
    val folderIssue: String = "",
) {
    val needsAttention: Boolean get() = exportIssue.isNotBlank() || folderIssue.isNotBlank()

    fun requiresMetaArchiveType(network: String): Boolean =
        network in setOf("messenger", "instagram") && exportState in setOf("waiting", "complete")

    fun needsSetup(watching: Boolean?): Boolean =
        watching == false && at == 0L && exportState.isBlank() && !needsAttention

    fun progressLabel(): String? = when {
        exportIssue == "sign_in" -> "Sign in to continue the import"
        exportIssue == "error" -> "Export import needs attention"
        folderIssue == "access" -> "Check export folder access"
        folderIssue == "unreadable" -> "Couldn't read the export file"
        exportState == "waiting" -> "Waiting for export"
        exportState == "complete" && at == 0L -> "Export imported"
        else -> null
    }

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
internal expect fun ExportFolderControls(
    api: Api, accountId: String, network: String, enabled: Boolean, chooseArchiveType: Boolean,
): suspend () -> Unit

/** Null until the saved folder setting has been checked. */
@Composable
internal expect fun exportFolderConfigured(accountId: String): Boolean?

internal expect suspend fun importDirectoryFile(api: Api, accountId: String, fd: Int, incremental: Boolean): FileImportStatus

private suspend fun Api.fileImportStatus(id: String): FileImportStatus =
    client.request("directory.import_status", buildJsonObject { put("account_id", id) })

internal fun accountImportLabels(
    network: String, status: FileImportStatus?, watching: Boolean?, legacy: Boolean,
): Pair<String, String?> {
    val title = when {
        legacy -> "Earlier $network Import"
        status?.needsSetup(watching) == true -> "Set up $network import"
        else -> "$network Import"
    }
    val summary = status?.progressLabel() ?: when {
        status != null && status.at > 0 -> status.label()
        watching == true -> "Watching export folder"
        else -> null
    }
    return title to summary
}

@Composable
internal fun FileImportRow(api: Api, owner: Account, network: String, onOpen: () -> Unit) {
    val legacy = isLegacyFileImport(owner.network)
    val watching = if (legacy) false else exportFolderConfigured(owner.id)
    var status by remember(owner.id) { mutableStateOf<FileImportStatus?>(null) }
    LaunchedEffect(api, owner.id) {
        suspend fun load() {
            status = try { api.fileImportStatus(owner.id) } catch (e: Exception) { e.rethrowCancellation(); null }
        }
        load()
        api.client.events.collect { if (it.type() == "directory.import_changed") load() }
    }
    val (title, summary) = accountImportLabels(networkLabel(network), status, watching, legacy)
    val needsAttention = status?.needsAttention == true || owner.attention?.fix == "account_export"
    AccountImportEntry(title, summary, needsAttention, icon = { NetworkIcon(network, 20) }, onOpen = onOpen)
}

@Composable
internal fun AccountImportEntry(
    title: String, summary: String?, needsAttention: Boolean = false,
    icon: @Composable () -> Unit, onOpen: () -> Unit,
) {
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).clickable(onClick = onOpen).padding(horizontal = 16.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically) {
        icon()
        Column(Modifier.weight(1f).padding(start = 14.dp)) {
            Text(title, style = MaterialTheme.typography.bodyLarge)
            if (summary != null) Text(summary, style = MaterialTheme.typography.bodySmall,
                color = if (needsAttention) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Icon(SettingsGlyphs.Chevron, contentDescription = null, modifier = Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
internal fun FileImportPanel(api: Api, accountId: String, network: String, onDone: () -> Unit,
    legacy: Boolean = false, accountName: String = "") {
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
    suspend fun importFile(fd: Int, incremental: Boolean) {
        busy = true
        error = null
        try {
            status = importDirectoryFile(api, accountId, fd, incremental)
        } finally {
            busy = false
        }
    }
    val pick = rememberExportPicker(onPick = { fd -> importFile(fd, incremental = false) },
        onError = { error = it })
    val pickMonthly = rememberExportPicker(onPick = { fd ->
        importFile(fd, incremental = true)
    }, onError = { error = it })
    val browser = LocalUriHandler.current
    val guide = AccountExportGuide.forNetwork(network)
    val watching = if (legacy) false else exportFolderConfigured(accountId)
    val canSetUp = !legacy && guide != null
    val chooseArchiveType = !legacy && status.requiresMetaArchiveType(network)
    val setupFirst = canSetUp && status.needsSetup(watching)
    val startSetup: () -> Unit = {
        if (guide != null) {
            error = null
            runCatching {
                val open = AccountExportBrowserHook.open
                if (open != null) open(guide, accountId, accountName) else browser.openUri(guide.url)
            }.onFailure { error = "Couldn’t open the ${guide.provider} export page" }
        }
    }
    val title = "${networkLabel(network)} Import"

    if (viewArchive) {
        LinkedInArchivePanel(api, accountId, status, onBack = { viewArchive = false })
        return
    }
    var stopWatching: suspend () -> Unit = {}
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text(title, style = MaterialTheme.typography.titleMedium)
        if (setupFirst) Button(onClick = startSetup, enabled = !busy) { Text("Start browser setup") }
        if (!legacy) {
            val label = when {
                busy -> "Reading…"
                chooseArchiveType -> "Choose full archive"
                else -> "Choose file"
            }
            if (setupFirst) TextButton(onClick = pick, enabled = !busy) { Text(label) }
            else Button(onClick = pick, enabled = !busy) { Text(label) }
            if (chooseArchiveType) {
                TextButton(onClick = pickMonthly, enabled = !busy) { Text("Choose monthly archive") }
                Text("Use the monthly option for a date-limited export. It keeps people from earlier imports.",
                    style = MaterialTheme.typography.bodySmall)
            }
        }
        if (canSetUp && !setupFirst) TextButton(onClick = startSetup, enabled = !busy) { Text("Start browser setup") }
        status.progressLabel()?.let { label ->
            Text(label, style = MaterialTheme.typography.bodySmall,
                color = if (status.needsAttention) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (status.at > 0L) Text(status.label(), style = MaterialTheme.typography.bodySmall)
        error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        if (legacy) {
            Text("This import was saved before imports belonged to individual accounts.")
        } else if (network == "linkedin") {
            guide?.let { Text(it.instructions) }
            Text("Mux imports connections, messages and invitations from the ZIP. New exports may omit connection emails, companies and job titles.")
            Text("When LinkedIn emails you, download the archive within 72 hours. Choose the ZIP or Connections.csv, or save it in your export folder.")
        } else if (network == "instagram") {
            guide?.let { Text(it.instructions) }
            if (!chooseArchiveType) Text("When Meta has prepared the export, choose the ZIP or save it in your export folder.")
        } else {
            guide?.let { Text(it.instructions) }
            if (!chooseArchiveType) Text("When Facebook makes the archive available, choose the ZIP or friends JSON, or save it in your export folder.")
        }
        if (!legacy) stopWatching = ExportFolderControls(api, accountId, network, enabled = !busy, chooseArchiveType = chooseArchiveType)
        if (network == "linkedin" && (status.messages > 0 || status.invitations > 0)) {
            TextButton(onClick = { viewArchive = true }, enabled = !busy) { Text("View archive") }
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            if (status.at > 0L || status.exportState.isNotBlank()) {
                TextButton(onClick = { forgetting = true }, enabled = !busy) { Text("Forget") }
            }
            TextButton(onClick = onDone, enabled = !busy) { Text("Done") }
        }
    }
    if (forgetting) AlertDialog(
        onDismissRequest = { forgetting = false },
        title = { Text("Forget this import?") },
        text = { Text("Mux stops export setup and removes imported people, facts and archive history. Your live chats stay here.") },
        confirmButton = { TextButton(onClick = {
            forgetting = false
            busy = true
            error = null
            scope.launch {
                try {
                    stopWatching()
                    status = api.client.request("directory.remove_import", buildJsonObject { put("account_id", accountId) })
                    if (guide != null) AccountExportBrowserHook.forgetSetup?.invoke(guide, accountId)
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
