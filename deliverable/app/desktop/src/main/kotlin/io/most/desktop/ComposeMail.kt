package io.most.desktop

import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.TimeoutCancellationException
import kotlinx.coroutines.launch
import kotlinx.serialization.json.*

@Composable
internal fun ComposeMailDialog(client: HostClient, senders: List<JsonObject>, connected: Boolean, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    var senderId by remember { mutableStateOf(senders.singleOrNull()?.string("id").orEmpty()) }
    var menu by remember { mutableStateOf(false) }
    var recipient by remember { mutableStateOf("") }
    var subject by remember { mutableStateOf("") }
    var body by remember { mutableStateOf("") }
    var sending by remember { mutableStateOf(false) }
    var uncertain by remember { mutableStateOf(false) }
    val sender = senders.firstOrNull { it.string("id") == senderId }

    AlertDialog(
        onDismissRequest = { if (!sending) onClose() },
        title = { Text("New email") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Box {
                    OutlinedButton({ menu = true }, enabled = !sending) {
                        Text(sender?.accountName()?.let { "From $it" } ?: "Choose sending account")
                    }
                    DropdownMenu(menu, { menu = false }) {
                        senders.forEach { route ->
                            DropdownMenuItem(text = { Text(route.accountName()) }, onClick = {
                                senderId = route.string("id")
                                menu = false
                            })
                        }
                    }
                }
                OutlinedTextField(recipient, { recipient = it }, Modifier.fillMaxWidth(), enabled = !sending,
                    label = { Text("To") }, singleLine = true)
                OutlinedTextField(subject, { subject = it }, Modifier.fillMaxWidth(), enabled = !sending,
                    label = { Text("Subject") }, singleLine = true)
                OutlinedTextField(body, { body = it }, Modifier.fillMaxWidth(), enabled = !sending,
                    label = { Text("Message") }, minLines = 3)
                if (uncertain) {
                    Text("Send could not be confirmed. Check Sent mail before composing again.")
                }
            }
        },
        confirmButton = {
            Button({
                val exactSender = sender?.string("id") ?: return@Button
                sending = true
                scope.launch {
                    try {
                        client.call("email.compose", buildJsonObject {
                            put("account_id", exactSender)
                            putJsonArray("to") { add(recipient.trim()) }
                            put("subject", subject)
                            put("body", body)
                        })
                        onClose()
                    } catch (e: Exception) {
                        if (e is CancellationException && e !is TimeoutCancellationException) throw e
                        uncertain = true
                    } finally {
                        sending = false
                    }
                }
            }, enabled = connected && sender != null && !sending && !uncertain &&
                recipient.isNotBlank() && body.isNotBlank()) { Text("Send") }
        },
        dismissButton = { TextButton(onClose, enabled = !sending) { Text("Close") } },
    )
}
