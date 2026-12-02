package io.most.desktop

import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.PasswordVisualTransformation
import io.most.shared.LoginItem
import io.most.shared.LoginTreatment
import io.most.shared.LoginsPreview
import io.most.shared.LoginsRestore
import io.most.shared.MostJson
import io.most.shared.loginRestoreSummary
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.awt.FileDialog
import java.nio.file.Files
import java.nio.file.Path
import java.util.Base64

private const val MaxLoginsFile = 4L * 1024 * 1024

/**
 * Add sign-ins after an archive review (data-exports.md "Sign-ins between devices"). The file is
 * bound to the reviewed archive's digest; values never leave Core, only labels and statuses.
 */
@Composable
internal fun MacLoginsSection(client: HostClient, archiveDigest: String, enabled: Boolean) {
    val scope = rememberCoroutineScope()
    var file by remember(archiveDigest) { mutableStateOf<ByteArray?>(null) }
    var fileName by remember(archiveDigest) { mutableStateOf("") }
    var passphrase by remember(archiveDigest) { mutableStateOf("") }
    var preview by remember(archiveDigest) { mutableStateOf<LoginsPreview?>(null) }
    var restored by remember(archiveDigest) { mutableStateOf<LoginsRestore?>(null) }
    var busy by remember(archiveDigest) { mutableStateOf(false) }
    var issue by remember(archiveDigest) { mutableStateOf<String?>(null) }

    fun params(bytes: ByteArray) = buildJsonObject {
        put("file", Base64.getEncoder().encodeToString(bytes))
        put("passphrase", passphrase)
        put("archive_digest", archiveDigest)
    }

    fun run(action: suspend () -> Unit) {
        if (busy) return
        busy = true
        issue = null
        scope.launch {
            try { action() } catch (error: Exception) {
                if (error is kotlinx.coroutines.CancellationException) throw error
                issue = error.message ?: "Couldn’t read the sign-in file."
            } finally {
                busy = false
            }
        }
    }

    Text("Sign-ins", style = MaterialTheme.typography.labelLarge)
    val result = restored
    val review = preview
    when {
        result != null -> {
            for (item in result.results) Text("${networkName(item)} · ${loginRestoreSummary(item)}")
            val left = result.checklist.count { it.status == "pending" }
            if (left > 0) Text("$left accounts still need you on this Mac. They are listed in Accounts under Finish setting up this device.")
            if (!result.consumed) Text("Nothing could be verified, so the sign-in file can be used again until it expires.")
        }
        review != null -> {
            for ((treatment, heading) in LoginTreatment.groups) {
                val rows = review.items.filter { it.treatment == treatment }
                if (rows.isEmpty()) continue
                Text("$heading · ${rows.size}")
                Text(rows.joinToString(" · ") { row ->
                    if (row.status == "exists") "${networkName(row)} (already here)" else networkName(row)
                }, style = MaterialTheme.typography.bodySmall)
            }
            Text("Nothing on your phone is signed out. Each copied sign-in is checked with its server before it is saved.",
                style = MaterialTheme.typography.bodySmall)
            TextButton(enabled = enabled && !busy, onClick = {
                val bytes = file ?: return@TextButton
                run { restored = MostJson.decodeFromJsonElement(LoginsRestore.serializer(), client.call("logins.restore", params(bytes))) }
            }) { Text("Restore sign-ins") }
        }
        else -> {
            Text("Add the sign-in file exported with this archive to copy mail passwords, tokens and keys, " +
                "and list the accounts to link on this Mac.", style = MaterialTheme.typography.bodySmall)
            TextButton(enabled = enabled && !busy, onClick = {
                val path = chooseLoginsFile() ?: return@TextButton
                run {
                    file = withContext(Dispatchers.IO) {
                        require(Files.size(path) in 1..MaxLoginsFile) { "This is not a Mux sign-in file." }
                        Files.readAllBytes(path)
                    }
                    fileName = path.fileName.toString()
                }
            }) { Text(if (file == null) "Choose sign-in file…" else "Choose another sign-in file…") }
            if (file != null) {
                Text(fileName, style = MaterialTheme.typography.bodySmall)
                OutlinedTextField(passphrase, { passphrase = it.take(256) }, enabled = enabled && !busy,
                    label = { Text("Passphrase") }, singleLine = true,
                    visualTransformation = PasswordVisualTransformation())
                TextButton(enabled = enabled && !busy && passphrase.isNotEmpty(), onClick = {
                    val bytes = file ?: return@TextButton
                    run { preview = MostJson.decodeFromJsonElement(LoginsPreview.serializer(), client.call("logins.preview", params(bytes))) }
                }) { Text("Review sign-ins") }
            }
        }
    }
    if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
    issue?.let { Text(it, color = MaterialTheme.colorScheme.error) }
}

private fun networkName(item: LoginItem): String =
    listOf(io.most.shared.archiveLabel(item.network), item.label).filter { it.isNotBlank() }.distinct().joinToString(" ")

private fun chooseLoginsFile(): Path? =
    FileDialog(null as java.awt.Frame?, "Choose sign-in file", FileDialog.LOAD).let { dialog ->
        try {
            dialog.isVisible = true
            dialog.files.firstOrNull()?.toPath()
        } finally {
            dialog.dispose()
        }
    }
