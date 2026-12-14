package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.unit.dp
import androidx.compose.ui.text.style.TextOverflow
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put

internal const val FollowUpsChanged = "followups.changed"
internal val FollowUpAccessEvents = setOf("account.changed", "account.removed", "profiles.changed",
    "item.changed", "settings.changed", "chat.incognito_changed", "tracking.changed", "core.ready", "desktop.connected")

@Serializable
internal data class FollowUp(
    val id: Long,
    val revision: Long,
    val title: String,
    val status: String,
    val progress: String = "",
    @SerialName("due_ts") val due: Long = 0,
    @SerialName("reminder_ts") val reminder: Long = 0,
    @SerialName("activity_ts") val activity: Long = 0,
    @SerialName("closed_ts") val closed: Long = 0,
    val evidence: List<FollowUpEvidence>? = null,
    val history: List<FollowUpHistory>? = null,
    val content: String = "",
    val summary: String = "",
    @SerialName("next_action") val nextAction: String = "",
    @SerialName("read_through_revision") val readThroughRevision: Long = 0,
    val unread: Boolean = false,
    @SerialName("latest_entry") val latestEntry: FollowUpThreadEntry? = null,
    val timeline: List<FollowUpThreadEntry>? = null,
    val links: List<FollowUpLink>? = null,
    val avatar: FollowUpAvatar? = null,
    @SerialName("sync_conflicts") val syncConflicts: List<FollowUpSyncConflict> = emptyList(),
) {
    val statusLabel: String get() = when (status) {
        "open" -> "Open"
        "waiting" -> "Waiting"
        "needs_review" -> "Needs review"
        "done" -> "Done"
        "dismissed" -> "Dismissed"
        else -> status
    }
}

@Serializable
internal data class FollowUpSyncConflict(
    val id: String,
    @SerialName("field") val fieldName: String,
    val variants: List<FollowUpSyncValue>,
    val proposal: String = "",
) {
    val label: String get() = when (fieldName) {
        "title" -> "Title"
        "progress" -> "Progress"
        "content" -> "Notes"
        "summary" -> "Summary"
        "next_action" -> "Next action"
        "due" -> "Due date"
        "lifecycle" -> "Status"
        else -> "Follow-up"
    }

    fun display(value: FollowUpSyncValue): String = when (fieldName) {
        "due" -> if (value.ts > 0) shortDate(value.ts) else "No due date"
        "lifecycle" -> value.text.replaceFirstChar { it.uppercase() }
        else -> value.text.ifBlank { "Cleared" }
    }
}

@Serializable
internal data class FollowUpSyncValue(val text: String = "", val ts: Long = 0)

@Serializable
internal data class FollowUpEvidence(
    @SerialName("conversation_id") val conversationId: Long,
    @SerialName("item_id") val itemId: Long,
    val title: String = "",
    @SerialName("account_id") val accountId: String = "",
    val network: String = "",
    val ts: Long = 0,
    val link: String = "",
    val preview: String = "",
)

@Serializable
internal data class FollowUpHistory(val ts: Long, val text: String)

@Serializable
internal data class FollowUpThreadEntry(
    val revision: Long,
    val sequence: Long,
    val ts: Long,
    val kind: String,
    val text: String = "",
    val title: String = "",
    val reason: String = "",
    val result: String = "",
    val status: String = "",
    @SerialName("approval_id") val approvalId: String = "",
    val links: List<FollowUpLink>? = null,
) {
    val preview: String get() = text.ifBlank { reason }
}

@Serializable
internal data class FollowUpLink(
    val kind: String,
    val id: Long,
    @SerialName("conversation_id") val conversationId: Long = 0,
    val title: String = "",
    val link: String = "",
)

@Serializable
internal data class FollowUpAvatar(
    val kind: String,
    val value: String = "",
    val link: FollowUpLink? = null,
    val title: String = "",
    @SerialName("event_type") val eventType: String = "",
    @SerialName("all_day") val allDay: Boolean = false,
    @SerialName("picture_uri") val pictureUri: String = "",
) {
    val eventKind: CalendarEventAvatarKind? get() = if (link?.kind == "event")
        calendarEventAvatarKind(title, eventType, allDay) else null
    val localPicture: String get() = calendarEventAvatarUris(pictureUri, emptyList()).firstOrNull().orEmpty()
}

internal fun FollowUp.rowPreview(): String {
    val latest = if (unread) latestEntry?.let { entry ->
        val preferred = if (entry.kind in setOf("tool", "tool_call", "tool_result"))
            entry.reason.ifBlank { entry.text } else entry.text.ifBlank { entry.reason }
        preferred.ifBlank { entry.title }.replace(Regex("""\s+"""), " ").trim().take(200).ifBlank {
            when (entry.kind) {
                "user", "user_message" -> "Your message"
                "assistant", "assistant_reply" -> "Mux AI replied"
                "tool", "tool_call", "tool_result" -> "Tool activity"
                "trigger", "trigger_run" -> "Trigger activity"
                "approval" -> "Approval requested"
                else -> "Follow-up updated"
            }
        }
    } else null
    return latest ?: nextAction.ifBlank { progress }.ifBlank { statusLabel }
}

@Serializable
private data class FollowUpTurn(@SerialName("turn_id") val id: String)

@Serializable
private data class FollowUpTurnStage(
    @SerialName("profile_id") val profile: String,
    val id: Long,
    @SerialName("turn_id") val turnId: String,
    val state: String,
    val label: String = "",
    @SerialName("approval_id") val approvalId: String = "",
    val approval: MuxAIApproval? = null,
) {
    val finished: Boolean get() = state in setOf("completed", "failed", "cancelled", "capped")
}

internal inline fun followUpParams(profile: String, body: JsonObjectBuilder.() -> Unit) =
    buildJsonObject { put("profile_id", profile); body() }

private val applyTriggerPrefix = Regex("""^apply\s+trigger(?:\s|$)""", RegexOption.IGNORE_CASE)
private val applyTriggerCommand = Regex("""apply\s+trigger\s+([1-9][0-9]*)""", RegexOption.IGNORE_CASE)

internal fun isTriggerReviewCommand(text: String): Boolean = applyTriggerPrefix.containsMatchIn(text.trim())

private fun FollowUpThreadEntry.canConfirm(currentRevision: Long): Boolean =
    kind == "trigger" && status == "review" && sequence > 0 && revision == currentRevision && text.isNotBlank()

internal suspend fun Api.confirmFollowUpTrigger(profile: String, row: FollowUp, command: String): FollowUp {
    val sequence = applyTriggerCommand.matchEntire(command.trim())?.groupValues?.get(1)?.toLongOrNull()
        ?: throw CoreError("Use apply trigger followed by the displayed sequence number.")
    if (row.timeline.orEmpty().none { it.sequence == sequence && it.canConfirm(row.revision) })
        throw CoreError("This trigger review is no longer available. Check the thread for the current proposal.")
    return client.request("followups.resolve_trigger", followUpParams(profile) {
        put("id", row.id)
        put("sequence", sequence)
        put("expected_revision", row.revision)
    })
}

@Composable
internal fun FollowUpAIContext(rows: List<FollowUp>, onOpen: (Long) -> Unit) {
    var expanded by rememberSaveable { mutableStateOf(false) }
    SettingsRow(if (expanded) "Hide AI context" else "AI context", onClick = { expanded = !expanded })
    if (expanded) {
        for (row in rows.filter { it.status != "done" && it.status != "dismissed" }.distinctBy { it.id }) {
            key(row.id) { SettingsRow(row.title, row.summary, onClick = { onOpen(row.id) }) }
        }
    }
}

internal const val FollowUpPageSize = 100

internal suspend fun Api.followUps(
    profile: String, past: Boolean, query: String, filter: HubFilter, before: FollowUp? = null,
): List<FollowUp> {
    val networks = filter.networks.distinct()
    val accounts = filter.accountIds.distinct()
    // The RPC projects against exact scopes. Union multiple single scopes and deduplicate by stable ID.
    val rows = networks.ifEmpty { listOf("") }.flatMap { network ->
        accounts.ifEmpty { listOf("") }.flatMap { account ->
            client.request<List<FollowUp>>("followups.list", followUpParams(profile) {
                put("bucket", if (past) "past" else "active")
                put("query", query.trim().take(128))
                put("limit", FollowUpPageSize)
                if (before != null) {
                    put("before_ts", if (past) before.closed else before.activity)
                    put("before_id", before.id)
                }
                if (network.isNotBlank()) put("network", network)
                if (account.isNotBlank()) put("account_id", account)
                if (filter.unreadOnly) put("unread_only", true)
            })
        }
    }
    return orderFollowUps(rows, past).take(FollowUpPageSize)
}

internal fun orderFollowUps(rows: List<FollowUp>, past: Boolean): List<FollowUp> =
    rows.distinctBy { it.id }.sortedWith(compareByDescending<FollowUp> { if (past) it.closed else it.activity }
        .thenByDescending { it.id })

internal fun followUpSections(active: List<FollowUp>, past: List<FollowUp>): Pair<List<FollowUp>, List<FollowUp>> {
    val newest = (active + past).groupBy { it.id }.values.map { versions -> versions.maxBy { it.revision } }
    val (closed, open) = newest.partition { it.status == "done" || it.status == "dismissed" }
    return orderFollowUps(open, past = false) to orderFollowUps(closed, past = true)
}

internal data class FollowUpFeedRow(val thread: Thread? = null, val followUp: FollowUp? = null)

internal fun mergeFollowUpFeed(
    threads: List<Thread>, followUps: List<FollowUp>, keepAhead: (Thread) -> Boolean = { false },
): List<FollowUpFeedRow> = buildList {
    val remaining = followUps.distinctBy { it.id }.sortedWith(compareByDescending<FollowUp> { it.activity }.thenByDescending { it.id }).iterator()
    var next = if (remaining.hasNext()) remaining.next() else null
    for (thread in threads) {
        while (!keepAhead(thread) && next?.let { it.activity > thread.lastActivityTs } == true) {
            add(FollowUpFeedRow(followUp = next))
            next = if (remaining.hasNext()) remaining.next() else null
        }
        add(FollowUpFeedRow(thread = thread))
    }
    next?.let { add(FollowUpFeedRow(followUp = it)) }
    remaining.forEach { add(FollowUpFeedRow(followUp = it)) }
}

@Composable
internal fun FollowUpCommandComposer(
    api: Api, text: String, onText: (String) -> Unit, enabled: Boolean, label: String, action: String = "Apply", onApply: () -> Unit,
) {
    val draft by rememberUpdatedState(text)
    val change by rememberUpdatedState(onText)
    val voice = remember { ComposerVoiceHost({ draft }, { draft.length }, { change(it) }, send = null) }
    val active = LocalScreenActive.current
    OutlinedTextField(text, onText, label = { Text(label) }, modifier = Modifier.fillMaxWidth(), enabled = enabled)
    if (active) DictationControl(api, voice, "Follow-up dictation only inserts text.")
    Button(enabled = active && enabled && !voice.active.value && text.isNotBlank(), onClick = onApply) { Text(action) }
}

@Composable
internal fun FollowUpRow(row: FollowUp, api: Api? = null, onOpen: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onOpen).padding(horizontal = 16.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
        FollowUpArtwork(api, row.avatar)
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(row.title, style = MaterialTheme.typography.titleSmall,
                fontWeight = if (row.unread) androidx.compose.ui.text.font.FontWeight.Bold else null)
            Text(row.rowPreview(),
                style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (row.activity > 0) Text(friendlyTime(row.activity, MinuteClock.now), style = MaterialTheme.typography.labelSmall)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun FollowUpPage(
    api: Api, profile: String, id: Long,
    onBack: () -> Unit, onSource: (String, MuxAILinkDestination) -> Unit,
) {
    val scope = rememberCoroutineScope()
    var row by remember(api, profile, id) { mutableStateOf<FollowUp?>(null) }
    var text by rememberSaveable(profile, id) { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var loading by remember { mutableStateOf(id > 0) }
    var error by remember { mutableStateOf<String?>(null) }
    val triggers = remember(api, profile, id) { Channel<Unit>(Channel.CONFLATED) }
    val active = LocalScreenActive.current
    val visibleTarget by rememberUpdatedState(if (active) profile to id else null)
    var turnId by remember(api, profile, id) { mutableStateOf<String?>(null) }
    var stage by remember(api, profile, id) { mutableStateOf<FollowUpTurnStage?>(null) }
    var earlyStage by remember(api, profile, id) { mutableStateOf<FollowUpTurnStage?>(null) }
    var submitting by remember(api, profile, id) { mutableStateOf(false) }
    var displayedSequence by remember(api, profile, id) { mutableLongStateOf(0L) }
    var accountNames by remember(api, profile, id) { mutableStateOf<Map<String, String>>(emptyMap()) }
    LaunchedEffect(api, profile, id, active) {
        if (id > 0 && active) {
            accountNames = try { api.accounts().associate { it.id to it.prefs.label.ifBlank { it.remoteName } } }
                catch (e: Exception) { e.rethrowCancellation(); emptyMap() }
        }
    }
    LaunchedEffect(triggers) {
        if (id == 0L) return@LaunchedEffect
        launch { api.client.events.collect { event ->
            when (event.type()) {
                "followups.turn.stage" -> {
                    val update = runCatching { MostJson.decodeFromJsonElement<FollowUpTurnStage>(event) }.getOrNull()
                    if (update != null && update.profile == profile && update.id == id) {
                        if (update.turnId == turnId) stage = update
                        else if (submitting) earlyStage = update
                    }
                }
                FollowUpsChanged -> triggers.trySend(Unit)
                in FollowUpAccessEvents -> {
                    row = null
                    stage = null
                    turnId = null
                    earlyStage = null
                    displayedSequence = 0
                    triggers.trySend(Unit)
                }
            }
        } }
        triggers.trySend(Unit)
        triggers.receiveAsFlow().collectLatest {
            try {
                val fresh = api.client.request<FollowUp>("followups.get", followUpParams(profile) { put("id", id) })
                if (fresh.revision >= (row?.revision ?: 0)) row = fresh
            } catch (e: Exception) {
                e.rethrowCancellation()
                row = null
                error = "Couldn't load this follow-up."
            } finally { loading = false }
        }
    }
    fun perform(block: suspend () -> Unit) {
        if (busy || !active) return
        busy = true
        error = null
        scope.launch {
            try { block() } catch (e: Exception) {
                e.rethrowCancellation()
                error = if (e.message?.contains("follow-up changed; reload and retry", ignoreCase = true) == true ||
                    e.message?.contains("follow-up conflict changed", ignoreCase = true) == true)
                    "This follow-up changed. Review it and try again."
                else "Couldn't update this follow-up."
                if (id > 0) triggers.trySend(Unit)
            } finally { busy = false }
        }
    }
    fun useSyncVersion(conflict: FollowUpSyncConflict, choice: FollowUpSyncValue) = perform {
        api.client.call("followups.resolve_sync_conflict", followUpParams(profile) {
            put("id", id)
            put("sync_conflict_id", conflict.id)
            put("sync_choice", MostJson.encodeToJsonElement(choice))
        })
        triggers.trySend(Unit)
    }
    fun openLink(source: FollowUpLink) = perform {
        val destination = if (isMuxLocalLink(source.link)) try { api.resolveMuxAILink(source.link, profile) }
            catch (e: Exception) { e.rethrowCancellation(); null } else null
        if (visibleTarget != (profile to id)) return@perform
        if (destination != null && source.matches(destination)) onSource(source.link, destination)
        else error = "Source unavailable"
    }
    val current = row
    val readThrough = current?.readThroughRevision ?: 0
    LaunchedEffect(api, profile, id, active, displayedSequence, readThrough) {
        if (!active || current == null || displayedSequence <= readThrough) return@LaunchedEffect
        try {
            api.client.call("followups.mark_read", followUpParams(profile) {
                put("id", id)
                put("through_revision", displayedSequence)
            })
        } catch (e: Exception) {
            e.rethrowCancellation()
        }
    }
    val listState = rememberLazyListState()
    val reveal = rememberTimeReveal()
    val newest = current?.timeline.orEmpty().maxOfOrNull { it.sequence }
    val toNewest = rememberScrollToNewest(listState, newest)
    Scaffold(topBar = {
        TopAppBar(title = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                if (current != null) FollowUpArtwork(api.takeIf { active }, current.avatar)
                Text(current?.title ?: "Follow-up",
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }, navigationIcon = { BackIconButton(onBack) })
    }) { padding ->
        ChatThreadBody(padding) {
            if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
            if (current != null) {
                BoxWithConstraints(Modifier.weight(1f).fillMaxWidth()) {
                    val detailsHeight = maxHeight / 2
                    Column(Modifier.fillMaxSize()) {
                        var details by rememberSaveable(profile, id) { mutableStateOf(false) }
                        Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.surfaceContainerHigh) {
                            Column(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                                SettingsRow(if (details) "Hide details" else "Show details",
                                    summary = if (current.syncConflicts.isNotEmpty()) "Changes from your devices need review"
                                        else current.nextAction.ifBlank { current.statusLabel }, onClick = { details = !details })
                                if (details) Column(Modifier.heightIn(max = detailsHeight).verticalScroll(rememberScrollState())
                                    .padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                    for (conflict in current.syncConflicts) {
                                        Text(conflict.label, style = MaterialTheme.typography.titleSmall)
                                        for ((index, variant) in conflict.variants.withIndex()) {
                                            SelectionContainer { Text(conflict.display(variant)) }
                                            TextButton(enabled = !busy && active, onClick = { useSyncVersion(conflict, variant) }) {
                                                Text("Use version ${index + 1}")
                                            }
                                        }
                                        if (conflict.proposal.isNotBlank()) {
                                            Text("Suggested merge", style = MaterialTheme.typography.titleSmall)
                                            SelectionContainer { Text(conflict.proposal) }
                                            TextButton(enabled = !busy && active,
                                                onClick = { useSyncVersion(conflict, FollowUpSyncValue(text = conflict.proposal)) }) {
                                                Text("Use suggested merge")
                                            }
                                        }
                                    }
                                    SelectionContainer {
                                        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                            if (current.content.isNotBlank()) Text(current.content)
                                            if (current.summary.isNotBlank()) Text(current.summary)
                                            if (current.progress.isNotBlank()) Text(current.progress)
                                        }
                                    }
                                    for (source in current.links.orEmpty().filterNot { it.kind == "tracking" }) {
                                        FollowUpSourceRow(source) { openLink(source) }
                                    }
                                    FollowUpTrackingConnections(api, profile, current.id,
                                        current.links.orEmpty().filter { it.kind == "tracking" }, !busy && active,
                                        onOpen = ::openLink, onChange = { link, remove ->
                                            perform {
                                                row = api.client.request("followups.attach", followUpParams(profile) {
                                                    put("id", current.id)
                                                    put("expected_revision", current.revision)
                                                    put("link", buildJsonObject {
                                                        put("kind", link.kind)
                                                        put("id", link.id)
                                                        put("conversation_id", link.conversationId)
                                                    })
                                                    put("remove", remove)
                                                })
                                                triggers.trySend(Unit)
                                            }
                                        })
                                    FollowUpAvatarSettings(current.avatar, !busy && active) { avatar ->
                                        perform {
                                            api.client.call("followups.update", followUpParams(profile) {
                                                put("id", current.id)
                                                put("expected_revision", current.revision)
                                                put("avatar", MostJson.encodeToJsonElement(avatar))
                                            })
                                            triggers.trySend(Unit)
                                        }
                                    }
                                    FollowUpTriggerSettings(api, profile, current, active, accountNames, onChanged = { triggers.trySend(Unit) })
                                    if (!current.evidence.isNullOrEmpty()) {
                                        HorizontalDivider()
                                        Text("Linked sources", style = MaterialTheme.typography.titleSmall)
                                        for (source in current.evidence) {
                                            val label = listOf(source.title, source.network.takeIf { it.isNotBlank() }?.let(::networkLabel).orEmpty(), accountNames[source.accountId].orEmpty()).filter { it.isNotBlank() }.joinToString(" · ")
                                            if (!isMuxLocalLink(source.link)) Text("Source unavailable")
                                            else SettingsRow(label.ifBlank { "Open source message" },
                                                source.ts.takeIf { it > 0 }?.let { friendlyTime(it, MinuteClock.now) }.orEmpty(), onClick = {
                                                    perform {
                                                        val destination = try { api.resolveMuxAILink(source.link, profile) }
                                                        catch (e: Exception) { e.rethrowCancellation(); null }
                                                        if (visibleTarget != (profile to id)) return@perform
                                                        if (destination?.conversationId == source.conversationId &&
                                                            (destination.item?.id ?: 0L) == source.itemId) {
                                                            onSource(source.link, destination)
                                                        } else {
                                                            error = "Source unavailable"
                                                            triggers.trySend(Unit)
                                                        }
                                                    }
                                                })
                                        }
                                    }
                                    val inspectedTurn = turnId?.takeIf { stage?.finished == true }
                                    if (active && inspectedTurn != null) AnalyzerPromptInspection(
                                        key = Triple(profile, id, inspectedTurn),
                                        load = {
                                            api.client.request("followups.turn_prompt", followUpParams(profile) {
                                                put("id", id)
                                                put("turn_id", inspectedTurn)
                                            })
                                        },
                                        onSource = { source ->
                                            openLink(FollowUpLink(if (source.itemId > 0) "message" else "chat",
                                                source.itemId.takeIf { it > 0 } ?: source.conversationId,
                                                source.conversationId, source.title, source.link))
                                        },
                                    )
                                    if (current.status != "dismissed") TextButton(enabled = !busy, onClick = {
                                        perform {
                                            row = api.client.request("followups.dismiss", followUpParams(profile) {
                                                put("id", current.id); put("revision", current.revision)
                                            })
                                        }
                                    }) { Text("Dismiss") }
                                    if (current.due > 0) Text("Due " + shortDate(current.due))
                                    if (current.reminder > 0) Text("Review " + friendlyTime(current.reminder, MinuteClock.now))
                                }
                            }
                        }
                        ChatMessageTimeline(listState, reveal, Modifier.weight(1f).fillMaxWidth()) {
                            if (current.timeline.isNullOrEmpty() && current.history.isNullOrEmpty()) {
                                item(key = "empty") { Text("No messages yet", Modifier.padding(12.dp),
                                    color = MaterialTheme.colorScheme.onSurfaceVariant) }
                            }
                            for (entry in current.timeline.orEmpty().sortedByDescending { it.sequence }) item(key = entry.sequence) {
                                Column(Modifier.fillMaxWidth().onGloballyPositioned { coordinates ->
                                    val visible = coordinates.boundsInWindow()
                                    if (active && visible.width > 0 && visible.height > 0 &&
                                        visible.height >= coordinates.size.height / 2f)
                                        displayedSequence = maxOf(displayedSequence, entry.sequence)
                                }) {
                                    if (entry.kind == "trigger" && entry.status == "review" && entry.text.isNotBlank()) {
                                        Surface(Modifier.fillMaxWidth(), shape = RoundedCornerShape(12.dp),
                                            color = MaterialTheme.colorScheme.surfaceContainerHigh) {
                                            SelectionContainer {
                                                Column(Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                                    Text("Trigger proposal ${entry.sequence}", style = MaterialTheme.typography.titleSmall)
                                                    Text(entry.text)
                                                    if (entry.reason.isNotBlank()) Text(entry.reason, style = MaterialTheme.typography.bodySmall)
                                                    if (entry.canConfirm(current.revision)) Text(
                                                        "To apply, send: apply trigger ${entry.sequence}", style = MaterialTheme.typography.labelMedium)
                                                }
                                            }
                                        }
                                    } else if (entry.kind == "tool" || entry.kind == "tool_call") {
                                        ToolCard(entry.text.ifBlank { "Tool call" },
                                            entry.ts.takeIf { it > 0 }?.let { listOf("Time" to friendlyTime(it, MinuteClock.now)) }.orEmpty(),
                                            null, entry.reason)
                                    } else if (entry.kind in setOf("assistant", "assistant_reply") && entry.text.isNotBlank()) {
                                        MuxAIReplyRow(MuxAIReplyView("followup:${current.id}:${entry.sequence}", entry.text),
                                            item = null, actions = null, onLocalLink = { link ->
                                                (entry.links.orEmpty() + current.links.orEmpty()).firstOrNull { it.link == link }?.let(::openLink)
                                            })
                                    } else if (entry.kind == "outcome" && entry.status == "calendar_event_created") {
                                        val receipt = remember(entry.result) {
                                            runCatching { MostJson.decodeFromString<MuxAICalendarEventReceipt>(entry.result) }.getOrNull()
                                        }
                                        if (receipt != null) MuxAICalendarReceiptCard(api, receipt)
                                    } else if (entry.preview.isNotBlank()) {
                                        RevealRow(reveal, entry.ts) {
                                            LocalChatTextBubble(entry.preview, fromMe = entry.kind in setOf("user", "user_message"))
                                        }
                                    }
                                    for (source in entry.links.orEmpty()) FollowUpSourceRow(source) { openLink(source) }
                                }
                            }
                            if (current.timeline.isNullOrEmpty()) {
                                current.history.orEmpty().asReversed().forEachIndexed { index, entry ->
                                    item(key = "history:$index") { RevealRow(reveal, entry.ts) {
                                        LocalChatTextBubble(entry.text, fromMe = false)
                                    } }
                                }
                            }
                        }
                    }
                }
                val currentStage = stage
                ReplyComposer(channels = emptyList(), newChats = emptyList(), selected = null,
                    sending = busy || !active || (turnId != null && currentStage?.finished != true),
                    onPick = {}, draft = text, onDraft = { text = it }, allowMentions = false,
                    leading = {
                        val host = LocalComposerVoice.current
                        if (active && host != null) DictationControl(api, host, "Follow-up dictation only inserts text.")
                    },
                    contextBar = {
                        if (currentStage?.label?.isNotBlank() == true) Text(currentStage.label)
                        currentStage?.approval?.takeIf {
                            currentStage.state == "approval" && it.id.isNotBlank() && it.id == currentStage.approvalId
                        }?.let { approval ->
                            ApprovalCard(api, MuxAICardView.Approval("pending", approval, ""), null, allowPersistent = false)
                        }
                    },
                    onSend = {
                        if (isTriggerReviewCommand(text)) {
                            perform {
                                val command = text.trim()
                                try {
                                    row = api.confirmFollowUpTrigger(profile, current, command)
                                    if (text.trim() == command) text = ""
                                    triggers.trySend(Unit)
                                } catch (e: Exception) {
                                    e.rethrowCancellation()
                                    error = e.message ?: "Couldn't apply this trigger proposal."
                                    triggers.trySend(Unit)
                                }
                            }
                        } else perform {
                            val submitted = text
                            submitting = true
                            earlyStage = null
                            try {
                                val started = api.client.request<FollowUpTurn>("followups.turn", followUpParams(profile) {
                                    put("id", current.id)
                                    put("text", submitted.trim())
                                })
                                turnId = started.id
                                stage = earlyStage?.takeIf { it.turnId == started.id }
                                if (text == submitted) text = ""
                                toNewest()
                                triggers.trySend(Unit)
                            } finally {
                                submitting = false
                                earlyStage = null
                            }
                        }
                    },
                )
            }
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 12.dp)) }
        }
    }
}

internal fun FollowUpLink.matches(destination: MuxAILinkDestination): Boolean = id > 0 && when (kind) {
    "chat" -> destination.conversationId == id && destination.item == null
    "tracking" -> destination.trackingSourceId == id && destination.conversationId > 0 && destination.item == null
    "person" -> destination.personId == id
    "message", "email", "event" -> destination.item?.id == id &&
        (conversationId == 0L || destination.conversationId == conversationId) &&
        (kind != "event" || destination.item.kind == "event")
    else -> false
}

@Composable
private fun FollowUpSourceRow(source: FollowUpLink, onOpen: () -> Unit) {
    if (isMuxLocalLink(source.link)) SettingsRow(source.title.ifBlank { "Open linked ${source.kind}" }, onClick = onOpen)
    else Text("Source unavailable", style = MaterialTheme.typography.bodySmall)
}

private val followUpAvatarPalette = listOf("blue", "green", "purple", "orange", "pink", "gray")

@Composable
internal fun FollowUpArtwork(api: Api?, avatar: FollowUpAvatar?) {
    val choice = avatar?.takeIf { it.kind == "explicit" || it.kind == "theme" }
    val event = if (choice == null) avatar?.eventKind else null
    val picture = if (choice == null) avatar?.localPicture.orEmpty() else ""
    val bitmap by key(api, picture) {
        produceState<androidx.compose.ui.graphics.ImageBitmap?>(null) {
            value = if (api != null && picture.isNotEmpty()) try { avatarBitmap(api, picture, 80) }
                catch (e: Exception) { e.rethrowCancellation(); null } else null
        }
    }
    val current = bitmap.takeIf { api != null && picture.isNotEmpty() }
    val modifier = Modifier.size(40.dp).clip(CircleShape)
    if (current != null) {
        Image(current, null, modifier, contentScale = ContentScale.Crop)
        return
    }
    val colors = MaterialTheme.colorScheme
    val color = when (choice?.value) {
        "blue", "purple" -> colors.primaryContainer
        "green", "gray" -> colors.secondaryContainer
        "pink", "orange" -> colors.tertiaryContainer
        else -> colors.surfaceVariant
    }
    Box(modifier.background(event?.let { Color(it.backgroundArgb) } ?: color), contentAlignment = Alignment.Center) {
        Icon(event?.glyph ?: railViewIcon(RailView.FollowUps), contentDescription = null,
            modifier = Modifier.size(20.dp), tint = event?.let { Color(it.foregroundArgb) } ?: colors.onSurfaceVariant)
    }
}

@Composable
private fun FollowUpAvatarSettings(choice: FollowUpAvatar?, enabled: Boolean, onChoose: (FollowUpAvatar) -> Unit) {
    var editing by remember { mutableStateOf(false) }
    SettingsRow(if (editing) "Hide avatar choices" else "Change avatar", onClick = { editing = !editing }, enabled = enabled)
    if (editing) {
        SettingsRow("Automatic", enabled = enabled, value = if (choice == null) "Selected" else null,
            onClick = { onChoose(FollowUpAvatar("none")); editing = false })
        for (color in followUpAvatarPalette) SettingsRow(color.replaceFirstChar { it.titlecase() }, enabled = enabled,
            value = if (choice?.kind == "explicit" && choice.value == color) "Selected" else null,
            onClick = { onChoose(FollowUpAvatar("explicit", color)); editing = false })
    }
}
