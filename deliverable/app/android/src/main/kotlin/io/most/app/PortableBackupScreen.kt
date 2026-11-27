package io.most.app

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy

@Composable
internal fun BackupFirstLaunch(onOpen: () -> Unit, onRestore: () -> Unit, onDiscard: () -> Unit, onConfirm: () -> Unit) {
    LaunchedEffect(PortableBackup.ready) {
        if (PortableBackup.ready) onOpen()
    }
    MaterialTheme {
        Scaffold { padding ->
            Column(
                Modifier.padding(padding).verticalScroll(rememberScrollState()).padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                Text("Set up most", style = MaterialTheme.typography.headlineMedium)
                val preview = PortableBackup.preview
                if (preview == null) {
                    Button(onClick = onOpen, enabled = !PortableBackup.working) { Text("Set up without restoring") }
                    Text("Restore Google Photos backup", style = MaterialTheme.typography.titleLarge)
                    Text(PortableBackup.Scope)
                    Text("Chat history, mail, other attachments and account sessions stay on the old phone.")
                    OutlinedTextField(PortableBackup.code, { PortableBackup.code = it.take(64) },
                        enabled = !PortableBackup.working, singleLine = true, label = { Text("Recovery code") },
                        visualTransformation = PasswordVisualTransformation())
                    Button(onClick = onRestore, enabled = !PortableBackup.working && PortableBackup.code.isNotBlank()) {
                        Text("Choose encrypted backup")
                    }
                } else {
                    Text("Restore verified Google Photos backup?", style = MaterialTheme.typography.titleLarge)
                    Text(PortableBackup.Scope)
                    Text("${preview.files} files · ${preview.bytes} bytes")
                    Text("Allow photo access after setup to match local photos. Sign in again to connect your accounts.")
                    Button(onClick = onConfirm, enabled = !PortableBackup.working) { Text("Restore and open most") }
                    TextButton(onClick = onDiscard, enabled = !PortableBackup.working) { Text("Cancel restore") }
                }
                if (PortableBackup.working) LinearProgressIndicator(Modifier.fillMaxWidth())
                if (PortableBackup.message.isNotBlank()) Text(PortableBackup.message)
            }
        }
    }
}

@Composable
internal fun BackupExportDialog(onPick: () -> Unit) {
    if (!PortableBackup.exportOpen) return
    AlertDialog(
        onDismissRequest = PortableBackup::closeExport,
        title = { Text("Export Google Photos backup") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(PortableBackup.Scope)
                Text("Account sessions, messages and original gallery files stay on this phone or with their provider.")
                if (PortableBackup.code.isNotBlank()) SelectionContainer { Text(PortableBackup.code) }
                if (PortableBackup.working) LinearProgressIndicator(Modifier.fillMaxWidth())
                if (PortableBackup.message.isNotBlank()) Text(PortableBackup.message)
            }
        },
        confirmButton = {
            TextButton(onClick = onPick, enabled = !PortableBackup.working && PortableBackup.code.isNotBlank()) {
                Text("Save encrypted backup")
            }
        },
        dismissButton = { TextButton(onClick = PortableBackup::closeExport, enabled = !PortableBackup.working) { Text("Close") } },
        properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
    )
}

@Composable
internal fun BackupRestoredDialog() {
    if (!PortableBackup.ready) return
    AlertDialog(
        onDismissRequest = PortableBackup::acknowledgeRestore,
        title = { Text("Google Photos backup restored") },
        text = { Text("Allow photo access in Google Photos settings to match this phone’s gallery to the restored index.") },
        confirmButton = { TextButton(onClick = PortableBackup::acknowledgeRestore) { Text("Done") } },
    )
}
