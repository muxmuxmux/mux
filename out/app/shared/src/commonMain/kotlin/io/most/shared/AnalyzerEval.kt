package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
private data class AnalyzerEvalSource(val ref: Long, val excerpt: String)

@Serializable
private data class AnalyzerEvalPreview(
    val revision: String,
    val sources: List<AnalyzerEvalSource>,
    val context: List<AnalyzerPromptSummary>? = null,
    val reconstructed: Boolean = false,
    @SerialName("source_model") val sourceModel: String = "",
)

internal class AnalyzerEvalSaveState(val activityId: Long) {
    var saving by mutableStateOf(false)
        private set
    var sourcesInvalidated by mutableStateOf(false)
        private set

    fun start() { saving = true }
    fun finish() { saving = false }

    // Account and item refreshes can arrive while a system picker is in front.
    // Keep the save mounted to receive its result, but hide the old source preview.
    fun refreshAccess(): Boolean {
        sourcesInvalidated = true
        return saving
    }
}

internal data class AnalyzerEvalSaved(val displayName: String?)

@Composable
internal expect fun rememberAnalyzerEvalSaver(): suspend (load: suspend () -> ByteArray) -> AnalyzerEvalSaved?

@Composable
internal fun AnalyzerEvalExport(
    api: Api,
    profile: String,
    state: AnalyzerEvalSaveState,
    onClose: () -> Unit,
    onSaved: (AnalyzerEvalSaved) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val save = rememberAnalyzerEvalSaver()
    var data by remember { mutableStateOf<AnalyzerEvalPreview?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var selected by remember { mutableStateOf(emptySet<Long>()) }
    var includeContext by remember { mutableStateOf(false) }
    val activityId = state.activityId
    LaunchedEffect(api, profile, activityId) {
        data = try {
            api.client.request("analyzer.eval_preview", buildJsonObject {
                put("profile_id", profile)
                put("activity_id", activityId)
            })
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = "The exact batch sources are unavailable."
            null
        }
    }
    AlertDialog(
        onDismissRequest = { if (!state.saving) onClose() },
        title = { Text("Export Analyzer eval") },
        text = {
            Column(Modifier.heightIn(max = 400.dp).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Select the excerpts to save. The file contains private content. Choose a destination you trust.")
                val review = data.takeUnless { state.saving || state.sourcesInvalidated }
                when {
                    state.saving -> LinearProgressIndicator()
                    state.sourcesInvalidated -> Text("Activity access changed. Open this batch again to review its sources.")
                    review == null && error == null -> LinearProgressIndicator()
                }
                if (review?.reconstructed == true) Text("This earlier batch uses reconstructed excerpts and decision constraints.")
                if (review != null) {
                    for ((index, row) in review.sources.withIndex()) Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(checked = row.ref in selected, enabled = !state.saving, onCheckedChange = { checked ->
                            selected = if (checked) selected + row.ref else selected - row.ref
                        })
                        Column {
                            Text("Source ${index + 1}", style = MaterialTheme.typography.labelMedium)
                            Text(row.excerpt)
                        }
                    }
                    val summaries = review.context.orEmpty()
                    if (summaries.isNotEmpty()) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(checked = includeContext, enabled = !state.saving, onCheckedChange = { includeContext = it })
                            Text("Include these Follow-up summaries")
                        }
                        if (includeContext) for (summary in summaries) Column {
                            Text(summary.title, style = MaterialTheme.typography.labelMedium)
                            Text(summary.summary)
                        }
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = {
            TextButton(enabled = data != null && selected.isNotEmpty() && !state.saving && !state.sourcesInvalidated, onClick = {
                val review = data ?: return@TextButton
                val exactIds = selected.sorted()
                val withContext = includeContext
                error = null
                state.start()
                scope.launch {
                    try {
                        val saved = save {
                            ensureActive()
                            if (IncognitoState.on) throw CoreError("Analyzer eval is unavailable")
                            api.client.call("analyzer.eval_export", buildJsonObject {
                                put("profile_id", profile)
                                put("activity_id", activityId)
                                put("eval_revision", review.revision)
                                put("source_ids", JsonArray(exactIds.map { JsonPrimitive(it) }))
                                put("include_context", withContext)
                            }).toString().encodeToByteArray()
                        }
                        if (saved != null) onSaved(saved)
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        error = "Couldn't save the reviewed eval. Check access or choose another destination."
                    } finally {
                        state.finish()
                    }
                }
            }) { Text(if (state.saving) "Saving…" else "Save eval") }
        },
        dismissButton = { TextButton(enabled = !state.saving, onClick = onClose) { Text("Cancel") } },
    )
}
