package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.IconButton
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal val LocalOpenAnalyzerActivity = staticCompositionLocalOf<(() -> Unit)?> { null }

@Serializable
internal data class AnalyzerActivity(
    val waiting: AnalyzerWaiting? = null,
    val entries: List<AnalyzerActivityEntry> = emptyList(),
    val running: Boolean = false,
    @SerialName("can_run_now") val canRunNow: Boolean = false,
    @SerialName("status_reason") val statusReason: String = "queue_empty",
)

@Serializable
internal data class AnalyzerWaiting(
    val reason: String,
    val pending: Int = 0,
    @SerialName("next_eligible_ts") val nextEligible: Long = 0,
) {
    val label: String get() = when (reason) {
        "disabled" -> "Analyzer is paused"
        "runtime_unavailable" -> "On-device Analyzer unavailable"
        "incognito" -> "Paused in Incognito"
        "host_conditions_unknown" -> "Waiting for device readiness"
        "host_ineligible" -> "Waiting for suitable device conditions"
        "device_in_use" -> "Waiting for the screen to turn off"
        "device_asleep" -> "Waiting for the phone to wake"
        "device_memory" -> "Waiting for more available memory"
        "device_power" -> "Waiting for sufficient battery or charging"
        "device_thermal" -> "Waiting for the device to cool"
        "recent_run" -> "A batch just ran"
        "queue_empty" -> "Waiting for new messages"
        "running" -> "A batch is already running"
        "started" -> "Batch requested"
        "debouncing" -> "Waiting for the next batch window"
        "daily_budget" -> "Daily call limit reached"
        "eligible", "ready" -> "Waiting for the next eligible opportunity"
        else -> "Waiting for Analyzer status"
    }
}

@Serializable
internal data class AnalyzerActivityEntry(
    val id: Long,
    val ts: Long,
    val phase: String,
    val reason: String,
    @SerialName("model_invoked") val modelInvoked: Boolean = false,
    val model: String = "",
    val evidence: List<FollowUpEvidence> = emptyList(),
    @SerialName("prompt_available") val promptAvailable: Boolean = false,
    @SerialName("eval_available") val evalAvailable: Boolean = false,
    @SerialName("audited_input") val auditedInput: Boolean = false,
) {
    val label: String get() = when (phase) {
        "started" -> "Batch started"
        "rules" -> "Checked known signals"
        "model_started" -> if (model == "granite-3.3-2b-instruct") {
            "Dispatching Granite 3.3 2B Instruct"
        } else "Dispatching on-device model"
        "proposal" -> "Staged a proposal"
        "noop" -> "No change needed"
        "rejected" -> "Rejected a result"
        "applied" -> "Applied a review decision"
        "dismissed" -> "Dismissed a proposal"
        "failed" -> "Batch failed"
        "cancelled" -> "Batch stopped"
        else -> "Recorded Analyzer activity"
    }

    fun summary(now: Long): String = listOfNotNull(
        ts.takeIf { it > 0 }?.let { friendlyTime(it, now) },
        "Model dispatch attempted".takeIf { modelInvoked && phase != "model_started" },
        detail,
    ).joinToString(" · ")

    val detail: String? get() = when (reason) {
        "stale_or_ineligible" -> "The source, target, or scope was no longer eligible"
        "inference_failed" -> "The local model did not finish"
        "context_limit" -> "The input did not fit the local model’s context limit"
        "inference_deadline" -> "The local model exceeded its time limit"
        "token_count_failed" -> "The local runtime could not count input tokens"
        "runtime_unavailable" -> "The on-device runtime was unavailable during the batch"
        "generation_failed" -> "The local runtime could not generate a usable response"
        "generation_setup_failed" -> "The local runtime could not initialize generation"
        "generation_decode_failed" -> "The local model’s decoder failed"
        "generation_output_limit" -> "The local model reached its output limit"
        "invalid_output" -> "The result failed validation"
        "ineligible_decision" -> "The suggested action did not match the available evidence"
        "host_or_scope_changed" -> "Device conditions or access changed"
        "device_in_use" -> "The screen turned on during an automatic batch"
        "device_asleep" -> "The device entered sleep"
        "device_memory" -> "The device needed more free memory"
        "device_power" -> "Battery or power settings no longer allowed the batch"
        "device_thermal" -> "The device got too warm"
        "host_conditions_unknown" -> "The latest device readiness check expired or was unavailable"
        "incognito" -> "Incognito was enabled"
        "active_profile_changed" -> "The active profile changed"
        "analyzer_access_changed" -> "Analyzer settings or source access changed"
        "run_interrupted" -> "The local run was interrupted"
        else -> null
    }
}

internal suspend fun Api.analyzerActivity(profile: String, previewSources: Boolean = false): AnalyzerActivity =
    client.request("analyzer.activity", buildJsonObject {
        put("profile_id", profile)
        if (previewSources) put("preview_sources", true)
    })

@Serializable
private data class AnalyzerRunRequest(val reason: String = "")

internal class AnalyzerChatState {
    var activity by mutableStateOf<AnalyzerActivity?>(null)
    var readError by mutableStateOf(false)
    var requestStatus by mutableStateOf<String?>(null)
    var requesting by mutableStateOf(false)
    var accessEpoch by mutableIntStateOf(0)
    val reload = Channel<Unit>(Channel.CONFLATED)

    fun onEvent(event: JsonObject, profile: String) {
        when (event.type()) {
            in FollowUpAccessEvents, "conversation.removed", "conversation.deleted" -> invalidateAccess()
            "conversation.changed" -> {
                val changed = event["conversation"] as? JsonObject ?: return
                val id = changed.long("id") ?: return
                val cited = activity?.entries?.any { row -> row.evidence.any { it.conversationId == id } } == true
                val unavailable = (changed["archive_read_only"] as? JsonPrimitive)?.content == "true" ||
                    (changed["request"] as? JsonPrimitive)?.content == "true" ||
                    (changed["kind"] as? JsonPrimitive)?.content == "story_feed"
                if (cited || unavailable) invalidateAccess()
            }
            "analyzer.changed" -> {
                val changedProfile = (event["profile_id"] as? JsonPrimitive)?.content
                if (changedProfile != null && changedProfile != profile) return
                if ((event["access_changed"] as? JsonPrimitive)?.content == "true") invalidateAccess()
                else {
                    requestStatus = null
                    reload.trySend(Unit)
                }
            }
        }
    }

    fun acceptRead(epoch: Int, data: AnalyzerActivity?) {
        if (epoch != accessEpoch || IncognitoState.on) return
        activity = data
        readError = data == null
    }

    private fun invalidateAccess() {
        accessEpoch++
        activity = null
        requestStatus = null
        reload.trySend(Unit)
    }
}

@Composable
internal fun rememberAnalyzerChatState(api: Api, profile: String): AnalyzerChatState {
    val state = remember(api, profile) { AnalyzerChatState() }
    LaunchedEffect(state) {
        launch(start = CoroutineStart.UNDISPATCHED) {
            api.client.events.collect { event -> state.onEvent(event, profile) }
        }
        state.reload.trySend(Unit)
        state.reload.receiveAsFlow().collectLatest {
            val epoch = state.accessEpoch
            val data = try { api.analyzerActivity(profile, previewSources = true) }
                catch (e: Exception) { e.rethrowCancellation(); null }
            state.acceptRead(epoch, data)
        }
    }
    return state
}

@Composable
internal fun AnalyzerActivityMenuItem(shown: Boolean, toggle: () -> Unit) {
    DropdownMenuItem(
        text = { Text(if (shown) "Hide Analyzer activity" else "Show Analyzer activity") },
        onClick = toggle,
    )
}

@Composable
internal fun FloatingAnalyzerActivityMenu(shown: Boolean, toggle: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) {
            Icon(Glyphs.More, contentDescription = "Chat actions")
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            AnalyzerActivityMenuItem(shown) { open = false; toggle() }
        }
    }
}

@Composable
internal fun AnalyzerChatStatusBar(api: Api, profile: String, state: AnalyzerChatState) {
    val openActivity = LocalOpenAnalyzerActivity.current
    val scope = rememberCoroutineScope()
    val activity = state.activity
    val waiting = activity?.waiting
    val latest = activity?.entries?.firstOrNull()
    val status = when {
        activity?.running == true -> if (latest?.phase == "model_started") latest.label else "Running a batch"
        state.requestStatus != null -> state.requestStatus.orEmpty()
        waiting != null -> {
            val pending = when (waiting.pending) {
                0 -> ""
                1 -> " · 1 source queued"
                else -> " · ${waiting.pending} sources queued"
            }
            waiting.label + pending
        }
        state.readError -> "Couldn't load Analyzer activity"
        activity == null -> "Loading Analyzer activity"
        else -> AnalyzerWaiting(activity.statusReason).label
    }
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Text(status, Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite },
            style = MaterialTheme.typography.bodySmall)
        if (state.readError) TextButton(onClick = { state.reload.trySend(Unit) }) { Text("Retry") }
        if (openActivity != null) TextButton(onClick = openActivity) { Text("Activity") }
        TextButton(enabled = activity?.canRunNow == true && !state.requesting, onClick = {
            state.requesting = true
            scope.launch {
                val epoch = state.accessEpoch
                try {
                    val result = api.client.request<AnalyzerRunRequest>("analyzer.run_now",
                        buildJsonObject { put("profile_id", profile) })
                    if (epoch == state.accessEpoch && !IncognitoState.on) {
                        state.requestStatus = if (result.reason == "started") null else AnalyzerWaiting(result.reason).label
                    }
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    if (epoch == state.accessEpoch) state.requestStatus = "Couldn't request a batch"
                } finally {
                    state.requesting = false
                    state.reload.trySend(Unit)
                }
            }
        }) { Text("Run batch now") }
    }
    HorizontalDivider()
}

@Composable
internal fun AnalyzerChatEntry(api: Api, profile: String, state: AnalyzerChatState, entry: AnalyzerActivityEntry) {
    val openSource = LocalOpenMuxAIToolSource.current
    val scope = rememberCoroutineScope()
    var sourcesVisible by remember(profile, entry.id, state.accessEpoch) { mutableStateOf(false) }
    var sourceError by remember(profile, entry.id, state.accessEpoch) { mutableStateOf(false) }
    val sources = entry.evidence.filter { isMuxLocalLink(it.link) }
    val preview = analyzerChatInput(sources, entry.auditedInput, sourcesVisible)
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp)) {
        Text("Analyzer · Automatic activity", Modifier.padding(horizontal = 16.dp),
            style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (preview != null) {
            SettingsRow(preview.label, preview.caption, onClick = { sourcesVisible = !sourcesVisible },
                value = if (sourcesVisible) "Collapse" else "Expand")
        }
        if (preview != null && sourcesVisible) for (source in preview.expanded) {
            val detail = listOf(networkLabel(source.network), source.preview).filter { it.isNotBlank() }.joinToString("\n")
            SettingsRow(source.title.ifBlank { "Source" }, detail, onClick = if (openSource != null) ({
                sourceError = false
                val epoch = state.accessEpoch
                scope.launch {
                    val destination = try { api.resolveMuxAILink(source.link, profile) }
                        catch (e: Exception) { e.rethrowCancellation(); null }
                    if (IncognitoState.on || epoch != state.accessEpoch ||
                        state.activity?.entries?.any { it.id == entry.id && source in it.evidence } != true) return@launch
                    if (destination == null || destination.conversationId != source.conversationId ||
                        (destination.item?.id ?: 0) != source.itemId) {
                        sourceError = true
                        state.reload.trySend(Unit)
                    } else openSource(source.link, destination, profile)
                }
            }) else null)
        }
        if (sourceError) Text("Source unavailable", color = MaterialTheme.colorScheme.error)
        SettingsRow(entry.label, entry.summary(MinuteClock.now))
    }
}

internal data class AnalyzerChatInput(val label: String, val caption: String, val expanded: List<FollowUpEvidence>)

internal fun analyzerChatInput(
    sources: List<FollowUpEvidence>,
    auditedInput: Boolean,
    expanded: Boolean,
): AnalyzerChatInput? {
    if (sources.isEmpty()) return null
    val title = sources.first().title.ifBlank { networkLabel(sources.first().network).ifBlank { "Source" } }.take(100)
    val remaining = sources.size - 1
    val caption = if (remaining == 0) title else "$title + $remaining more"
    val kind = if (auditedInput) "Input sources" else "Related sources"
    val count = if (sources.size == 1) "1 source" else "${sources.size} sources"
    return AnalyzerChatInput("$kind · $count", caption, if (expanded) sources else emptyList())
}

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

internal suspend fun Api.analyzerPrompt(profile: String, activityId: Long): AnalyzerPrompt =
    client.request("analyzer.prompt", buildJsonObject {
        put("profile_id", profile)
        put("activity_id", activityId)
    })

private data class AnalyzerActivitySnapshot(
    val status: AnalyzerStatus,
    val activity: AnalyzerActivity,
    val reviews: List<AnalyzerReview>,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AnalyzerActivityPage(
    api: Api, profile: String, onBack: () -> Unit, onReview: (AnalyzerReview) -> Unit,
    onSource: (String, MuxAILinkDestination) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val active = LocalScreenActive.current
    val reload = remember(api, profile) { Channel<Unit>(Channel.CONFLATED) }
    var snapshot by remember(api, profile) { mutableStateOf<AnalyzerActivitySnapshot?>(null) }
    var readError by remember(api, profile) { mutableStateOf(false) }
    var sourceError by remember(api, profile) { mutableStateOf(false) }
    var inspectionEpoch by remember(api, profile) { mutableIntStateOf(0) }
    var evalReview by remember(api, profile) { mutableStateOf<AnalyzerEvalSaveState?>(null) }
    val savedEval = remember(api, profile) { SnackbarHostState() }
    LaunchedEffect(reload, active) {
        if (!active) return@LaunchedEffect
        launch {
            api.client.events.collect { event ->
                if (event.type() == "analyzer.changed" || event.type() in FollowUpAccessEvents) {
                    if (event.type() != "analyzer.changed") {
                        snapshot = null
                        if (evalReview?.refreshAccess() != true) evalReview = null
                    }
                    inspectionEpoch++
                    reload.trySend(Unit)
                }
            }
        }
        reload.trySend(Unit)
        reload.receiveAsFlow().collectLatest {
            snapshot = try {
                coroutineScope {
                    val status = async { api.analyzerStatus(profile) }
                    val activity = async { api.analyzerActivity(profile) }
                    val reviews = async { api.analyzerReviews(profile) }
                    AnalyzerActivitySnapshot(status.await(), activity.await(), reviews.await()).also { readError = false }
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                readError = true
                null
            }
        }
    }

    fun open(source: FollowUpEvidence) {
        sourceError = false
        scope.launch {
            try {
                val destination = api.resolveMuxAILink(source.link, profile)
                if (destination.conversationId != source.conversationId || (destination.item?.id ?: 0) != source.itemId)
                    throw CoreError(MuxAILinkUnavailable)
                onSource(source.link, destination)
            } catch (e: Exception) {
                e.rethrowCancellation()
                sourceError = true
                reload.trySend(Unit)
            }
        }
    }

    if (active && !IncognitoState.on) evalReview?.let { review -> key(review) {
        AnalyzerEvalExport(api, profile, review, onClose = { evalReview = null }) { receipt ->
            evalReview = null
            scope.launch {
                savedEval.showSnackbar(receipt.displayName?.let { "Saved $it" } ?: "Analyzer eval saved")
            }
        }
    } }

    Scaffold(
        topBar = { TopAppBar(title = { Text("Mux AI Activity") }, navigationIcon = { BackIconButton(onBack) }) },
        snackbarHost = { SnackbarHost(savedEval) },
    ) { padding ->
        Column(Modifier.fillMaxSize().padding(padding).verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)) {
            val data = snapshot
            if (data == null) {
                if (readError) SettingsRow("Couldn't load Analyzer activity", onClick = { reload.trySend(Unit) }, value = "Retry")
                else LinearProgressIndicator(Modifier.fillMaxWidth())
            } else {
                Text(data.status.label, style = MaterialTheme.typography.titleMedium)
                data.activity.waiting?.let { waiting ->
                    if (waiting.label != data.status.label) Text(waiting.label)
                    if (waiting.pending > 0) Text("${waiting.pending} queued", style = MaterialTheme.typography.bodySmall)
                    if (waiting.nextEligible > 0) Text("Eligible from " + exactTime(waiting.nextEligible),
                        style = MaterialTheme.typography.bodySmall)
                }
                if (data.status.runtimeAvailable || data.status.callsToday > 0) {
                    Text("${data.status.callsToday} of ${data.status.callLimit} local calls today",
                        style = MaterialTheme.typography.bodySmall)
                }

                val reviews = data.reviews.filter { it.itemId > 0 && it.reviewRevision.isNotBlank() }.distinctBy { it.itemId }
                if (reviews.isNotEmpty()) {
                    HorizontalDivider()
                    Text("Needs review", style = MaterialTheme.typography.titleSmall)
                    for (proposal in reviews) AnalyzerReviewRow(proposal) { if (active) onReview(proposal) }
                }
                HorizontalDivider()
                Text("Recent batches and decisions", style = MaterialTheme.typography.titleSmall)
                if (data.activity.entries.isEmpty()) Text("No Analyzer activity yet.")
                for (entry in data.activity.entries) key(entry.id) {
                    var expanded by rememberSaveable { mutableStateOf(false) }
                    SettingsRow(entry.label, entry.summary(MinuteClock.now), onClick = if (entry.evidence.isNotEmpty()) ({ expanded = !expanded }) else null,
                        value = if (entry.evidence.isEmpty()) null else if (expanded) "Hide sources" else "Sources")
                    if (expanded) for (source in entry.evidence) {
                        SettingsRow(source.title.ifBlank { "Source" }, networkLabel(source.network),
                            enabled = active && isMuxLocalLink(source.link),
                            onClick = if (active && isMuxLocalLink(source.link)) ({ open(source) }) else null)
                    }
                    if (active && entry.evalAvailable) {
                        SettingsRow("Export eval", onClick = { evalReview = AnalyzerEvalSaveState(entry.id) })
                    }
                    if (active && entry.promptAvailable) key(inspectionEpoch) {
                        AnalyzerPromptInspection(entry.id, load = { api.analyzerPrompt(profile, entry.id) }, onSource = ::open)
                    }
                }
            }
            if (sourceError) Text("Source unavailable", color = MaterialTheme.colorScheme.error)
        }
    }
}

@Composable
internal fun AnalyzerPromptInspection(key: Any, load: suspend () -> AnalyzerPrompt, onSource: (FollowUpEvidence) -> Unit) {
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
            if (data.followUpId > 0) Text("Target Follow-up #${data.followUpId}",
                style = MaterialTheme.typography.bodySmall)
            val summaries = data.sentSummaries()
            if (summaries.isNotEmpty()) SelectionContainer {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text("Follow-up summaries sent", style = MaterialTheme.typography.titleSmall)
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
