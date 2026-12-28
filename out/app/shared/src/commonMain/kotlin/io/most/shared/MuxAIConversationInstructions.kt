package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal data class ConversationInstructionTarget(
    val conversationId: Long? = null, val groupId: Long? = null, val personId: Long? = null,
)

@Serializable
private data class ConversationInstructions(val text: String, val revision: String)

private suspend fun Api.conversationInstructions(
    profileId: String, target: ConversationInstructionTarget, text: String? = null, revision: String? = null,
): ConversationInstructions {
    val json = buildJsonObject {
        put("profile_id", profileId)
        target.conversationId?.let { put("conversation_id", it) }
        target.groupId?.let { put("group_id", it) }
        target.personId?.let { put("person_id", it) }
        text?.let { put("text", it) }
        revision?.let { put("expected_revision", it) }
    }
    val action = if (text == null) "get" else "set"
    return client.request("muxai.conversation_instructions.$action", json)
}

internal class ConversationInstructionEditor(
    private val api: Api, private val profileId: String, private val target: ConversationInstructionTarget,
) {
    private var opened by mutableStateOf(false)

    @Composable
    fun MenuItem(dismiss: () -> Unit) {
        MenuItem("Mux AI instructions", MenuGlyphs.Edit, onClick = {
            dismiss()
            opened = true
        })
    }

    @Composable
    fun Dialog() {
        if (!opened) return
        val scope = rememberCoroutineScope()
        var previous by remember { mutableStateOf<ConversationInstructions?>(null) }
        var draft by remember { mutableStateOf("") }
        var error by remember { mutableStateOf<String?>(null) }
        var saving by remember { mutableStateOf(false) }
        LaunchedEffect(Unit) {
            try {
                previous = api.conversationInstructions(profileId, target)
                draft = previous?.text.orEmpty()
            } catch (failure: Exception) {
                failure.rethrowCancellation()
                error = failure.message ?: "Couldn’t load the conversation’s instructions."
            }
        }
        fun save(text: String) {
            val revision = previous?.revision ?: return
            if (saving) return
            saving = true
            error = null
            scope.launch {
                try {
                    api.conversationInstructions(profileId, target, text = text, revision = revision)
                    opened = false
                } catch (failure: Exception) {
                    failure.rethrowCancellation()
                    error = failure.message ?: "Couldn’t save the conversation’s instructions."
                } finally {
                    saving = false
                }
            }
        }
        AlertDialog(
            onDismissRequest = { if (!saving) opened = false },
            title = { Text("Mux AI instructions") },
            text = {
                Column {
                    Text(if (target.groupId == null) "Instructions for this conversation." else "Instructions for this merged group.")
                    OutlinedTextField(
                        value = draft, onValueChange = { draft = it }, label = { Text("Instructions") },
                        enabled = previous != null && !saving, modifier = Modifier.fillMaxWidth(), minLines = 3, maxLines = 6,
                    )
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            dismissButton = {
                Row {
                    if (previous?.text?.isNotBlank() == true) {
                        TextButton(onClick = { save("") }, enabled = !saving) { Text("Clear") }
                    }
                    TextButton(onClick = { opened = false }, enabled = !saving) { Text("Cancel") }
                }
            },
            confirmButton = {
                TextButton(onClick = { save(draft) }, enabled = previous != null && !saving &&
                    draft != previous?.text && draft.codePointCountForInstruction() <= 512) { Text("Save") }
            },
        )
    }
}

private fun String.codePointCountForInstruction(): Int = count { !it.isLowSurrogate() }

@Composable
internal fun rememberConversationInstructionEditor(
    api: Api, target: ConversationInstructionTarget?,
): ConversationInstructionEditor? {
    val profile = LocalProfiles.current?.active ?: return null
    if (target == null || IncognitoState.on || !LocalScreenActive.current) return null
    return remember(api, profile, target) { ConversationInstructionEditor(api, profile, target) }
}
