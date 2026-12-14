package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.material3.Checkbox
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlinx.datetime.LocalDateTime
import kotlinx.datetime.TimeZone
import kotlinx.datetime.toInstant
import kotlinx.datetime.toLocalDateTime
import kotlin.time.Instant
import kotlin.uuid.ExperimentalUuidApi
import kotlin.uuid.Uuid

@Serializable
internal data class FollowUpPattern(val kind: String = "literal", val value: String)

@Serializable
internal data class FollowUpTrigger(
    val id: Long = 0,
    val revision: Long = 0,
    val enabled: Boolean = true,
    val kind: String = "manual",
    @SerialName("account_id") val accountId: String = "",
    @SerialName("conversation_id") val conversationId: Long = 0,
    val from: FollowUpPattern? = null,
    val to: FollowUpPattern? = null,
    val cc: FollowUpPattern? = null,
    val subject: FollowUpPattern? = null,
    val body: FollowUpPattern? = null,
    @SerialName("starts_at") val startsAt: Long = 0,
    @SerialName("expires_at") val expiresAt: Long = 0,
    @SerialName("alarm_at") val alarmAt: Long = 0,
    @SerialName("calendar_event_id") val calendarEventId: Long = 0,
)

@Serializable
private data class FollowUpTriggerRun(val queued: Boolean = false)

@OptIn(ExperimentalUuidApi::class)
@Composable
internal fun FollowUpTriggerSettings(
    api: Api, profile: String, row: FollowUp, active: Boolean, accountNames: Map<String, String>, onChanged: () -> Unit,
) {
    var rows by remember(api, profile, row.id) { mutableStateOf<List<FollowUpTrigger>?>(null) }
    var edit by remember(api, profile, row.id) { mutableStateOf<FollowUpTrigger?>(null) }
    val scopedAccounts = row.evidence.orEmpty().map { it.accountId }.filter { it.isNotBlank() }.toSet()
    var reload by remember(api, profile, row.id) { mutableIntStateOf(0) }
    var busy by remember(api, profile, row.id) { mutableStateOf(false) }
    var feedback by remember(api, profile, row.id) { mutableStateOf("") }
    val operationIds = remember(api, profile, row.id, row.revision) { mutableMapOf<Long, String>() }
    val scope = rememberCoroutineScope()
    LaunchedEffect(api, profile, row.id, row.revision, active, reload) {
        if (active) try {
            rows = api.client.request("followups.triggers", followUpParams(profile) { put("id", row.id) })
        } catch (e: Exception) {
            e.rethrowCancellation()
            rows = null
            feedback = "Couldn't load triggers."
        }
    }
    fun mutate(block: suspend () -> Unit) {
        if (busy || !active) return
        busy = true
        feedback = ""
        scope.launch {
            try {
                block()
                reload++
                onChanged()
            } catch (e: Exception) {
                e.rethrowCancellation()
                feedback = e.message ?: "Couldn't update this trigger."
                reload++
                onChanged()
            } finally { busy = false }
        }
    }
    Text("Triggers", style = MaterialTheme.typography.titleSmall)
    for (trigger in rows.orEmpty()) {
        SettingsRow(trigger.kind.triggerName(), if (trigger.enabled) "Enabled" else "Off",
            onClick = { edit = trigger }, enabled = !busy)
        if (trigger.enabled && trigger.kind == "manual") {
            TextButton(enabled = !busy && active, onClick = {
                mutate {
                    val op = operationIds.getOrPut(trigger.id) { Uuid.random().toString() }
                    val result = api.client.request<FollowUpTriggerRun>("followups.run_trigger", followUpParams(profile) {
                        put("id", row.id)
                        put("expected_revision", row.revision)
                        put("trigger_id", trigger.id)
                        put("operation_id", op)
                    })
                    operationIds.remove(trigger.id)
                    feedback = if (result.queued) "Queued" else "This run wasn't queued."
                }
            }) { Text("Run manual trigger") }
        }
    }
    if (rows != null && edit == null) TextButton(enabled = !busy && active, onClick = { edit = FollowUpTrigger() }) {
        Text("Add trigger")
    }
    edit?.let { original -> key(original.id, original.revision) {
        FollowUpTriggerEditor(original, row.links.orEmpty(), accountNames.filterKeys { it in scopedAccounts }, busy || !active, onCancel = { edit = null },
            onRemove = if (original.id == 0L) null else {
                {
                    mutate {
                        api.client.call("followups.remove_trigger", followUpParams(profile) {
                            put("id", row.id)
                            put("trigger_id", original.id)
                            put("expected_revision", row.revision)
                        })
                        edit = null
                    }
                }
            },
            onSave = { draft ->
                mutate {
                    api.client.call("followups.set_trigger", followUpParams(profile) {
                        put("id", row.id)
                        put("expected_revision", row.revision)
                        put("trigger", MostJson.encodeToJsonElement(draft))
                    })
                    edit = null
                }
            })
    } }
    if (feedback.isNotBlank()) Text(feedback, style = MaterialTheme.typography.bodySmall)
}

private fun String.triggerName() = when (this) {
    "arrival" -> "On message arrival"
    "alarm" -> "At linked calendar event"
    else -> "Manual"
}

@Composable
private fun FollowUpTriggerEditor(
    original: FollowUpTrigger, links: List<FollowUpLink>, accounts: Map<String, String>, busy: Boolean,
    onCancel: () -> Unit, onRemove: (() -> Unit)?, onSave: (FollowUpTrigger) -> Unit,
) {
    var draft by remember { mutableStateOf(original) }
    var dateFields by remember(draft.kind) { mutableStateOf(listOf(
        followUpLocalTime(draft.startsAt), followUpLocalTime(draft.expiresAt), followUpLocalTime(draft.alarmAt),
    )) }
    fun dateField(index: Int, value: String) {
        dateFields = dateFields.mapIndexed { position, old -> if (position == index) value else old }
    }
    val times = dateFields.map(::followUpTimestamp)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        for (kind in listOf("manual", "arrival", "alarm")) {
            FilterChip(selected = draft.kind == kind, onClick = {
                if (kind != draft.kind) draft = FollowUpTrigger(original.id, original.revision, draft.enabled, kind)
            }, label = { Text(kind.triggerName()) }, enabled = !busy)
        }
        Row {
            Checkbox(draft.enabled, { draft = draft.copy(enabled = it) }, enabled = !busy)
            Text("Enabled", modifier = Modifier.align(androidx.compose.ui.Alignment.CenterVertically))
        }
        if (draft.kind == "arrival") {
            if (accounts.isNotEmpty()) {
                Text("Account")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    accounts.forEach { (id, name) ->
                        FilterChip(draft.accountId == id,
                            onClick = { draft = draft.copy(accountId = if (draft.accountId == id) "" else id) },
                            label = { Text(name.ifBlank { "Account" }) }, enabled = !busy)
                    }
                }
            }
            for (chat in links.filter { it.kind == "chat" || it.conversationId > 0 }
                .distinctBy { if (it.kind == "chat") it.id else it.conversationId }) {
                val id = if (chat.kind == "chat") chat.id else chat.conversationId
                if (chat.link.isNotBlank()) FilterChip(selected = draft.conversationId == id,
                    onClick = { draft = draft.copy(conversationId = if (draft.conversationId == id) 0 else id) },
                    label = { Text(chat.title.ifBlank { "Linked chat" }) }, enabled = !busy)
            }
            PatternField("From", draft.from, busy) { draft = draft.copy(from = it) }
            PatternField("To", draft.to, busy) { draft = draft.copy(to = it) }
            PatternField("Cc", draft.cc, busy) { draft = draft.copy(cc = it) }
            PatternField("Subject", draft.subject, busy) { draft = draft.copy(subject = it) }
            PatternField("Body", draft.body, busy) { draft = draft.copy(body = it) }
            FollowUpTimeField("Starts", dateFields[0], busy) { dateField(0, it) }
            FollowUpTimeField("Expires", dateFields[1], busy) { dateField(1, it) }
        }
        if (draft.kind == "alarm") {
            for (event in links.filter { it.kind == "event" && it.link.isNotBlank() }) {
                FilterChip(selected = draft.calendarEventId == event.id,
                    onClick = {
                        draft = draft.copy(calendarEventId = if (draft.calendarEventId == event.id) 0 else event.id)
                        dateField(2, "")
                    },
                    label = { Text(event.title.ifBlank { "Linked event" }) }, enabled = !busy)
            }
            FollowUpTimeField("Alarm time", dateFields[2], busy) {
                dateField(2, it)
                if (it.isNotBlank()) draft = draft.copy(calendarEventId = 0)
            }
        }
        val valid = when (draft.kind) {
            "alarm" -> times[2] != null && (draft.calendarEventId > 0 || times[2] != 0L)
            "arrival" -> times[0] != null && times[1] != null &&
                (times[0] == 0L || times[1] == 0L || times[0]!! < times[1]!!) &&
                (draft.accountId.isNotBlank() || draft.conversationId > 0 ||
                    listOf(draft.from, draft.to, draft.cc, draft.subject, draft.body).any { it != null })
            else -> true
        }
        Row {
            TextButton(enabled = !busy && valid, onClick = {
                onSave(draft.copy(startsAt = times[0] ?: 0, expiresAt = times[1] ?: 0, alarmAt = times[2] ?: 0))
            }) { Text("Save trigger") }
            TextButton(enabled = !busy, onClick = onCancel) { Text("Cancel") }
            if (onRemove != null) TextButton(enabled = !busy, onClick = onRemove) { Text("Remove") }
        }
    }
}

@Composable
private fun PatternField(label: String, pattern: FollowUpPattern?, busy: Boolean, onChange: (FollowUpPattern?) -> Unit) {
    var regex by remember(pattern?.kind) { mutableStateOf(pattern?.kind == "regex") }
    OutlinedTextField(pattern?.value.orEmpty(), { value ->
        onChange(value.takeIf { it.isNotEmpty() }?.let { FollowUpPattern(if (regex) "regex" else "literal", it) })
    }, label = { Text(label) }, singleLine = true, enabled = !busy, modifier = Modifier.fillMaxWidth())
    FilterChip(regex, onClick = {
        regex = !regex
        pattern?.let { onChange(it.copy(kind = if (regex) "regex" else "literal")) }
    }, label = { Text("Regular expression for ${label.lowercase()}") }, enabled = !busy)
}

@OptIn(kotlin.time.ExperimentalTime::class)
private fun followUpLocalTime(at: Long): String = if (at == 0L) "" else Instant.fromEpochMilliseconds(at)
    .toLocalDateTime(TimeZone.currentSystemDefault()).toString().replace('T', ' ')

@OptIn(kotlin.time.ExperimentalTime::class)
private fun followUpTimestamp(value: String): Long? {
    if (value.isBlank()) return 0
    return runCatching {
        val zone = TimeZone.currentSystemDefault()
        val local = LocalDateTime.parse(value.trim().replace(' ', 'T'))
        val instant = local.toInstant(zone)
        instant.toEpochMilliseconds().takeIf { instant.toLocalDateTime(zone) == local }
    }.getOrNull()
}

@Composable
private fun FollowUpTimeField(label: String, value: String, busy: Boolean, onChange: (String) -> Unit) {
    OutlinedTextField(value, onChange, label = { Text(label) }, singleLine = true, enabled = !busy,
        modifier = Modifier.fillMaxWidth(), isError = followUpTimestamp(value) == null,
        supportingText = { Text("Local time · YYYY-MM-DD HH:MM") })
}
