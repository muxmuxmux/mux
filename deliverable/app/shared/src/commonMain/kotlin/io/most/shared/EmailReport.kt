package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal data class EmailReportTarget(val itemId: Long, val conversationId: Long, val accountId: String)

internal fun Item.reportTarget(): EmailReportTarget = EmailReportTarget(id, conversationId, accountId)

@Serializable
internal data class EmailReportOptions(
    val mute: Boolean = false,
    val archive: Boolean = false,
    val spam: Boolean = false,
    val unsubscribe: UnsubSender? = null,
    val spamIncludesArchive: Boolean = false,
)

@Serializable
internal data class EmailReportOutcome(
    val action: String,
    val status: String,
    val detail: String = "",
    @SerialName("open_url") val openUrl: String = "",
) {
    val retryable: Boolean get() = status == "failed"
}

@Serializable
private data class EmailReportRun(val results: List<EmailReportOutcome> = emptyList())

internal suspend fun Api.emailReportOptions(target: EmailReportTarget): EmailReportOptions =
    client.request("email.report.options", buildJsonObject {
        put("item_id", target.itemId)
        put("conversation_id", target.conversationId)
        put("account_id", target.accountId)
    })

internal suspend fun Api.applyEmailReport(
    target: EmailReportTarget,
    selected: Set<String>,
    method: String,
): List<EmailReportOutcome> =
    client.request<EmailReportRun>("email.report.apply", buildJsonObject {
        put("item_id", target.itemId)
        put("conversation_id", target.conversationId)
        put("account_id", target.accountId)
        put("actions", JsonArray(selected.map { JsonPrimitive(it) }))
        put("unsubscribe_method", method)
        put("confirmed", true)
    }).results

internal data class EmailReportChoice(val id: String, val title: String, val description: String)

internal data class EmailReportSelection(val actions: Set<String>, val archiveIncluded: Boolean) {
    fun isChecked(action: String): Boolean = action in actions || isIncluded(action)
    fun isIncluded(action: String): Boolean = action == "archive" && archiveIncluded

    fun archiveOutcome(spam: EmailReportOutcome?): EmailReportOutcome? {
        if (!archiveIncluded || spam == null || spam.status == "failed") return null
        return if (spam.status == "done") EmailReportOutcome("archive", "done", "Included in the move to Spam")
        else EmailReportOutcome("archive", "uncertain")
    }
}

internal fun emailReportSelection(
    selected: Set<String>,
    usable: Set<String>,
    spamIncludesArchive: Boolean,
): EmailReportSelection {
    val actions = selected intersect usable
    val archiveIncluded = spamIncludesArchive && "spam" in actions && "archive" in usable
    return EmailReportSelection(if (archiveIncluded) actions - "archive" else actions, archiveIncluded)
}

internal fun emailReportChoices(options: EmailReportOptions): List<EmailReportChoice> = buildList {
    options.unsubscribe?.takeIf { it.offered }?.let {
        add(EmailReportChoice("unsubscribe", "Unsubscribe", unsubscribeConfirmText(it)))
    }
    if (options.mute) add(EmailReportChoice("mute", "Mute this thread in most", "New mail still arrives. This thread stops notifying on this device."))
    if (options.archive) add(EmailReportChoice("archive", "Archive this email", "Removes this email from the account’s Inbox."))
    if (options.spam) add(EmailReportChoice("spam", "Report spam", "Moves this email to Gmail Spam."))
}

@Composable
internal fun EmailReportButton(onClick: () -> Unit) {
    TextButton(onClick = onClick) { Text("Report", style = MaterialTheme.typography.labelMedium) }
}

@Composable
internal fun EmailReportIconButton(onClick: () -> Unit) {
    IconButton(onClick = onClick) {
        Icon(MenuGlyphs.Report, contentDescription = "Report email", modifier = Modifier.size(20.dp),
            tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** Owned by the timeline so outcomes stay visible if a confirmed Spam move removes the row. */
@Composable
internal fun EmailReportDialog(api: Api, target: EmailReportTarget, onDismiss: () -> Unit, onApplied: () -> Unit = {}) {
    var options by remember(target) { mutableStateOf<EmailReportOptions?>(null) }
    var selected by remember(target) { mutableStateOf(emptySet<String>()) }
    var outcomes by remember(target) { mutableStateOf(emptyMap<String, EmailReportOutcome>()) }
    var loadingError by remember(target) { mutableStateOf(false) }
    var busy by remember(target) { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val browser = rememberLinkPlatform()
    LaunchedEffect(api, target) {
        try {
            options = api.emailReportOptions(target)
        } catch (e: Exception) {
            e.rethrowCancellation()
            loadingError = true
        }
    }

    val choices = options?.let(::emailReportChoices).orEmpty()
    val usable = choices.filter { outcomes[it.id]?.retryable != false }.map { it.id }.toSet()
    val selection = emailReportSelection(selected, usable, options?.spamIncludesArchive == true)
    val finished = outcomes.isNotEmpty() && usable.isEmpty()
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text("Report email") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                when {
                    loadingError -> Text("Couldn’t check the available actions.")
                    options == null -> Text("Checking available actions…")
                    choices.isEmpty() -> Text("There are no report actions available for this email.")
                }
                for (choice in choices) {
                    val result = outcomes[choice.id]
                    val included = selection.isIncluded(choice.id)
                    val checked = selection.isChecked(choice.id)
                    val enabled = !busy && choice.id in usable && !included
                    Row(
                        Modifier.fillMaxWidth().toggleable(
                            value = checked,
                            enabled = enabled,
                            role = Role.Checkbox,
                            onValueChange = { on -> selected = if (on) selected + choice.id else selected - choice.id },
                        ).padding(vertical = 8.dp),
                        verticalAlignment = Alignment.Top,
                    ) {
                        Checkbox(checked, onCheckedChange = null, enabled = enabled)
                        Column(Modifier.padding(start = 10.dp)) {
                            Text(choice.title, style = MaterialTheme.typography.bodyMedium)
                            Text(
                                if (included) "Moving to Spam also removes this email from the Inbox." else choice.description,
                                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            if (result != null) {
                                Text(reportOutcomeText(result), style = MaterialTheme.typography.labelMedium,
                                    color = if (result.status == "done") MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.error)
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            if (finished || loadingError || (options != null && choices.isEmpty())) {
                TextButton(onClick = onDismiss) { Text("Done") }
            } else {
                TextButton(
                    enabled = !busy && selection.actions.isNotEmpty(),
                    onClick = {
                        if (!busy && selection.actions.isNotEmpty()) {
                            busy = true
                            scope.launch {
                                try {
                                    val results = api.applyEmailReport(target, selection.actions, options?.unsubscribe?.method.orEmpty())
                                    val resolved = results.associateBy { it.action }.toMutableMap()
                                    for (id in selection.actions) {
                                        val result = resolved[id]
                                        if (result == null) {
                                            resolved[id] = EmailReportOutcome(id, "uncertain")
                                        } else if (result.status == "browser") {
                                            val opened = runCatching {
                                                result.openUrl.isNotBlank() &&
                                                    browser.open(result.openUrl, LinkOpenHow.InAppBrowser, inAppBrowser = true) == null
                                            }.getOrDefault(false)
                                            resolved[id] = if (opened) EmailReportOutcome(id, "done", "Finish on the unsubscribe page")
                                            else EmailReportOutcome(id, "uncertain", "Couldn’t open the unsubscribe page")
                                        }
                                    }
                                    selection.archiveOutcome(resolved["spam"])?.let { resolved[it.action] = it }
                                    outcomes = outcomes + resolved
                                    onApplied()
                                } catch (e: Exception) {
                                    e.rethrowCancellation()
                                    val unresolved = selection.actions.associateWith { EmailReportOutcome(it, "uncertain") }.toMutableMap()
                                    selection.archiveOutcome(unresolved["spam"])?.let { unresolved[it.action] = it }
                                    outcomes = outcomes + unresolved
                                } finally {
                                    selected = emptySet()
                                    busy = false
                                }
                            }
                        }
                    },
                ) { Text(if (busy) "Applying…" else "Apply") }
            }
        },
        dismissButton = {
            if (!finished && !loadingError && (options == null || choices.isNotEmpty())) {
                TextButton(onClick = onDismiss, enabled = !busy) { Text(if (outcomes.isEmpty()) "Cancel" else "Close") }
            }
        },
    )
}

private fun reportOutcomeText(outcome: EmailReportOutcome): String = when (outcome.status) {
    "done" -> outcome.detail.ifBlank { "Applied" }
    "failed" -> outcome.detail.ifBlank { "Couldn’t apply" }
    else -> outcome.detail.ifBlank { "Outcome unconfirmed. Check before trying again." }
}
