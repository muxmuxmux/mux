package io.most.app

import android.content.Context
import android.net.Uri
import android.text.format.Formatter
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy
import java.text.DateFormat
import java.util.Date
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.jsonPrimitive

internal object BackupSchedulePanel {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    var visible by mutableStateOf(false)
        private set
    var busy by mutableStateOf(false)
        private set
    var state by mutableStateOf<ScheduledBackup.Schedule?>(null)
        private set
    var tree by mutableStateOf<Uri?>(null)
        private set
    private var grantFlags = 0
    var recovery by mutableStateOf("")
        private set
    var confirmedCode by mutableStateOf(false)
    var keep by mutableStateOf(DefaultBackupRetention.toString())
    var notice by mutableStateOf("")
    var askDisable by mutableStateOf(false)

    var trackingReview by mutableStateOf<ScheduledBackup.TrackingReview?>(null)
        private set

    fun reviewTracking(context: Context) = run("Tracking could not be checked. Try again when the folder and schedule are available.") {
        val review = ScheduledBackup.reviewTracking(context)
        if (review.candidates.isNotEmpty() || review.resume) trackingReview = review
        else notice = "No records are eligible to forget."
    }

    fun cancelTrackingReview() {
        if (!busy) trackingReview = null
    }

    fun confirmTrackingRecovery(context: Context) = run("Tracking could not be updated. Try again from the schedule.") {
        val review = checkNotNull(trackingReview)
        val number = ScheduledBackup.recoverTracking(context, review)
        state = withContext(Dispatchers.IO) { ScheduledBackup.get(context) }
        trackingReview = null
        notice = when {
            number > 0 -> "Forgot $number tracking records. Backup files stay in the folder."
            review.resume -> "The daily schedule was resumed. Existing backup files were kept."
            else -> "No records were forgotten."
        }
    }

    fun ensureRegistration(context: Context) {
        scope.launch { runCatching { ScheduledBackup.reconcileJob(context) } }
    }

    fun open(context: Context) {
        if (visible) return
        visible = true
        refresh(context)
    }

    fun close() {
        if (busy) return
        visible = false
        state = null
        keep = DefaultBackupRetention.toString()
        tree = null
        grantFlags = 0
        recovery = ""
        confirmedCode = false
        notice = ""
        askDisable = false
        trackingReview = null
    }

    fun select(uri: Uri?, flags: Int) {
        if (uri != null) {
            tree = uri
            grantFlags = flags
        }
    }

    fun refresh(context: Context) = run {
        ScheduledBackup.reconcileJob(context)
        state = withContext(Dispatchers.IO) { ScheduledBackup.get(context) }
        keep = (state?.keep ?: DefaultBackupRetention).toString()
        if (state == null && recovery.isEmpty()) {
            recovery = withContext(Dispatchers.IO) { PortableBackup.call(context, "code").jsonPrimitive.content }
        }
    }

    fun reveal(context: Context) = run { recovery = ScheduledBackup.reveal(context) }

    fun enable(context: Context) = run("Could not start backups. Choose a folder with persistent read and write access.") {
        check(confirmedCode)
        ScheduledBackup.enable(context, checkNotNull(tree), grantFlags, recovery, checkNotNull(keep.toIntOrNull()))
        state = withContext(Dispatchers.IO) { ScheduledBackup.get(context) }
        tree = null
        recovery = ""
        confirmedCode = false
    }

    fun updateKeep(context: Context) = run {
        ScheduledBackup.updateKeep(context, checkNotNull(keep.toIntOrNull()))
        state = withContext(Dispatchers.IO) { ScheduledBackup.get(context) }
        notice = "Retention applies after the next verified backup."
    }

    fun disable(context: Context) = run {
        ScheduledBackup.disable(context)
        state = null
        keep = DefaultBackupRetention.toString()
        recovery = ""
        confirmedCode = false
        tree = null
        askDisable = false
        notice = "Schedule off. Existing backup documents were kept."
        recovery = withContext(Dispatchers.IO) { PortableBackup.call(context, "code").jsonPrimitive.content }
    }

    private fun run(error: String = "The schedule could not be updated.", action: suspend () -> Unit) {
        if (busy) return
        busy = true
        notice = ""
        scope.launch {
            try {
                action()
            } catch (_: Exception) {
                notice = error
            } finally {
                busy = false
            }
        }
    }
}

@Composable
internal fun BackupScheduleDialog(context: Context, onChooseFolder: () -> Unit) {
    if (!BackupSchedulePanel.visible) return
    val panel = BackupSchedulePanel
    val state = panel.state
    val keep = panel.keep.toIntOrNull()?.takeIf { it in 1..10 }
    val review = panel.trackingReview
    if (review != null) {
        AlertDialog(
            onDismissRequest = panel::cancelTrackingReview,
            title = { Text("Update backup tracking?") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (review.candidates.isNotEmpty()) {
                        Text("Forget up to ${review.candidates.size} records for files the app can no longer verify. Any files that still exist stay in the folder and will no longer be eligible for automatic cleanup.")
                    }
                    if (review.resume) Text("Resume the daily schedule after an interrupted or unverified attempt.")
                    if (panel.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                    if (panel.notice.isNotEmpty()) Text(panel.notice)
                }
            },
            confirmButton = { TextButton(enabled = !panel.busy, onClick = { panel.confirmTrackingRecovery(context) }) { Text("Confirm") } },
            dismissButton = { TextButton(enabled = !panel.busy, onClick = panel::cancelTrackingReview) { Text("Cancel") } },
            properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
        )
        return
    }
    if (panel.askDisable) {
        AlertDialog(
            onDismissRequest = { if (!panel.busy) panel.askDisable = false },
            title = { Text("Turn scheduled backups off?") },
            text = { Text("Existing files stay in the folder. Android’s folder access is kept because other features may use it. Keep the recovery code you saved to open the files later.") },
            confirmButton = { TextButton(enabled = !panel.busy, onClick = { panel.disable(context) }) { Text("Turn off") } },
            dismissButton = { TextButton(enabled = !panel.busy, onClick = { panel.askDisable = false }) { Text("Cancel") } },
            properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
        )
        return
    }
    AlertDialog(
        onDismissRequest = panel::close,
        title = { Text("Scheduled Google Photos backups") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(PortableBackup.Scope)
                if (state == null) {
                    Text("Back up once a day when Android can run the job.")
                    TextButton(onClick = onChooseFolder, enabled = !panel.busy) {
                        Text(if (panel.tree == null) "Choose destination folder" else "Choose a different folder")
                    }
                    if (panel.tree != null) Text("Destination folder selected")
                } else {
                    Text(if (state.needsAttention) "Paused after a verification failure" else "Daily schedule enabled")
                    if (state.lastSuccess > 0) Text("Last verified · " + DateFormat.getDateTimeInstance().format(Date(state.lastSuccess)))
                    Text("${state.copies.size} tracked copies")
                    if (state.status.isNotEmpty()) Text(state.status)
                    if (state.needsAttention || state.pendingWrite || state.copies.isNotEmpty()) {
                        TextButton(onClick = { panel.reviewTracking(context) }, enabled = !panel.busy) {
                            Text("Review backup tracking")
                        }
                    }
                    Row {
                        TextButton(onClick = { panel.refresh(context) }, enabled = !panel.busy) { Text("Refresh") }
                        if (panel.recovery.isEmpty()) {
                            TextButton(onClick = { panel.reveal(context) }, enabled = !panel.busy) { Text("Show recovery code") }
                        }
                    }
                }
                if (panel.recovery.isNotBlank()) {
                    Text("Save the recovery code separately from your backup files.")
                    SelectionContainer { Text(panel.recovery) }
                    if (state == null) Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(panel.confirmedCode, { panel.confirmedCode = it }, enabled = !panel.busy)
                        Text("I saved the recovery code")
                    }
                }
                OutlinedTextField(panel.keep, { if (it.length <= 2 && it.all { ch -> ch in '0'..'9' }) panel.keep = it },
                    singleLine = true, label = { Text("Recent verified backups to keep · 1–10") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number), enabled = !panel.busy)
                if (keep != null) {
                    val latestBytes = state?.copies?.lastOrNull()?.bytes
                    val retainedBytes = estimatedBackupRetentionBytes(keep, latestBytes)
                    if (latestBytes != null && retainedBytes != null) {
                        val perCopy = Formatter.formatFileSize(context, latestBytes)
                        val total = Formatter.formatFileSize(context, retainedBytes)
                        Text("Estimated space for $keep copies: $total ($perCopy per copy based on the last verified backup). Sizes vary. The next backup needs extra space before cleanup.")
                    } else {
                        Text("A space estimate will appear after the first verified backup.")
                    }
                }
                if (panel.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                if (panel.notice.isNotEmpty()) Text(panel.notice)
            }
        },
        confirmButton = {
            if (state == null) {
                TextButton(enabled = !panel.busy && panel.tree != null && keep != null && panel.confirmedCode,
                    onClick = { panel.enable(context) }) { Text("Turn on") }
            } else {
                TextButton(enabled = !panel.busy && keep != null && keep != state.keep,
                    onClick = { panel.updateKeep(context) }) { Text("Save retention") }
            }
        },
        dismissButton = {
            Row {
                if (state != null) TextButton(enabled = !panel.busy, onClick = { panel.askDisable = true }) { Text("Turn off") }
                TextButton(enabled = !panel.busy, onClick = panel::close) { Text("Close") }
            }
        },
        properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
    )
}
