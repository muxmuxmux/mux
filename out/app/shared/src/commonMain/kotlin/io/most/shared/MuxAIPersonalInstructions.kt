package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

@Serializable
internal data class MuxAIPersonalInstruction(
    val id: Long = 0,
    val revision: Long = 0,
    val text: String = "",
    val enabled: Boolean = true,
    val source: String = "",
    val contains: String = "",
)

private val instructionSources = linkedMapOf(
    "" to "Any input",
    "chat" to "Mux AI chat",
    "message" to "Incoming messages",
    "email" to "Incoming email",
    "calendar" to "Calendar updates",
)

internal fun personalInstructionConditionLabel(source: String, contains: String): String {
    val name = instructionSources[source] ?: "Unknown source"
    return when {
        source.isEmpty() && contains.isBlank() -> "Always applies"
        contains.isBlank() -> name
        source.isEmpty() -> "Contains “$contains”"
        else -> "$name containing “$contains”"
    }
}

internal fun personalInstructionReviewLines(tool: String, detail: JsonElement?): List<Pair<String, String>>? {
    if (tool !in setOf("mux.save_personal_instruction", "mux.delete_personal_instruction") || detail == null) return null
    val instruction = runCatching { MostJson.decodeFromJsonElement<MuxAIPersonalInstruction>(detail) }.getOrNull() ?: return null
    if (instruction.text.isBlank()) return null
    return listOf(
        "Instruction" to instruction.text,
        "Applies" to personalInstructionConditionLabel(instruction.source, instruction.contains),
        "State" to if (instruction.enabled) "Enabled" else "Disabled",
    )
}

private suspend fun Api.personalInstructions(profile: String): List<MuxAIPersonalInstruction> =
    client.request("muxai.instructions.list", buildJsonObject { put("profile_id", profile) })

private suspend fun Api.savePersonalInstruction(profile: String, row: MuxAIPersonalInstruction): MuxAIPersonalInstruction =
    client.request("muxai.instructions.save", buildJsonObject {
        put("profile_id", profile)
        if (row.id > 0) {
            put("id", row.id)
            put("expected_revision", row.revision)
        }
        put("text", row.text)
        put("enabled", row.enabled)
        put("source", row.source)
        put("contains", row.contains)
    })

private suspend fun Api.deletePersonalInstruction(profile: String, row: MuxAIPersonalInstruction) {
    client.call("muxai.instructions.delete", buildJsonObject {
        put("profile_id", profile)
        put("id", row.id)
        put("expected_revision", row.revision)
    })
}

@Composable
internal fun MuxAIPersonalInstructions(
    api: Api,
    profile: String,
    freshness: List<MuxAIFreshnessInstruction> = emptyList(),
) = key(api, profile) {
    var rows by remember { mutableStateOf<List<MuxAIPersonalInstruction>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var edit by remember { mutableStateOf<MuxAIPersonalInstruction?>(null) }
    var delete by remember { mutableStateOf<MuxAIPersonalInstruction?>(null) }
    var saving by remember { mutableStateOf(false) }
    var loadEpoch by remember { mutableIntStateOf(0) }
    val scope = rememberCoroutineScope()

    suspend fun reload() {
        val requested = ++loadEpoch
        try {
            val latest = api.personalInstructions(profile)
            if (requested == loadEpoch) {
                // Only a failed load leaves no rows; another action's error stays.
                if (rows == null) error = null
                rows = latest
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
            if (requested == loadEpoch) {
                rows = null
                error = "Personal instructions couldn’t be loaded."
            }
        }
    }
    LaunchedEffect(api, profile) {
        reload()
        api.client.events.collect { event ->
            val changed = event.type() == "muxai.instructions.changed" && (event["profile_id"] as? JsonPrimitive)?.content == profile
            val active = event.type() == "prefs.changed" && (event["key"] as? JsonPrimitive)?.content == ActiveProfilePref
            if (changed || active || event.type() == "core.ready") reload()
        }
    }

    fun apply(action: suspend () -> Unit) {
        if (saving) return
        saving = true
        error = null
        scope.launch {
            try {
                action()
                reload()
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message ?: "The personal instruction couldn’t be saved."
            } finally {
                saving = false
            }
        }
    }

    Column(Modifier.padding(horizontal = 16.dp, vertical = 4.dp)) {
        if (rows == null && error == null) Text("Loading…")
        if (rows?.isEmpty() == true) Text("No personal instructions.")
        if (error != null && edit == null && delete == null) {
            Text(error.orEmpty(), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
            if (rows == null) TextButton(onClick = { error = null; scope.launch { reload() } }) { Text("Retry") }
        }
        for (row in rows.orEmpty()) key(row.id) {
            Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text(row.text, style = MaterialTheme.typography.bodyMedium)
                    Text(personalInstructionConditionLabel(row.source, row.contains), style = MaterialTheme.typography.bodySmall)
                    if (!row.enabled) Text("Disabled", style = MaterialTheme.typography.labelSmall)
                    if (row.enabled && freshness.any { it.id == row.id && it.revision == row.revision }) {
                        Text("Review · No recent match", style = MaterialTheme.typography.labelSmall)
                    }
                }
                TextButton(enabled = !saving, onClick = { error = null; edit = row }) { Text("Edit") }
            }
        }
        TextButton(modifier = Modifier.testTag("personal-instruction-add"), enabled = rows != null && !saving,
            onClick = { error = null; edit = MuxAIPersonalInstruction() }) { Text("Add instruction") }
    }

    edit?.let { row ->
        PersonalInstructionEditor(
            row, saving, error,
            onClose = { if (!saving) { edit = null; error = null } },
            onSave = { update -> apply { api.savePersonalInstruction(profile, update); edit = null } },
            onDelete = if (row.id > 0) ({ edit = null; error = null; delete = row }) else null,
        )
    }
    delete?.let { row ->
        AlertDialog(
            onDismissRequest = { if (!saving) { delete = null; error = null } },
            title = { Text("Delete personal instruction?") },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(row.text)
                    Text(personalInstructionConditionLabel(row.source, row.contains))
                    error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                }
            },
            confirmButton = { TextButton(enabled = !saving, onClick = {
                apply { api.deletePersonalInstruction(profile, row); delete = null }
            }) { Text("Delete") } },
            dismissButton = { TextButton(enabled = !saving, onClick = { delete = null; error = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun PersonalInstructionEditor(
    row: MuxAIPersonalInstruction,
    saving: Boolean,
    error: String?,
    onClose: () -> Unit,
    onSave: (MuxAIPersonalInstruction) -> Unit,
    onDelete: (() -> Unit)?,
) {
    var text by remember(row) { mutableStateOf(row.text) }
    var enabled by remember(row) { mutableStateOf(row.enabled) }
    var source by remember(row) { mutableStateOf(row.source) }
    var contains by remember(row) { mutableStateOf(row.contains) }
    var pickSource by remember { mutableStateOf(false) }
    val instructionFits = text.trim().encodeToByteArray().size <= 512
    val phraseFits = contains.trim().encodeToByteArray().size <= 120
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text(if (row.id == 0L) "Add personal instruction" else "Edit personal instruction") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(text, { text = it }, label = { Text("Instruction") }, enabled = !saving,
                    isError = !instructionFits, modifier = Modifier.fillMaxWidth().testTag("personal-instruction-text"))
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text("Enabled", Modifier.weight(1f))
                    Switch(checked = enabled, onCheckedChange = { enabled = it }, enabled = !saving)
                }
                Box {
                    TextButton(enabled = !saving, onClick = { pickSource = true }) {
                        Text("Source · ${instructionSources[source] ?: "Any input"}")
                    }
                    DropdownMenu(expanded = pickSource, onDismissRequest = { pickSource = false }) {
                        for ((key, label) in instructionSources) {
                            DropdownMenuItem(text = { Text(label) }, onClick = { source = key; pickSource = false })
                        }
                    }
                }
                OutlinedTextField(contains, { contains = it }, label = { Text("Contains phrase (optional)") },
                    supportingText = { Text("Matches the literal phrase in the same current input, regardless of capitalization.") },
                    singleLine = true, enabled = !saving, isError = !phraseFits, modifier = Modifier.fillMaxWidth())
                if (!instructionFits || !phraseFits) Text("Shorten the instruction or match phrase.",
                    color = MaterialTheme.colorScheme.error)
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
                if (onDelete != null) TextButton(enabled = !saving, onClick = onDelete) { Text("Delete instruction") }
            }
        },
        confirmButton = {
            TextButton(modifier = Modifier.testTag("personal-instruction-save"), onClick = {
                onSave(row.copy(text = text.trim(), enabled = enabled, source = source, contains = contains.trim()))
            }, enabled = !saving && text.isNotBlank() && instructionFits && phraseFits) { Text("Save") }
        },
        dismissButton = { TextButton(onClick = onClose, enabled = !saving) { Text("Cancel") } },
    )
}
