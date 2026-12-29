package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp

internal data class MatterThreadActivity(
    val title: String,
    val status: String = "",
    val reason: String = "",
    val tool: String? = null,
    val resolved: Boolean = false,
    val creation: FollowUpCreation? = null,
)

private val matterToolIdentifier = Regex("[A-Za-z][A-Za-z0-9_.-]{0,127}")

internal fun matterToolTitle(tool: String): String = when (tool) {
    "mux.create_matter" -> "Create a Matter"
    "mux.update_matter", "mux.update_followup" -> "Update this Matter"
    "mux.get_matters" -> "Read Matters"
    "mux.search_matters" -> "Search Matters"
    "mux.find_matter_tracking" -> "Find Tracking sources"
    "mux.update_matter_tracking" -> "Update Tracking"
    "mux.notify_matter" -> "Send a Matter notification"
    "mux.calendar_create" -> "Create a calendar event"
    "mux.calendar_create_local" -> "Create a calendar"
    "mux.search_chats", "mux.list_chats" -> "Find chats"
    "mux.search_messages", "mux.list_messages" -> "Read messages"
    "mux.search_email" -> "Find email"
    "mux.search_people" -> "Find people"
    "mux.save_draft" -> "Save a draft"
    "mux.suggest_incoming_reply" -> "Suggest a reply"
    else -> "Tool action"
}

internal fun FollowUpThreadEntry.isMatterResolution(): Boolean =
    kind == "update" && text.isNotBlank() && status == "matter_resolved"

internal fun isLegacyMatterCreationLabel(text: String): Boolean =
    text == "Created Matter" || text == "Created follow-up"

private fun matterActivityStatus(status: String): String = when (status) {
    "completed", "calendar_event_created" -> "Completed"
    "failed" -> "Failed"
    "declined" -> "Declined"
    "expired" -> "Review expired"
    "cancelled" -> "Cancelled"
    "stale_review" -> "The action changed and needs a new review"
    "not_permitted" -> "Permission required"
    "unrequested" -> "The action was not requested"
    "unknown" -> "Outcome unconfirmed"
    else -> ""
}

internal fun FollowUpThreadEntry.matterActivity(approvalOutcome: FollowUpThreadEntry? = null): MatterThreadActivity? =
    when {
        isMatterResolution() -> MatterThreadActivity("Matter resolved", resolved = true)
        text.isBlank() && reason.isBlank() && result.isBlank() && approvalId.isBlank() -> null
        kind == "update" && revision == 1L && (status == "matter_created" || isLegacyMatterCreationLabel(text)) ->
            MatterThreadActivity("Matter created", creation = creation.takeIf { status == "matter_created" })
        kind == "update" && text == "Reopened" -> MatterThreadActivity("Matter reopened")
        kind == "update" && text == "Dismissed" -> MatterThreadActivity("Matter dismissed")
        kind == "update" && text == "Updated Matter" -> MatterThreadActivity("Matter updated")
        kind == "outcome" && status == "review_outside_matter" ->
            MatterThreadActivity("Action not run", reason = text)
        kind == "tool" || kind == "tool_call" -> {
            val tool = text.takeIf { it.matches(matterToolIdentifier) }
            MatterThreadActivity(matterToolTitle(tool.orEmpty()), "Requested", reason, tool)
        }
        kind == "approval" || kind == "outcome" && status == "pending" -> {
            val outcome = approvalOutcome?.takeIf {
                approvalId.isNotBlank() && approvalId == it.approvalId && it.sequence > sequence &&
                    it.kind == "outcome" && matterActivityStatus(it.status).isNotEmpty()
            }
            val action = outcome?.matterActivity()
            MatterThreadActivity(action?.title ?: "Review requested",
                action?.status?.let { "Review requested · $it" } ?: "No decision recorded in this entry",
                tool = action?.tool)
        }
        kind == "outcome" || kind == "tool_result" -> {
            val tool = text.substringBefore(": ", missingDelimiterValue = "").takeIf { it.matches(matterToolIdentifier) }
            val calendarUnconfirmed = status == "unknown" && text.startsWith("Calendar did not confirm ")
            val title = if (status == "calendar_event_created" || calendarUnconfirmed) "Create a calendar event"
                else matterToolTitle(tool.orEmpty())
            val context = if (calendarUnconfirmed) text else reason
            MatterThreadActivity(title, matterActivityStatus(status), context, tool)
        }
        else -> null
    }

@Composable
internal fun MatterThreadActivityRow(
    activity: MatterThreadActivity, timestamp: Long, links: List<FollowUpLink>, onOpen: (FollowUpLink) -> Unit,
) {
    var expanded by rememberSaveable(activity.tool) { mutableStateOf(false) }
    Surface(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 3.dp),
        shape = RoundedCornerShape(12.dp), color = MaterialTheme.colorScheme.surfaceContainerLow,
    ) {
        Column(Modifier.padding(horizontal = 12.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (activity.resolved) Icon(Glyphs.Check, contentDescription = null,
                    modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.tertiary)
                Text(activity.title, Modifier.weight(1f), style = MaterialTheme.typography.titleSmall)
                if (timestamp > 0) FriendlyTime(timestamp, style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (activity.status.isNotBlank()) Text(activity.status, style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (activity.reason.isNotBlank()) Text(activity.reason, style = MaterialTheme.typography.bodySmall,
                maxLines = if (expanded || activity.tool == null) Int.MAX_VALUE else 3)
            activity.creation?.let { original ->
                val fields = listOf("Summary" to original.summary, "Notes" to original.content, "Next action" to original.nextAction)
                for ((label, value) in fields.filter { it.second.isNotBlank() }.distinctBy { it.second }) {
                    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text(value, style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }
            for (source in links) FollowUpSourceRow(source) { onOpen(source) }
            if (activity.tool != null) {
                TextButton(onClick = { expanded = !expanded }) { Text(if (expanded) "Hide tool details" else "Tool details") }
                if (expanded) Text(activity.tool, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}
