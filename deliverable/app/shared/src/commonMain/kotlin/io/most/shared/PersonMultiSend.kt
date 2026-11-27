package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class PersonMultiSendOption(
    val conversationId: Long,
    val network: String,
    val accountId: String,
    val label: String,
    val accountLabel: String = "",
) {
    fun displayName(accounts: List<Account>): String {
        val login = accounts.firstOrNull { it.id == accountId }
        return listOfNotNull(
            label.takeIf { it.isNotBlank() && it != networkLabel(network) },
            accountLabel.ifBlank { login?.remoteName.orEmpty().ifBlank { login?.loginId.orEmpty() } }.ifBlank { null },
        ).distinct().joinToString(" · ").ifBlank { networkLabel(network) }
    }
}

@Serializable
private data class PersonMultiSendOptions(val routes: List<PersonMultiSendOption> = emptyList())

@Serializable
internal data class PersonMultiSendReview(val reviewId: String, val text: String, val routes: List<PersonMultiSendOption>)

@Serializable
data class PersonMultiSend(
    val id: Long,
    val text: String,
    val ts: Long,
    val routes: List<PersonMultiSendRoute> = emptyList(),
) {
    internal fun containsSource(itemId: Long): Boolean = routes.any { itemId in it.sourceItemIds }

    internal fun filtered(networks: List<String>, accountIds: List<String>): PersonMultiSend = copy(routes = routes.filter {
        (networks.isEmpty() || it.network in networks) && (accountIds.isEmpty() || it.accountId in accountIds)
    })
}

@Serializable
data class PersonMultiSendRoute(
    val id: Long,
    val conversationId: Long,
    val network: String,
    val accountId: String,
    val label: String = "",
    val accountLabel: String = "",
    val status: String = "",
    val itemStatus: String = "",
    val error: String = "",
    val attemptedTs: Long = 0,
    val canRetry: Boolean = false,
    val sourceItemIds: List<Long> = emptyList(),
)

internal suspend fun Api.personMultiSendOptions(personId: Long, profileId: String): List<PersonMultiSendOption> =
    client.request<PersonMultiSendOptions>("person.multi_send_routes", buildJsonObject {
        put("person_id", personId)
        put("profile_id", profileId)
    }).routes

internal suspend fun Api.previewPersonMultiSend(
    personId: Long, profileId: String, text: String, routes: List<PersonMultiSendOption>,
): PersonMultiSendReview = client.request("person.multi_send_preview", buildJsonObject {
    put("person_id", personId)
    put("profile_id", profileId)
    put("text", text)
    put("conversation_ids", longs(routes.map { it.conversationId }))
})

internal suspend fun Api.confirmPersonMultiSend(personId: Long, profileId: String, reviewId: String): PersonMultiSend =
    client.request("person.multi_send_confirm", buildJsonObject {
        put("person_id", personId)
        put("profile_id", profileId)
        put("review_id", reviewId)
    })

internal suspend fun Api.retryPersonMultiSend(personId: Long, profileId: String, id: Long, recipientId: Long): PersonMultiSend =
    client.request("person.multi_send_retry", buildJsonObject {
        put("person_id", personId)
        put("profile_id", profileId)
        put("id", id)
        put("recipient_id", recipientId)
    })

@Serializable
internal data class PersonMultiSendLocation(val id: Long, val cursorId: Long, val ts: Long)

internal suspend fun Api.locatePersonMultiSend(
    personId: Long, profileId: String, itemId: Long, networks: List<String>, accountIds: List<String>,
): PersonMultiSendLocation? = client.request("person.multi_send_locate", buildJsonObject {
    put("person_id", personId)
    put("profile_id", profileId)
    put("source_item_id", itemId)
    if (networks.isNotEmpty()) put("networks", strings(networks))
    if (accountIds.isNotEmpty()) put("account_ids", strings(accountIds))
})

internal suspend fun personPageAround(
    ts: Long, cursor: Long, networks: List<String>, accountIds: List<String>,
    fetch: suspend (TimelineQuery) -> List<TimelineEntry>,
): List<TimelineEntry> {
    val scope = TimelineQuery(networks = networks, accountIds = accountIds)
    val page = fetch(scope.copy(beforeTs = ts, beforeId = cursor, limit = 20)).toMutableList()
    var nextTs = ts
    var next = cursor
    do {
        val newer = fetch(scope.copy(afterTs = nextTs, afterId = next, includeAfterId = true, limit = 200))
        page += newer
        val last = newer.lastOrNull() ?: break
        val following = last.personCursor() + 1
        if (last.ts < nextTs || last.ts == nextTs && following <= next) break
        nextTs = last.ts
        next = following
    } while (newer.size == 200)
    return page.distinctBy(::personTimelineKey)
}

internal fun visiblePersonMultiRoutes(
    routes: List<PersonMultiSendOption>, networks: List<String>, accountIds: List<String>,
): List<PersonMultiSendOption> = routes.filter {
    it.conversationId > 0 && it.network.isNotBlank() && (networks.isEmpty() || it.network in networks) &&
        (accountIds.isEmpty() || it.accountId in accountIds)
}.distinctBy { it.conversationId }

internal fun personTimelineKey(entry: TimelineEntry): String = when {
    entry.multiSend != null -> "multi-send:${entry.multiSend.id}"
    entry.item != null -> personRowKey(entry.item.id)
    entry.group != null -> "group:${entry.group.id}"
    entry.broadcast != null -> "broadcast:${entry.broadcast.id}"
    else -> "${entry.type}:${entry.ts}"
}

internal fun TimelineEntry.personCursor(): Long = cursorId.takeIf { it != 0L } ?: item?.id ?: 0L

internal fun TimelineEntry.matchesPersonItem(itemId: Long): Boolean =
    item?.let { it.id == itemId && !it.redacted } == true || multiSend?.containsSource(itemId) == true

internal suspend fun refreshPersonDispatchRow(
    row: TimelineEntry, scope: TimelineQuery, fetch: suspend (TimelineQuery) -> List<TimelineEntry>,
): TimelineEntry? {
    val cursor = row.personCursor()
    if (cursor >= 0 || row.ts <= 0) return row
    val first = fetch(scope.copy(afterTs = row.ts, afterId = cursor, includeAfterId = true, limit = 1)).firstOrNull()
        ?: return null
    if (personTimelineKey(first) == personTimelineKey(row)) return first
    if (first.ts > row.ts || first.ts == row.ts && first.personCursor() > cursor) return null
    return row
}

internal fun personMultiRouteLabel(route: PersonMultiSendRoute): DeliveryLabel = when {
    route.status == "failed" || route.itemStatus == "failed" -> DeliveryLabel.Failed
    route.status == "uncertain" -> DeliveryLabel.Unconfirmed
    route.status == "cancelled" -> DeliveryLabel.Stopped
    route.itemStatus == "retrying" -> DeliveryLabel.Retrying
    route.itemStatus == "read" -> DeliveryLabel.Seen
    route.itemStatus == "delivered" -> DeliveryLabel.Delivered
    route.itemStatus == "sent" -> DeliveryLabel.Sent
    route.status in setOf("sending", "sent", "accepted") -> DeliveryLabel.Sending
    else -> DeliveryLabel.Waiting
}

internal fun personMultiSendSummary(routes: List<PersonMultiSendRoute>): String {
    val labels = routes.map(::personMultiRouteLabel)
    val sent = labels.count { it in listOf(DeliveryLabel.Sent, DeliveryLabel.Delivered, DeliveryLabel.Seen) }
    val failed = labels.count { it == DeliveryLabel.Failed }
    val pending = labels.any { it == DeliveryLabel.Sending || it == DeliveryLabel.Waiting || it == DeliveryLabel.Retrying }
    val unconfirmed = labels.count { it == DeliveryLabel.Unconfirmed }
    return buildString {
        if (pending) append("Sending · ")
        append("$sent of ${routes.size} sent")
        if (failed > 0) append(" · $failed failed")
        if (unconfirmed > 0) append(" · $unconfirmed unconfirmed")
    }
}

@Composable
internal fun PersonMultiRoutePicker(
    api: Api, personId: Long, profileId: String, networks: List<String>, accountIds: List<String>,
    current: List<PersonMultiSendOption>, onClose: () -> Unit, onPick: (List<PersonMultiSendOption>) -> Unit,
) {
    var routes by remember { mutableStateOf<List<PersonMultiSendOption>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var selection by remember { mutableStateOf(current.associate { it.network to it.conversationId }) }
    var chooseAccount by remember { mutableStateOf<String?>(null) }
    val accounts = LocalAccounts.current
    LaunchedEffect(api, personId, profileId, networks, accountIds) {
        try {
            val offered = visiblePersonMultiRoutes(api.personMultiSendOptions(personId, profileId), networks, accountIds)
            routes = offered
            selection = selection.filter { (network, id) -> offered.any { it.network == network && it.conversationId == id } }
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = e.message ?: "Couldn’t load chat routes."
        }
    }
    val byNetwork = routes.orEmpty().groupBy { it.network }
    val picked = routes.orEmpty().filter { selection[it.network] == it.conversationId }
    AlertDialog(
        onDismissRequest = onClose,
        title = { Text("Select multiple networks") },
        text = {
            Column(Modifier.heightIn(max = 360.dp).verticalScroll(rememberScrollState())) {
                Text(error ?: when {
                    routes == null -> "Checking existing chats…"
                    byNetwork.size < 2 -> "This view has fewer than two eligible networks."
                    else -> "Choose one existing chat on each selected network."
                })
                for ((network, choices) in byNetwork) {
                    val selected = choices.firstOrNull { it.conversationId == selection[network] }
                    Row(
                        Modifier.fillMaxWidth().toggleable(selected != null, role = Role.Checkbox, onValueChange = { checked ->
                            if (!checked) selection = selection - network
                            else if (choices.size == 1) selection = selection + (network to choices.single().conversationId)
                            else chooseAccount = network
                        }).padding(vertical = 10.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Checkbox(selected != null, onCheckedChange = null)
                        NetworkIcon(network, 18)
                        Column(Modifier.weight(1f)) {
                            Text(networkLabel(network))
                            if (selected != null) Text(selected.displayName(accounts), style = MaterialTheme.typography.bodySmall)
                        }
                    }
                    if (selected != null && choices.size > 1) {
                        TextButton(onClick = { chooseAccount = network }) { Text("Change chat") }
                    }
                    if (chooseAccount == network) {
                        for (choice in choices) {
                            val chosen = choice == selected
                            Row(
                                Modifier.fillMaxWidth().selectable(chosen, role = Role.RadioButton, onClick = {
                                    selection = selection + (network to choice.conversationId)
                                    chooseAccount = null
                                }).padding(start = 24.dp, top = 10.dp, bottom = 10.dp),
                                horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
                            ) {
                                RadioButton(chosen, onClick = null)
                                Text(choice.displayName(accounts))
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(enabled = picked.size >= 2, onClick = { onPick(picked) }) { Text("Use selected") } },
        dismissButton = { TextButton(onClick = onClose) { Text("Cancel") } },
    )
}

@Composable
internal fun PersonMultiSendComposer(
    draft: String, onDraft: (String) -> Unit, routes: List<PersonMultiSendOption>, busy: Boolean,
    onRoutes: () -> Unit, onCancel: () -> Unit, onPreview: () -> Unit,
) {
    Surface(color = MaterialTheme.colorScheme.background) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 6.dp, vertical = 3.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("${routes.size} networks", style = MaterialTheme.typography.labelMedium, modifier = Modifier.weight(1f))
                TextButton(enabled = !busy, onClick = onRoutes) { Text("Edit routes") }
                CloseIconButton(onCancel, description = "Use one network")
            }
            Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                RoundedField(draft, onDraft, "Message", Modifier.weight(1f))
                Button(enabled = draft.isNotBlank() && !busy, onClick = onPreview) { Text(if (busy) "Checking…" else "Preview") }
            }
        }
    }
}

@Composable
internal fun PersonMultiSendReviewDialog(
    review: PersonMultiSendReview, sending: Boolean, error: String?, onBack: () -> Unit, onSend: () -> Unit,
) {
    val accounts = LocalAccounts.current
    AlertDialog(
        onDismissRequest = { if (!sending) onBack() },
        title = { Text("Review message") },
        text = {
            Column(Modifier.heightIn(max = 400.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(review.text)
                HorizontalDivider()
                for (route in review.routes) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        NetworkIcon(route.network, 18)
                        Column {
                            Text(networkLabel(route.network), fontWeight = FontWeight.Medium)
                            Text(route.displayName(accounts), style = MaterialTheme.typography.bodySmall)
                        }
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = { TextButton(enabled = !sending && error == null, onClick = onSend) { Text(if (sending) "Sending…" else "Send") } },
        dismissButton = { TextButton(enabled = !sending, onClick = onBack) { Text("Back") } },
    )
}

@OptIn(ExperimentalFoundationApi::class, ExperimentalLayoutApi::class)
@Composable
internal fun PersonMultiSendBubble(
    dispatch: PersonMultiSend, reveal: TimeReveal, onOpenSource: (Long, String) -> Unit,
    onRetry: (PersonMultiSendRoute) -> Unit,
) {
    var expanded by rememberSaveable(dispatch.id) { mutableStateOf(false) }
    var menu by remember(dispatch.id) { mutableStateOf(false) }
    val clipboard = LocalClipboardManager.current
    val accounts = LocalAccounts.current
    RevealRow(reveal, dispatch.ts, null, null) {
        Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.End) {
            Box {
                Text(
                    dispatch.text,
                    modifier = Modifier.fillMaxWidth(0.92f).clip(RoundedCornerShape(16.dp))
                        .background(MaterialTheme.colorScheme.primaryContainer)
                        .combinedClickable(onClick = {}, onLongClickLabel = "Message actions", onLongClick = { menu = true })
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                )
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(text = { Text("Copy") }, onClick = {
                        clipboard.setText(AnnotatedString(dispatch.text))
                        menu = false
                    })
                    DropdownMenuItem(text = { Text(if (expanded) "Hide details" else "Details") }, onClick = {
                        expanded = !expanded
                        menu = false
                    })
                }
            }
            Column(Modifier.fillMaxWidth(0.92f).padding(horizontal = 8.dp), horizontalAlignment = Alignment.End) {
                FlowRow(
                    Modifier.padding(top = 2.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End),
                ) {
                    for (route in dispatch.routes) {
                        MessageSourceIcon(route.network, route.accountLabel.ifBlank { accountLabel(accounts, route.accountId) }) {
                            onOpenSource(route.conversationId, route.label)
                        }
                    }
                    Text(personMultiSendSummary(dispatch.routes), style = MaterialTheme.typography.labelSmall,
                        color = if (dispatch.routes.any { personMultiRouteLabel(it) == DeliveryLabel.Failed }) MaterialTheme.colorScheme.error
                        else MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.align(Alignment.CenterVertically))
                    Text(if (expanded) "Hide details" else "Details", style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.clickable(role = Role.Button) { expanded = !expanded }.padding(vertical = 4.dp))
                }
                if (expanded) {
                    for (route in dispatch.routes) {
                        HorizontalDivider()
                        Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f)) {
                                Text(networkLabel(route.network), fontWeight = FontWeight.Medium)
                                val chat = listOf(route.label, route.accountLabel).filter { it.isNotBlank() }.distinct().joinToString(" · ")
                                if (chat.isNotBlank()) Text(chat, style = MaterialTheme.typography.bodySmall)
                                val status = personMultiRouteLabel(route)
                                Text(status.text, style = MaterialTheme.typography.labelSmall, color = status.tone.color())
                                route.error.takeIf { it.isNotBlank() }?.let {
                                    Text(it, style = MaterialTheme.typography.bodySmall, color = status.tone.color())
                                }
                            }
                            if (route.canRetry) TextButton(onClick = { onRetry(route) }) { Text("Retry") }
                        }
                    }
                }
            }
        }
    }
}
