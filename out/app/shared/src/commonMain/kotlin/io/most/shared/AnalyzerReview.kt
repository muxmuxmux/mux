package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class AnalyzerResolution(val followup: FollowUp? = null, val clarification: String? = null)

internal suspend fun Api.resolveAnalyzerReview(profile: String, review: AnalyzerReview, instruction: String): AnalyzerResolution =
    client.request("analyzer.resolve", buildJsonObject {
        put("profile_id", profile)
        put("item_id", review.itemId)
        put("review_revision", review.reviewRevision)
        put("text", instruction.trim())
    })

@Composable
internal fun AnalyzerReviewRow(review: AnalyzerReview, onOpen: () -> Unit) {
    Column(Modifier.fillMaxWidth().clickable(onClick = onOpen).padding(horizontal = 16.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text(review.title.ifBlank { "Follow-up proposal" }, style = MaterialTheme.typography.titleSmall)
        Text(listOfNotNull("Needs review", review.progress.takeIf { it.isNotBlank() }).joinToString(" · "),
            style = MaterialTheme.typography.bodySmall)
        if (review.ts > 0) Text(friendlyTime(review.ts, MinuteClock.now), style = MaterialTheme.typography.labelSmall)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AnalyzerReviewPage(
    api: Api, profile: String, route: Screen.FollowUpReview, onBack: () -> Unit,
    onResolved: (Long?) -> Unit, onSource: (String, MuxAILinkDestination) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val active = LocalScreenActive.current && profile == route.profile
    var review by remember { mutableStateOf<AnalyzerReview?>(null) }
    var confirmed by remember { mutableStateOf<FollowUp?>(null) }
    var text by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(active) }
    var notice by remember { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val reload = remember { Channel<Unit>(Channel.CONFLATED) }
    LaunchedEffect(api, active) {
        if (!active) return@LaunchedEffect
        launch {
            api.client.events.collect {
                if (it.type() == "analyzer.changed" || it.type() in FollowUpAccessEvents) {
                    review = null
                    confirmed = null
                    reload.trySend(Unit)
                }
            }
        }
        reload.trySend(Unit)
        reload.receiveAsFlow().collectLatest {
            loading = true
            review = try {
                val proposal = api.analyzerReviews(profile).firstOrNull {
                    it.itemId == route.itemId && it.reviewRevision == route.revision
                }
                confirmed = proposal?.takeIf { it.followUpId > 0 }?.let {
                    api.client.request<FollowUp>("followups.get", buildJsonObject {
                        put("profile_id", profile)
                        put("id", it.followUpId)
                    }).takeIf { current -> current.revision == it.revision && current.id == it.followUpId }
                }
                proposal?.takeIf { it.followUpId == 0L || confirmed != null }
            } catch (e: Exception) {
                e.rethrowCancellation()
                null
            } finally { loading = false }
        }
    }
    Scaffold(topBar = { TopAppBar(title = { Text(if (review?.decision == "tracking_update") "Tracking update" else "Follow-up") },
        navigationIcon = { BackIconButton(onBack) }) }) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            val proposal = review
            when {
                !active -> if (profile != route.profile) Text("This proposal belongs to a different profile.")
                loading -> LinearProgressIndicator(Modifier.fillMaxWidth())
                proposal == null -> Text("This proposal changed or is no longer available. Return to Mux AI Activity to refresh it.")
                else -> {
                    Text(proposal.title.ifBlank { "Follow-up proposal" }, style = MaterialTheme.typography.headlineSmall)
                    Text(proposal.label, color = MaterialTheme.colorScheme.primary)
                    if (proposal.progress.isNotBlank()) Text(proposal.progress)
                    if (proposal.nextAction.isNotBlank()) {
                        Text("Proposed next action", style = MaterialTheme.typography.titleSmall)
                        Text(proposal.nextAction)
                    }
                    confirmed?.let { current ->
                        Text("Current follow-up", style = MaterialTheme.typography.titleSmall)
                        Text(listOfNotNull(current.title, current.statusLabel, current.progress.takeIf { it.isNotBlank() },
                            current.due.takeIf { it > 0 }?.let { "Due " + shortDate(it) }).joinToString(" · "))
                    }
                    proposal.trackingLink?.takeIf { isMuxLocalLink(it.link) }?.let { tracking ->
                        SettingsRow("Open tracked item", enabled = !busy, onClick = {
                            scope.launch {
                                try {
                                    val destination = api.resolveMuxAILink(tracking.link, profile)
                                    if (!tracking.matches(destination)) throw CoreError(MuxAILinkUnavailable)
                                    onSource(tracking.link, destination)
                                } catch (e: Exception) {
                                    e.rethrowCancellation()
                                    error = "Tracked item unavailable"
                                    reload.trySend(Unit)
                                }
                            }
                        })
                    }
                    val source = proposal.evidence
                    if (isMuxLocalLink(source.link)) SettingsRow(source.title.ifBlank { "Open source message" },
                        listOf(networkLabel(source.network), friendlyTime(source.ts, MinuteClock.now)).joinToString(" · "),
                        enabled = !busy, onClick = {
                            scope.launch {
                                try {
                                    val destination = api.resolveMuxAILink(source.link, profile)
                                    if (destination.conversationId != source.conversationId || destination.item?.id != source.itemId)
                                        throw CoreError(MuxAILinkUnavailable)
                                    onSource(source.link, destination)
                                } catch (e: Exception) {
                                    e.rethrowCancellation()
                                    error = "Source unavailable"
                                    reload.trySend(Unit)
                                }
                            }
                        }) else Text("Source unavailable")
                    fun submit(instruction: String) {
                        if (busy) return
                        busy = true
                        notice = null
                        error = null
                        scope.launch {
                            try {
                                val result = api.resolveAnalyzerReview(profile, proposal, instruction)
                                if (result.clarification.isNullOrBlank()) onResolved(result.followup?.id)
                                else notice = result.clarification
                            } catch (e: Exception) {
                                e.rethrowCancellation()
                                error = "Couldn't resolve this proposal."
                                reload.trySend(Unit)
                            } finally { busy = false }
                        }
                    }
                    TextButton(onClick = { submit("dismiss") }, enabled = !busy) { Text("Dismiss") }
                    val hint = when (proposal.decision) {
                        "review" -> "Enter create: followed by a title to track this separately."
                        "tracking_update" -> "Type accept to apply this Tracking update."
                        else -> "Type accept to apply the proposed change."
                    }
                    Text(hint, style = MaterialTheme.typography.bodySmall)
                    FollowUpCommandComposer(api, text, { text = it }, enabled = !busy, label = "Review decision") {
                        submit(text)
                    }
                }
            }
            notice?.let { Text(it) }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
        }
    }
}
