package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
internal data class AnalyzerPromptSummary(val id: Long, val title: String = "", val summary: String = "")

@Serializable
internal data class AnalyzerPrompt(
    val available: Boolean = false,
    val template: String = "",
    @SerialName("summary_ids") val summaryIds: List<Long> = emptyList(),
    @SerialName("omitted_summary_count") val omittedSummaryCount: Int = 0,
    @SerialName("followup_id") val followUpId: Long = 0,
    val summaries: List<AnalyzerPromptSummary> = emptyList(),
    val evidence: List<FollowUpEvidence> = emptyList(),
) {
    fun sentSummaries(): List<AnalyzerPromptSummary> {
        val retained = summaries.associateBy { it.id }
        return summaryIds.distinct().map { retained[it] ?: AnalyzerPromptSummary(it) }
    }
}

@Composable
internal fun MatterPromptInspection(key: Any, load: suspend () -> AnalyzerPrompt, onSource: (FollowUpEvidence) -> Unit) {
    var expanded by remember(key) { mutableStateOf(false) }
    var prompt by remember(key) { mutableStateOf<AnalyzerPrompt?>(null) }
    LaunchedEffect(key, expanded) {
        prompt = null
        if (expanded) {
            prompt = try { load() }
            catch (e: Exception) { e.rethrowCancellation(); AnalyzerPrompt() }
        }
    }
    SettingsRow(if (expanded) "Hide prompt" else "Inspect prompt", onClick = { expanded = !expanded })
    if (!expanded) return
    val data = prompt
    when {
        data == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
        !data.available -> Text("Prompt details are unavailable.")
        else -> {
            if (data.template.isNotBlank()) SelectionContainer { Text(data.template) }
            if (data.followUpId > 0) Text("Target Matter #${data.followUpId}",
                style = MaterialTheme.typography.bodySmall)
            val summaries = data.sentSummaries()
            if (summaries.isNotEmpty()) SelectionContainer {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("Matter summaries sent", style = MaterialTheme.typography.titleSmall)
                    for (entry in summaries) {
                        Text(listOf(entry.title, "#${entry.id}").filter { it.isNotBlank() }.joinToString(" · "),
                            style = MaterialTheme.typography.labelMedium)
                        if (entry.summary.isNotBlank()) Text(entry.summary, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
            if (data.omittedSummaryCount > 0) Text("${data.omittedSummaryCount} additional summaries omitted",
                style = MaterialTheme.typography.bodySmall)
            for (source in data.evidence) {
                val allowed = isMuxLocalLink(source.link)
                SettingsRow(source.title.ifBlank { "Source message" }, enabled = allowed,
                    onClick = if (allowed) ({ onSource(source) }) else null)
            }
        }
    }
}
