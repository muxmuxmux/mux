package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.TextButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.coroutines.flow.MutableStateFlow

enum class ExchangeFolder { Inbox, Outbox }

data class ExchangeFolders(
    val inbox: String? = null,
    val outbox: String? = null,
    val status: String? = null,
    val busy: Boolean = false,
)

object SettingsExchangeHook {
    val folders = MutableStateFlow(ExchangeFolders())
    var pick: ((ExchangeFolder) -> Unit)? = null
    var clear: ((ExchangeFolder) -> Unit)? = null
    var sync: (() -> Unit)? = null
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun MuxArchiveScreen(client: CoreClient, onBack: () -> Unit) {
    val host = ArchiveTransferHook.host
    val schedule = ArchiveScheduleHook.controller
    val scheduleState = schedule?.state?.collectAsState()?.value
    val active = LocalProfiles.current?.active ?: GlobalProfileId
    val scope = rememberCoroutineScope()
    var importFile by remember { mutableStateOf<ArchiveInput?>(null) }
    var scheduling by remember { mutableStateOf<Boolean?>(null) }
    var exporting by remember { mutableStateOf(false) }
    var choosing by remember { mutableStateOf(false) }
    var status by remember { mutableStateOf("") }
    val keys = remember { ArchiveKeyDialogState() }
    val keyBusy = keys.busy
    Scaffold(topBar = { TopAppBar(title = { Text("Mux") }, navigationIcon = { BackIconButton(onBack) }) }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState())) {
            ArchiveHeading("Import")
            SettingsRow("Import", "Choose an archive and review its destination", enabled = host != null && !choosing,
                onClick = {
                    if (host != null && !choosing) {
                        choosing = true
                        scope.launch {
                            try {
                                importFile = host.chooseImport()
                            } catch (e: Exception) {
                                e.rethrowCancellation()
                                status = "Could not read the selected archive."
                            } finally {
                                choosing = false
                            }
                        }
                    }
                })
            SettingsRow("Scheduled import", enabled = schedule != null, onClick = { scheduling = true })
            ArchiveHeading("Export")
            SettingsRow("Export", "Save an encrypted archive", enabled = host != null && !exporting && !keyBusy,
                onClick = {
                    if (host != null && !exporting && !keyBusy) {
                        exporting = true
                        scope.launch {
                            try {
                                if (host.export()) status = "Archive saved and verified."
                            } catch (e: Exception) {
                                e.rethrowCancellation()
                                status = "Could not verify the export."
                            } finally {
                                exporting = false
                            }
                        }
                    }
                })
            SettingsRow("Scheduled export", enabled = schedule != null, onClick = { scheduling = false })
            SettingsRow("Reveal export key", enabled = host != null && !keyBusy && !exporting, onClick = {
                keys.run(scope) {
                    val value = client.call("archive.key.reveal").jsonObject["encryption_key"]?.jsonPrimitive?.contentOrNull
                    keys.secret = ArchiveRevealedKey("Export key", checkNotNull(value))
                }
            })
            if (scheduleState?.hasPreviousExportKey == true) {
                SettingsRow("Reveal previous backup recovery code", enabled = host != null && !keyBusy, onClick = {
                    keys.run(scope) {
                        keys.secret = ArchiveRevealedKey("Previous backup recovery code",
                            checkNotNull(schedule?.revealPreviousExportKey()))
                    }
                })
            }
            SettingsRow("Rotate export key",
                enabled = host != null && schedule != null && !keyBusy && !exporting &&
                    scheduleState?.exportSchedule?.running != true,
                onClick = { keys.confirmRotation = true })
            if (exporting || choosing) LinearProgressIndicator(Modifier.fillMaxWidth())
            if (status.isNotBlank()) Text(status, Modifier.padding(16.dp))
            keys.error?.let { Text(it, Modifier.padding(16.dp)) }
        }
    }
    importFile?.let { file ->
        ArchiveImportDialog(client, file, active, host, onClose = { importFile = null })
    }
    scheduling?.let { importing ->
        if (schedule != null) ArchiveScheduleDialog(schedule, importing, active, onClose = { scheduling = null })
    }
    ArchiveKeyDialogs(host, keys, onRotate = {
        keys.run(scope) {
            checkNotNull(schedule).rotateExportKey()
            status = "Export key rotated."
        }
    })
}

@Composable
private fun ArchiveHeading(label: String) {
    Text(label, Modifier.padding(start = 16.dp, top = 16.dp, bottom = 4.dp), style = MaterialTheme.typography.titleMedium)
}

private class ArchiveRevealedKey(val title: String, val value: String)

private class ArchiveKeyDialogState {
    var secret by mutableStateOf<ArchiveRevealedKey?>(null)
    var confirmRotation by mutableStateOf(false)
    var error by mutableStateOf<String?>(null)
    var busy by mutableStateOf(false)

    fun run(scope: CoroutineScope, action: suspend () -> Unit) {
        if (busy) return
        busy = true
        error = null
        scope.launch {
            try {
                action()
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = "Could not access the export key."
            } finally {
                busy = false
            }
        }
    }
}

@Composable
private fun ArchiveKeyDialogs(host: ArchiveTransferHost?, state: ArchiveKeyDialogState, onRotate: () -> Unit) {
    state.secret?.let { secret ->
        DisposableEffect(host) {
            host?.protectKey(true)
            onDispose { host?.protectKey(false) }
        }
        AlertDialog(
            onDismissRequest = { state.secret = null },
            title = { Text(secret.title) },
            text = { SelectionContainer { Text(secret.value) } },
            confirmButton = { TextButton(onClick = { state.secret = null }) { Text("Hide key") } },
        )
    }
    if (state.confirmRotation) AlertDialog(
        onDismissRequest = { state.confirmRotation = false },
        title = { Text("Rotate export key?") },
        text = { Text("Keep the previous key. You still need it to open every archive encrypted with that key.") },
        dismissButton = { TextButton(onClick = { state.confirmRotation = false }) { Text("Cancel") } },
        confirmButton = {
            TextButton(onClick = {
                state.confirmRotation = false
                onRotate()
            }) { Text("Rotate key") }
        },
    )
}

@Composable
private fun ArchiveImportDialog(
    client: CoreClient,
    input: ArchiveInput,
    active: String,
    host: ArchiveTransferHost?,
    onClose: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var key by remember(input) { mutableStateOf("") }
    var chosen by remember(input) { mutableStateOf(archiveCategories.keys.toSet()) }
    var review by remember(input) { mutableStateOf<ArchiveReview?>(null) }
    var reviewedProfile by remember(input) { mutableStateOf<String?>(null) }
    var applied by remember(input) { mutableStateOf<ArchiveApplied?>(null) }
    var error by remember(input) { mutableStateOf<String?>(null) }
    var busy by remember(input) { mutableStateOf(false) }
    val destination = archiveDestination(active)
    val proof = review
    val keyVisible = proof == null && applied == null
    DisposableEffect(input) {
        onDispose { input.remove() }
    }
    DisposableEffect(host, keyVisible) {
        if (keyVisible) host?.protectKey(true)
        onDispose { if (keyVisible) host?.protectKey(false) }
    }
    fun run(action: suspend () -> Unit) {
        if (busy) return
        busy = true
        error = null
        scope.launch {
            try {
                action()
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = archiveImportIssue(e)
            } finally {
                busy = false
            }
        }
    }
    fun verify() = run {
        val previous = review
        review = null
        if (previous != null) client.discardArchive(previous)
        review = client.reviewArchive(input, key, active, chosen)
        reviewedProfile = active
    }
    fun close() {
        if (busy) return
        val staged = review
        if (staged == null) onClose() else run {
            try {
                client.discardArchive(staged)
            } finally {
                onClose()
            }
        }
    }
    LaunchedEffect(input) { verify() }
    val ready = proof != null && reviewedProfile == active && proof.profileId == destination && proof.selection.categories == chosen
    AlertDialog(
        onDismissRequest = ::close,
        title = { Text(if (applied == null) "Import" else "Archive imported") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                val result = applied
                when {
                    result != null -> {
                        Text("Imported data appears in Contacts, chat history, Graph and Map.")
                        result.added.forEach { (category, count) ->
                            if (count > 0) Text("${archiveCategoryName(category)} · $count added")
                        }
                        if (result.added.values.none { it > 0 }) Text("No new records were added.")
                    }
                    proof != null -> {
                        Text("Destination · ${proof.profileName}")
                        archiveCategories.forEach { (id, label) ->
                            val count = proof.counts[id]
                            BackupSelectionRow(if (count == null) label else "$label · $count", id in chosen, !busy) { selected ->
                                chosen = if (selected) chosen + id else chosen - id
                            }
                        }
                        proof.counts["accounts"]?.let { Text("Account descriptors · $it") }
                        if (proof.unsupported.values.any { it > 0 }) {
                            Text("Stays in the archive")
                            proof.unsupported.forEach { (id, count) ->
                                if (count > 0) Text("${archiveCategoryName(id)} · $count")
                            }
                        }
                    }
                    else -> OutlinedTextField(key, { key = it }, label = { Text("Encryption key") },
                        enabled = !busy, singleLine = true, visualTransformation = PasswordVisualTransformation())
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
            }
        },
        dismissButton = { if (applied == null) TextButton(enabled = !busy, onClick = ::close) { Text("Cancel") } },
        confirmButton = {
            when {
                applied != null -> TextButton(onClick = ::close) { Text("Done") }
                ready && proof != null -> TextButton(enabled = !busy, onClick = {
                    run {
                        applied = client.applyArchive(proof, destination, chosen)
                        review = null
                        key = ""
                        HubRefreshRequests.request()
                    }
                }) { Text("Import into current library") }
                else -> TextButton(enabled = !busy, onClick = ::verify) {
                    Text(if (proof == null) "Verify archive" else "Review selection")
                }
            }
        },
    )
}

private fun archiveCategoryName(category: String): String =
    archiveCategories[category] ?: if (category == "accounts") "Account descriptors" else archiveLabel(category)

private fun archiveImportIssue(error: Exception): String = when ((error as? CoreError)?.code) {
    "archive_empty" -> "The archive is empty."
    "archive_incomplete" -> "The archive is incomplete. Wait for the full file and try again."
    "archive_unsupported" -> "This archive format is unsupported."
    "archive_key_required", "archive_wrong_key" -> "Enter the encryption key for this archive."
    "archive_wrong_profile", "archive_review_expired", "archive_mismatch" -> "Review this archive and destination again."
    "archive_unavailable", "archive_corrupt" -> "The archive is unreadable."
    else -> "Could not verify or import this archive. Check the file, key and destination."
}
