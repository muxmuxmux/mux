package io.most.app

import android.content.Context
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy
import java.text.DateFormat
import java.util.Date

@Composable
internal fun BackupHistoryScreen(
    context: Context,
    onExport: () -> Unit,
    onOpen: () -> Unit,
    onSaveAttachment: (String) -> Unit,
) {
    val screen = BackupHistory.screen ?: return
    var confirmAttachment by remember { mutableStateOf<String?>(null) }
    Dialog(
        onDismissRequest = { BackupHistory.close(context) },
        properties = DialogProperties(usePlatformDefaultWidth = false, securePolicy = SecureFlagPolicy.SecureOn),
    ) {
        Surface(Modifier.fillMaxSize()) {
            Column(Modifier.fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text("Portable history", Modifier.weight(1f), style = MaterialTheme.typography.titleLarge)
                    TextButton(enabled = !BackupHistory.busy, onClick = { BackupHistory.close(context) }) { Text("Close") }
                }
                if (BackupHistory.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                if (BackupHistory.message.isNotBlank()) Text(BackupHistory.message, style = MaterialTheme.typography.bodySmall)
                when (screen) {
                    BackupHistory.Screen.Viewer -> HistoryViewer(context, onSave = { confirmAttachment = it })
                    else -> Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()),
                        verticalArrangement = Arrangement.spacedBy(12.dp)) {
                        Text(BackupHistory.Coverage)
                        Text("The archive opens separately from your inbox and accounts.")
                        when (screen) {
                            BackupHistory.Screen.Choose -> {
                                Button(onClick = { BackupHistory.exportPrompt(context) }) { Text("Export encrypted history") }
                                TextButton(onClick = BackupHistory::openPrompt) { Text("Open a history document") }
                            }
                            BackupHistory.Screen.Export -> {
                                Text("Up to 50,000 entries and 1 GiB, with separate limits on summary text and the index.",
                                    style = MaterialTheme.typography.bodySmall)
                                if (BackupHistory.code.isNotBlank()) SelectionContainer { Text(BackupHistory.code) }
                                Button(enabled = !BackupHistory.busy && BackupHistory.code.isNotBlank(), onClick = onExport) {
                                    Text("Choose where to save")
                                }
                            }
                            BackupHistory.Screen.Open -> {
                                OutlinedTextField(
                                    BackupHistory.code, { BackupHistory.code = it.take(64) },
                                    enabled = !BackupHistory.busy,
                                    singleLine = true,
                                    label = { Text("Recovery code") },
                                    visualTransformation = PasswordVisualTransformation(),
                                )
                                Button(enabled = !BackupHistory.busy && BackupHistory.code.isNotBlank(), onClick = onOpen) {
                                    Text("Choose encrypted history")
                                }
                            }
                            BackupHistory.Screen.Viewer -> Unit
                        }
                    }
                }
            }
        }
    }
    confirmAttachment?.let { digest ->
        AlertDialog(
            onDismissRequest = { confirmAttachment = null },
            title = { Text("Save an attachment copy?") },
            text = { Text("The attachment will be saved as a separate, unencrypted file at the location you choose.") },
            confirmButton = { TextButton(onClick = {
                confirmAttachment = null
                onSaveAttachment(digest)
            }) { Text("Choose location") } },
            dismissButton = { TextButton(onClick = { confirmAttachment = null }) { Text("Cancel") } },
            properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
        )
    }
}

@Composable
private fun HistoryViewer(context: Context, onSave: (String) -> Unit) {
    BackupHistory.counts?.let {
        Text("${it.items} entries · ${it.attachments} local attachments · ${it.unavailable} unavailable",
            style = MaterialTheme.typography.bodySmall)
    }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        OutlinedTextField(BackupHistory.query, { BackupHistory.query = it.take(100) },
            modifier = Modifier.weight(1f), label = { Text("Search summaries") }, singleLine = true,
            enabled = !BackupHistory.busy)
        TextButton(onClick = { BackupHistory.search(context) }, enabled = !BackupHistory.busy) { Text("Search") }
    }
    val offset = BackupHistory.offset
    val rows = BackupHistory.rows
    val total = BackupHistory.total
    if (rows.isEmpty()) Text("No entries match.")
    Row(verticalAlignment = Alignment.CenterVertically) {
        TextButton(onClick = { BackupHistory.move(context, -1) }, enabled = offset > 0 && !BackupHistory.busy) { Text("Previous") }
        if (rows.isNotEmpty()) Text("${offset + 1}–${offset + rows.size} of $total", style = MaterialTheme.typography.bodySmall)
        TextButton(onClick = { BackupHistory.move(context, 1) }, enabled = offset + rows.size < total && !BackupHistory.busy) {
            Text("Next")
        }
    }
    val dates = remember { DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT) }
    LazyColumn(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        items(rows) { item ->
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                HorizontalDivider()
                Text(item.title.ifBlank { if (item.kind == "email") "Email" else "Message" },
                    style = MaterialTheme.typography.titleSmall)
                Text(listOf(item.network, dates.format(Date(item.timestamp))).filter { it.isNotBlank() }.joinToString(" · "),
                    style = MaterialTheme.typography.bodySmall)
                if (item.retained) Text("Retained deleted-message text", style = MaterialTheme.typography.labelSmall)
                if (item.summary.isNotBlank()) Text(item.summary)
                if (item.unavailable) Text("Attachment unavailable", style = MaterialTheme.typography.bodySmall)
                item.attachment?.let { digest ->
                    TextButton(enabled = !BackupHistory.busy, onClick = { onSave(digest) }) { Text("Save attachment copy") }
                }
            }
        }
    }
}
