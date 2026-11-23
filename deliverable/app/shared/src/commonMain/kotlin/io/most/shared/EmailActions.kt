package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.Modifier
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Email actions (email.md, Actions): each one is sent only when the user taps it, takes effect in
// most at once and reaches Gmail over IMAP.

@Serializable
data class EmailLabels(val labels: List<String> = emptyList(), val actions: List<String> = emptyList())

suspend fun Api.emailAction(conversationId: Long, itemId: Long, action: String, label: String = "") {
    client.call("email.action", buildJsonObject {
        put("conversation_id", conversationId); put("item_id", itemId); put("action", action)
        if (label.isNotBlank()) put("label", label)
    })
}

suspend fun Api.emailLabels(conversationId: Long): EmailLabels =
    client.request("email.labels", buildJsonObject { put("conversation_id", conversationId) })

/** The header menu of an email thread; nothing for other conversations. */
@Composable
fun EmailThreadMenu(api: Api, conv: Conversation?, onLeave: () -> Unit) {
    if (conv == null || conv.kind != "email_thread") return
    EmailActionsMenu(api, conv.id, itemId = 0, starred = false, archived = conv.archived, labelsOfTarget = emptyList(), onLeave = onLeave)
}

/**
 * The "⋯" menu of email actions for a thread ([itemId] 0) or one message. Deleting or reporting a
 * whole thread, and marking unread, leave the thread so opening it does not mark it read again.
 */
@Composable
fun EmailActionsMenu(
    api: Api, conversationId: Long, itemId: Long, starred: Boolean, archived: Boolean,
    labelsOfTarget: List<String>, onLeave: () -> Unit,
    /** Reply (false) or Reply all (true) to this one message; only for a message menu. */
    onReply: ((Boolean) -> Unit)? = null,
    /** Lets the caller open the menu, for example on long-press. */
    openState: androidx.compose.runtime.MutableState<Boolean>? = null,
) {
    val ownOpen = remember { mutableStateOf(false) }
    var open by (openState ?: ownOpen)
    var picking by remember { mutableStateOf<String?>(null) } // "label", "unlabel" or "move"
    var labels by remember { mutableStateOf<List<String>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val thread = itemId == 0L

    fun run(action: String, label: String = "") {
        open = false
        picking = null
        scope.launch {
            try {
                api.emailAction(conversationId, itemId, action, label)
                if (action == "unread" || (thread && action in setOf("delete", "spam"))) onLeave()
            } catch (e: Exception) {
                error = e.message
            }
        }
    }

    Box {
        TextButton(onClick = {
            open = true
            scope.launch { labels = runCatching { api.emailLabels(conversationId).labels }.getOrDefault(emptyList()) }
        }) { Text("⋯") }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            val what = if (thread) "thread" else "message"
            if (onReply != null) {
                DropdownMenuItem(text = { Text("Reply") }, onClick = { open = false; onReply(false) })
                DropdownMenuItem(text = { Text("Reply all") }, onClick = { open = false; onReply(true) })
            }
            if (archived) DropdownMenuItem(text = { Text("Move to Inbox") }, onClick = { run("inbox") })
            else DropdownMenuItem(text = { Text("Archive") }, onClick = { run("archive") })
            DropdownMenuItem(text = { Text("Delete $what") }, onClick = { run("delete") })
            DropdownMenuItem(text = { Text("Mark read") }, onClick = { run("read") })
            DropdownMenuItem(text = { Text("Mark unread") }, onClick = { run("unread") })
            if (starred) DropdownMenuItem(text = { Text("Unstar") }, onClick = { run("unstar") })
            else DropdownMenuItem(text = { Text("Star") }, onClick = { run("star") })
            if (thread) DropdownMenuItem(text = { Text("Unstar") }, onClick = { run("unstar") })
            DropdownMenuItem(text = { Text("Label…") }, onClick = { open = false; picking = "label" })
            DropdownMenuItem(text = { Text("Move to…") }, onClick = { open = false; picking = "move" })
            if (labelsOfTarget.any { !it.startsWith("\\") }) {
                DropdownMenuItem(text = { Text("Remove label…") }, onClick = { open = false; picking = "unlabel" })
            }
            DropdownMenuItem(text = { Text("Report spam") }, onClick = { run("spam") })
        }
    }
    picking?.let { mode ->
        val choices = if (mode == "unlabel") labelsOfTarget.filterNot { it.startsWith("\\") } else labels
        AlertDialog(
            onDismissRequest = { picking = null },
            title = { Text(when (mode) { "move" -> "Move to label"; "unlabel" -> "Remove label"; else -> "Add label" }) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState())) {
                    if (choices.isEmpty()) Text("This Gmail account has no labels of its own.")
                    for (l in choices) TextButton(onClick = { run(mode, l) }) { Text(l) }
                }
            },
            confirmButton = {},
            dismissButton = { TextButton(onClick = { picking = null }) { Text("Cancel") } },
        )
    }
    error?.let {
        AlertDialog(onDismissRequest = { error = null }, title = { Text("Email action failed") },
            text = { Text(it, style = MaterialTheme.typography.bodyMedium) },
            confirmButton = { TextButton(onClick = { error = null }) { Text("OK") } })
    }
}
