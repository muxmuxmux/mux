package io.most.app

import android.content.Context
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy
import io.most.shared.BackupSelectionRow
import io.most.shared.archiveLabel

@Composable
internal fun BackupEncryptionChoice(encrypted: Boolean, enabled: Boolean, onSelect: (Boolean) -> Unit) {
    for ((value, label) in listOf(true to "Encrypted", false to "Unencrypted")) {
        Row(
            Modifier.fillMaxWidth().selectable(encrypted == value, enabled, Role.RadioButton) { onSelect(value) },
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            RadioButton(selected = encrypted == value, onClick = null, enabled = enabled)
            Text(label)
        }
    }
    Text(if (encrypted) "A recovery code is required to open the archive."
        else "Anyone with access to the archive can read its contents.")
}

@Composable
internal fun DataArchiveDialog(
    context: Context,
    fresh: Boolean,
    onExport: () -> Unit,
    onExportLogins: () -> Unit,
    onImport: () -> Unit,
    onLegacyPhotos: () -> Unit,
) {
    val panel = DataArchivePanel
    val screen = panel.screen ?: return
    val export = screen == DataArchivePanel.Screen.Export
    val coverage = panel.coverage
    val selected = coverage?.filter(panel.selection::includes).orEmpty()
    val total = selected.sumOf { it.rows }
    val prepared = panel.prepared
    AlertDialog(
        onDismissRequest = { if (prepared != null) panel.cancelRestore(context) else panel.close() },
        title = { Text(when {
            prepared != null -> "Restore selected data?"
            export -> "Export data"
            else -> "Import data"
        }) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                when {
                    prepared != null -> {
                        if (prepared.selectedRows == 0L) {
                            Text("No records matched this selection. Go back to change it.")
                        } else {
                            Text("${prepared.installedRows} of ${prepared.selectedRows} selected records will be restored to this installation.")
                        }
                        if (prepared.preservedRows > 0) {
                            Text("${prepared.preservedRows} records will be kept in a private recovery bundle. They won’t appear in your inbox.")
                        }
                        Text("Sign in again to reconnect your accounts.")
                    }
                    export && !panel.written -> {
                        Text("Save a portable copy of the supported data stored on this device.")
                        BackupEncryptionChoice(panel.encrypted, !panel.busy) { panel.encrypted = it }
                        Text("Android can save to locations offered by your document providers, including Drive if available.")
                        LoginsExportChoice(panel)
                    }
                    export && panel.code.isNotBlank() -> {
                        Text("Save the recovery code separately. mux keeps it on this screen until you close it.")
                        TextButton(onClick = { panel.showCode = !panel.showCode }) {
                            Text(if (panel.showCode) "Hide recovery code" else "Show recovery code")
                        }
                        if (panel.showCode) {
                            Text(panel.code)
                            TextButton(onClick = {
                                panel.message = if (CodeNotifications.copySensitive(context, panel.code, "Backup recovery code")) {
                                    "Recovery code copied."
                                } else "Could not copy the recovery code."
                            }) { Text("Copy recovery code") }
                        }
                    }
                    !export && coverage == null -> {
                        if (panel.hasInput && panel.needsCode) {
                            OutlinedTextField(
                                panel.code, { panel.code = it.take(128) },
                                enabled = !panel.busy, singleLine = true,
                                label = { Text("Recovery code") },
                                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                                visualTransformation = PasswordVisualTransformation(),
                            )
                        }
                        TextButton(enabled = !panel.busy, onClick = onImport) {
                            Text(if (panel.hasInput) "Choose another data archive" else "Choose data archive")
                        }
                        if (fresh) {
                            TextButton(enabled = !panel.busy, onClick = onLegacyPhotos) { Text("Restore an older Google Photos backup") }
                        }
                        if (!fresh) Text("Review a backup here. To restore data or an older Google Photos backup, open Import data on a fresh installation.")
                    }
                    coverage != null -> {
                        if (coverage.isEmpty()) Text("This archive contains no restorable records.")
                        if (coverage.isNotEmpty()) {
                            Text("Categories")
                            coverage.groupBy { it.category }.forEach { (category, rows) ->
                                BackupSelectionRow(
                                    "${archiveLabel(category)} · ${rows.sumOf { it.rows }}",
                                    category in panel.selection.categories, !panel.busy,
                                ) { checked ->
                                    val categories = panel.selection.categories
                                    panel.selection = panel.selection.copy(categories = if (checked) categories + category else categories - category)
                                }
                                Text(rows.joinToString(" · ") { row ->
                                    val label = "${archiveLabel(row.network)} ${row.rows}"
                                    if (row.carriedRows > 0) "$label (${row.carriedRows} previously preserved)" else label
                                })
                            }
                            val networks = coverage.filterNot { it.network == "local" }.groupBy { it.network }
                            if (networks.isNotEmpty()) {
                                Text("Networks")
                                networks.forEach { (network, rows) ->
                                    BackupSelectionRow(
                                        "${archiveLabel(network)} · ${rows.sumOf { it.rows }}",
                                        network in panel.selection.networks, !panel.busy,
                                    ) { checked ->
                                        val choices = panel.selection.networks
                                        panel.selection = panel.selection.copy(networks = if (checked) choices + network else choices - network)
                                    }
                                }
                                if (coverage.any { it.network == "local" }) Text("Local data follows the category selection.")
                            }
                            Text("$total records selected")
                        }
                        if (!fresh) Text("Restore is available during setup on a fresh installation.")
                        TextButton(enabled = !panel.busy, onClick = onImport) { Text("Choose another data archive") }
                    }
                }
                if (export && panel.written && panel.includeLogins) LoginsExportStatus(panel)
                if (panel.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                if (panel.message.isNotBlank()) Text(panel.message)
            }
        },
        confirmButton = {
            when {
                prepared != null -> TextButton(enabled = !panel.busy && prepared.selectedRows > 0, onClick = { panel.restore(context) }) { Text("Restore") }
                export && !panel.written -> TextButton(
                    enabled = !panel.busy && (!panel.includeLogins || panel.passphraseReady), onClick = onExport,
                ) { Text("Choose where to save") }
                export && panel.includeLogins && panel.loginsExpiresMs == null ->
                    TextButton(enabled = !panel.busy, onClick = onExportLogins) { Text("Save sign-in file") }
                !export && coverage == null && panel.needsCode ->
                    TextButton(enabled = !panel.busy && panel.code.isNotBlank(), onClick = { panel.checkCode(context) }) { Text("Verify") }
                !export && fresh && total > 0 ->
                    TextButton(enabled = !panel.busy, onClick = { panel.prepareRestore(context) }) { Text("Review restore") }
            }
        },
        dismissButton = {
            TextButton(enabled = !panel.busy, onClick = {
                if (prepared != null) panel.cancelRestore(context) else panel.close()
            }) { Text(if (prepared != null) "Back" else "Close") }
        },
        properties = DialogProperties(securePolicy = SecureFlagPolicy.SecureOn),
    )
}

@Composable
private fun LoginsExportChoice(panel: DataArchivePanel) {
    BackupSelectionRow("Include sign-ins for setting up a Mac", panel.includeLogins, !panel.busy) {
        panel.includeLogins = it
        if (!it) {
            panel.passphrase = ""
            panel.passphraseConfirm = ""
        }
    }
    if (!panel.includeLogins) return
    Text(
        "Mux also saves a separate sign-in file. It copies mail passwords, Slack sessions, GitHub tokens and API keys " +
            "so the Mac can use them too. Anyone with the file and its passphrase can use these accounts. " +
            "Telegram, Signal, WhatsApp and other chats are not copied: the Mac links as a new device, " +
            "and nothing on this phone is signed out. The file expires 24 hours after export and can be imported once.",
    )
    OutlinedTextField(
        panel.passphrase, { panel.passphrase = it.take(256) },
        enabled = !panel.busy, singleLine = true,
        label = { Text("Sign-in file passphrase") },
        supportingText = { Text("At least ${DataArchivePanel.MinPassphrase} characters, different from the recovery code") },
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        visualTransformation = PasswordVisualTransformation(),
    )
    OutlinedTextField(
        panel.passphraseConfirm, { panel.passphraseConfirm = it.take(256) },
        enabled = !panel.busy, singleLine = true,
        label = { Text("Confirm passphrase") },
        isError = panel.passphraseConfirm.isNotEmpty() && panel.passphraseConfirm != panel.passphrase,
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
        visualTransformation = PasswordVisualTransformation(),
    )
}

@Composable
private fun LoginsExportStatus(panel: DataArchivePanel) {
    val expires = panel.loginsExpiresMs
    if (expires == null) {
        Text("Save the sign-in file next to the archive. Import both on the Mac within 24 hours.")
    } else {
        val time = java.text.DateFormat.getDateTimeInstance(java.text.DateFormat.MEDIUM, java.text.DateFormat.SHORT)
            .format(java.util.Date(expires))
        Text("Sign-in file saved with ${panel.loginsCopied} copied sign-ins. It can be imported once, until $time.")
    }
}
