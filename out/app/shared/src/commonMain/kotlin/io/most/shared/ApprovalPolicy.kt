package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.FilterChip
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Approval settings (mux-ai.md "Approval settings", mcp-server.md "Approval settings"): for each
// action group, Allow, Ask or Never. Reading, Mux-only changes and phone tools are allowed by
// default; anything that reaches other people or providers asks.

/** An action group with its label and what it covers. */
data class ApprovalGroup(val id: String, val label: String, val covers: String)

val approvalGroups = listOf(
    ApprovalGroup("read", "Read", "Search and read chats, messages, mail, People, calendars and stories"),
    ApprovalGroup("local", "Mux-only changes", "Drafts, archive, reminders and saved Blast audiences: changes inside mux that send nothing"),
    ApprovalGroup("send", "Send messages and replies", "Messages, email, Blast sends and feedback reports"),
    ApprovalGroup("organize", "Reactions and edits", "Reactions and edits of your own messages on the network"),
    ApprovalGroup("contacts", "Contacts", "Creating, editing and merging contacts"),
    ApprovalGroup("delete", "Delete", "Deleting messages, drafts, contacts or chats"),
    ApprovalGroup("calendar", "Calendar changes", "Creating and changing events"),
    ApprovalGroup("phone", "Phone tools", "Location, clipboard, camera, photos, flashlight, Clock and speech"),
    ApprovalGroup("settings", "Settings and accounts", "Rules and other settings changes"),
)

/** The label of a group ID, for cards. */
fun approvalGroupLabel(id: String): String = approvalGroups.firstOrNull { it.id == id }?.label ?: id

/** A group's default: reading, Mux-only changes and phone tools are allowed; anything that reaches others asks. */
fun defaultApprovalDecision(group: String): String = if (group in setOf("read", "local", "phone")) "allow" else "ask"

/** The decisions in display order with their labels. */
val approvalDecisions = listOf("allow" to "Allow", "ask" to "Ask", "never" to "Never")

/** The effective decision of [group] in [policy]. */
fun approvalDecision(policy: Map<String, String>, group: String): String =
    policy[group]?.takeIf { d -> approvalDecisions.any { it.first == d } } ?: defaultApprovalDecision(group)

internal fun uniformApprovalDecision(policy: Map<String, String>): String? =
    approvalGroups.map { approvalDecision(policy, it.id) }.distinct().singleOrNull()

/** The "Always allow …" label of a card for [group]; null when the group is unknown. */
fun alwaysAllowLabel(group: String): String? =
    approvalGroups.firstOrNull { it.id == group }?.let { "Always allow ${it.label.replaceFirstChar { c -> c.lowercase() }}" }

@Serializable
data class ApprovalPolicyView(val policy: Map<String, String> = emptyMap())

suspend fun Api.approvalPolicy(): ApprovalPolicyView = client.request("approval.policy.get")

suspend fun Api.setApprovalDecision(group: String, decision: String): ApprovalPolicyView =
    client.request("approval.policy.set", buildJsonObject { put("group", group); put("decision", decision) })

internal suspend fun Api.setAllApprovalDecisions(decision: String): ApprovalPolicyView =
    client.request("approval.policy.set", buildJsonObject {
        put("policy", buildJsonObject {
            for (group in approvalGroups) put(group.id, decision)
        })
    })

@Composable
private fun ApprovalPolicyRow(label: String, description: String, decision: String?, enabled: Boolean, onChange: (String) -> Unit) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp)) {
        Text(label)
        Text(description, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for ((d, name) in approvalDecisions) {
                FilterChip(selected = decision == d, enabled = enabled, onClick = { onChange(d) }, label = { Text(name) })
            }
        }
    }
}

/** The editor for [groups] of [policy]. */
@Composable
fun ApprovalPolicyEditor(
    policy: Map<String, String>,
    groups: List<ApprovalGroup> = approvalGroups,
    enabled: Boolean = true,
    onChange: (String, String) -> Unit,
) {
    Column(Modifier.fillMaxWidth()) {
        for (group in groups) {
            ApprovalPolicyRow(group.label, group.covers, approvalDecision(policy, group.id), enabled) {
                onChange(group.id, it)
            }
        }
    }
}

/** The mux assistant's approval settings, in the mux profile's Approvals (mux-ai.md "Profile"). */
@Composable
fun AssistantApprovalSettings(api: Api) {
    var view by remember(api) { mutableStateOf<ApprovalPolicyView?>(null) }
    var error by remember(api) { mutableStateOf<String?>(null) }
    var saving by remember(api) { mutableStateOf(false) }
    val requests = remember(api) { Mutex() }
    val scope = rememberCoroutineScope()
    suspend fun refresh() {
        requests.withLock {
            try {
                val loaded = api.approvalPolicy()
                if (view == null) error = null
                view = loaded
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (view == null) error = e.message ?: "Couldn’t load permissions."
            }
        }
    }
    fun save(update: suspend () -> ApprovalPolicyView) {
        if (saving || view == null) return
        saving = true
        scope.launch {
            try {
                requests.withLock {
                    view = update()
                    error = null
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message ?: "Couldn’t save permissions."
            } finally {
                saving = false
            }
        }
    }
    LaunchedEffect(api) {
        refresh()
        api.client.events.collect { e ->
            if (e.type() == "approval.policy.changed") refresh()
        }
    }
    Column(Modifier.fillMaxWidth()) {
        Text("What mux may do without asking", style = MaterialTheme.typography.titleSmall,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
        Text("Allow permits actions where available. Required confirmations still apply. Ask shows a card, and Never blocks the group. Every action is still recorded.",
            style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 16.dp))
        view?.let { loaded ->
            val policy = loaded.policy
            val uniform = uniformApprovalDecision(policy)
            ApprovalPolicyRow(
                "All permission groups",
                if (uniform == null) "Mixed · Choose a setting for every group." else "Choose a setting for every group.",
                uniform,
                enabled = !saving,
            ) { decision -> save { api.setAllApprovalDecisions(decision) } }
            ApprovalPolicyEditor(policy, enabled = !saving) { group, decision ->
                save { api.setApprovalDecision(group, decision) }
            }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp)) }
    }
}
