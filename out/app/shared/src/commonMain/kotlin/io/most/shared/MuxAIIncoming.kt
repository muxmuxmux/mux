package io.most.shared

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class IncomingBatchInput(
    val available: Boolean = false,
    val inputCount: Int = 0,
    val reason: String = "",
    val evidence: List<FollowUpEvidence> = emptyList(),
    val activity: List<IncomingBatchActivity> = emptyList(),
)

@Serializable
internal data class IncomingBatchActivity(
    val kind: String,
    val text: String = "",
    val tool: String = "",
    val isError: Boolean = false,
)

private val incomingReadSlots = Semaphore(2)

internal fun canReadIncomingBatch(activeProfile: String?, batchProfile: String, incognito: Boolean): Boolean =
    !incognito && batchProfile.isNotBlank() && activeProfile == batchProfile

internal suspend fun Api.incomingBatchInput(profile: String, turnId: String): IncomingBatchInput {
    val run = turnId.removePrefix("incoming_").toLongOrNull()
    if (profile.isBlank() || run == null || run <= 0 || turnId != "incoming_$run") return IncomingBatchInput()
    val result = client.request<IncomingBatchInput>("muxai.incoming.input", followUpParams(profile) { put("turn_id", turnId) })
    if (!result.available && result.reason != "partial_sources") return result.copy(evidence = emptyList(), activity = emptyList())
    val verified = result.evidence.filter { it.conversationId > 0 && it.itemId > 0 && isMuxLocalLink(it.link) }
    val complete = result.available && verified.isNotEmpty() && verified.size == result.evidence.size &&
        (result.inputCount == 0 || verified.size == result.inputCount)
    return if (complete) result else result.withAvailableSources(verified)
}

private fun IncomingBatchInput.withAvailableSources(sources: List<FollowUpEvidence>) = copy(
    available = false, reason = if (sources.isEmpty()) "sources_unavailable" else "partial_sources",
    evidence = sources, activity = emptyList(),
)

@Composable
internal fun rememberIncomingBatchInput(api: Api, batch: MuxAICardView.IncomingBatch): IncomingBatchInput? {
    val privacyRevision = IncognitoState.revision
    var input by remember(api, batch.profile, batch.turnId, privacyRevision) { mutableStateOf<IncomingBatchInput?>(null) }
    LaunchedEffect(api, batch.profile, batch.turnId, privacyRevision) {
        val reload = Channel<Unit>(Channel.CONFLATED)
        var accessEpoch = 0L
        var evidence: List<FollowUpEvidence> = emptyList()
        val removedConversations = mutableSetOf<Long>()
        launch(start = CoroutineStart.UNDISPATCHED) {
            api.client.events.collect { event ->
                val type = event.type()
                if (type in FollowUpAccessEvents || type == "conversation.removed" || type == "conversation.deleted" || type == "conversation.changed") {
                    val conversation = if (type == "conversation.changed") {
                        (event["conversation"] as? JsonObject)?.long("id") ?: return@collect
                    } else event.long("conversation_id") ?: 0L
                    if (type == "item.changed" || type.startsWith("conversation.")) {
                        if (conversation > 0 && evidence.isNotEmpty() && evidence.none { it.conversationId == conversation }) return@collect
                    }
                    accessEpoch++
                    if ((type == "conversation.removed" || type == "conversation.deleted") && evidence.any { it.conversationId == conversation }) {
                        removedConversations.add(conversation)
                    }
                    input = null
                    reload.trySend(Unit)
                }
            }
        }
        reload.trySend(Unit)
        reload.receiveAsFlow().collectLatest {
            val epoch = accessEpoch
            val read = try {
                incomingReadSlots.withPermit {
                    if (epoch == accessEpoch && !IncognitoState.on && IncognitoState.revision == privacyRevision)
                        api.incomingBatchInput(batch.profile, batch.turnId) else IncomingBatchInput()
                }
            } catch (e: Exception) { e.rethrowCancellation(); IncomingBatchInput(reason = "read_failed") }
            if (epoch == accessEpoch && !IncognitoState.on && IncognitoState.revision == privacyRevision) {
                val current = read.evidence.filterNot { it.conversationId in removedConversations }
                evidence = current
                input = if (current.size == read.evidence.size) read else read.withAvailableSources(current)
            }
        }
    }
    return input
}

@Composable
internal fun IncomingBatchSources(
    batch: MuxAICardView.IncomingBatch,
    input: IncomingBatchInput?,
    onSource: (FollowUpEvidence) -> Unit,
    enabled: Boolean,
) {
    var expanded by remember(batch.profile, batch.turnId) { mutableStateOf(false) }
    TextButton(onClick = { expanded = !expanded }) {
        Text(if (expanded) "Hide input" else if (batch.inputCount > 0) "Input (${batch.inputCount})" else "Show input")
    }
    if (!expanded) return
    val current = input
    if (current == null) {
        LinearProgressIndicator(Modifier.fillMaxWidth())
        return
    }
    if (!current.available) {
        val count = current.inputCount.takeIf { it > 0 } ?: batch.inputCount
        val detail = when (current.reason) {
            "partial_sources" -> "${current.evidence.size} of $count original inputs are still available."
            "sources_unavailable" -> "The original sources are no longer available."
            "audit_not_retained" -> "Source details were not retained for this run."
            "read_failed" -> "Couldn’t check the original sources. Reopen the chat to try again."
            else -> "This run’s input is unavailable."
        }
        Text(detail, style = MaterialTheme.typography.bodySmall)
    }
    for (source in current.evidence) {
        val title = source.title.ifBlank { "Source message" }
        if (enabled) TextButton(onClick = { onSource(source) }) { Text(title) }
        else Text(title, style = MaterialTheme.typography.labelMedium)
        if (source.preview.isNotBlank()) SelectionContainer { Text(source.preview) }
    }
}

@Composable
internal fun IncomingBatchTranscript(turnId: String, activity: List<IncomingBatchActivity>) {
    activity.forEachIndexed { index, entry ->
        key(turnId, index, entry.kind) {
            val rowId = "$turnId:$index"
            when (entry.kind) {
                "assistant" -> if (entry.text.isNotBlank()) {
                    MuxAIReplyRow(MuxAIReplyView(rowId, entry.text, inert = true), item = null, actions = null)
                }
                "reasoning_summary" -> if (entry.text.isNotBlank()) {
                    MuxAIReasoningRow(MuxAIReasoningSummary(rowId, entry.text))
                }
                "tool_call" -> ToolCard("Requested · ${incomingToolLabel(entry.tool)}", emptyList(), null)
                "tool_result" -> ToolCard(
                    "${if (entry.isError) "Failed" else "Result"} · ${incomingToolLabel(entry.tool)}", emptyList(), null,
                )
                else -> Unit
            }
        }
    }
}

private fun incomingToolLabel(tool: String): String = when (tool) {
    "mux.search_matters" -> "Search Matters"
    "mux.get_matters" -> "Read Matters"
    "mux.create_matter" -> "Create a Matter"
    "mux.update_matter" -> "Update a Matter"
    "mux.find_matter_tracking" -> "Find Tracking sources"
    "mux.update_matter_tracking" -> "Update Tracking"
    "mux.suggest_incoming_reply" -> "Suggest a reply"
    else -> "Tool"
}
