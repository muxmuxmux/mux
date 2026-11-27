package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

internal data class CalendarNoticeRecipient(val key: String, val conversationId: Long, val network: String, val accountId: String)

internal data class CalendarNoticeAudience(
    val groupId: Long, val roomId: Long, val recipients: List<CalendarNoticeRecipient>,
)

internal fun calendarNoticeAudience(groups: List<CalendarGroupAudience>): CalendarNoticeAudience? {
    val group = groups.singleOrNull { it.seats.any { seat -> seat.included && seat.directConversationId > 0 } }
        ?: return null
    val chosen = group.seats.filter { it.included && it.directConversationId > 0 }
    if (group.groupId <= 0 || group.room.id <= 0 || chosen.any { it.directRoute == null || it.member.personId <= 0 } ||
        chosen.distinctBy { it.member.personId }.size != chosen.size ||
        chosen.distinctBy { it.directConversationId }.size != chosen.size) return null
    return CalendarNoticeAudience(group.groupId, group.room.id, chosen.map { seat ->
        val route = requireNotNull(seat.directRoute)
        CalendarNoticeRecipient(seat.member.key, route.id, route.network, route.accountId)
    })
}

internal fun calendarNoticeEmailOverlap(groups: List<CalendarGroupAudience>, guests: List<CalendarGuest>): Boolean {
    val emails = guests.mapTo(mutableSetOf()) { it.email.lowercase() }
    return groups.any { group -> group.seats.any { it.included && it.directRoute != null &&
        it.member.emails.any { email -> email.lowercase() in emails } } }
}

internal data class CalendarNoticeAfterSave(val proof: CalendarSavedNoticeProof?, val audience: CalendarNoticeAudience)

@Serializable
internal data class CalendarNoticePreviewRoute(
    val key: String, val conversationId: Long, val name: String, val network: String, val accountId: String, val label: String,
)

@Serializable
internal data class CalendarNoticePreview(
    val reviewId: String = "", val dispatchId: Long = 0L, val text: String = "",
    val recipients: List<CalendarNoticePreviewRoute> = emptyList(),
) {
    fun matches(audience: CalendarNoticeAudience): Boolean {
        val returned = recipients.map { CalendarNoticeRecipient(it.key, it.conversationId, it.network, it.accountId) }
        return reviewId.isNotBlank() && text.isNotBlank() && returned.size == audience.recipients.size &&
            returned.toSet() == audience.recipients.toSet()
    }
}

private suspend fun Api.previewCalendarNotice(proof: CalendarSavedNoticeProof, audience: CalendarNoticeAudience): CalendarNoticePreview =
    client.request("calendar.direct_notice_preview", buildJsonObject {
        put("profile_id", proof.request.profileId)
        put("calendar_account_id", proof.calendarAccountId)
        put("calendar_id", proof.calendarId)
        put("event_id", proof.eventId)
        put("uid", proof.uid)
        put("occurrence_start", proof.start)
        put("group_id", audience.groupId)
        put("conversation_id", audience.roomId)
        putJsonArray("recipients") {
            for (recipient in audience.recipients) add(buildJsonObject {
                put("key", recipient.key)
                put("conversation_id", recipient.conversationId)
            })
        }
    })

private suspend fun Api.confirmCalendarNotice(profileId: String, reviewId: String): Broadcast =
    client.request("calendar.direct_notice_confirm", buildJsonObject {
        put("profile_id", profileId)
        put("review_id", reviewId)
    })

private suspend fun Api.getCalendarNotice(profileId: String, dispatchId: Long): Broadcast =
    client.request("calendar.direct_notice_get", buildJsonObject {
        put("profile_id", profileId)
        put("dispatch_id", dispatchId)
    })

private suspend fun Api.retryCalendarNotice(profileId: String, dispatchId: Long, recipientId: Long): Broadcast =
    client.request("calendar.direct_notice_retry", buildJsonObject {
        put("profile_id", profileId)
        put("dispatch_id", dispatchId)
        put("recipient_ids", longs(listOf(recipientId)))
    })

internal data class CalendarNoticeStatus(val text: String, val sent: Boolean = false, val canRetry: Boolean = false)

internal fun calendarNoticeStatus(recipient: BroadcastRecipient): CalendarNoticeStatus = when {
    recipient.status == "uncertain" || recipient.itemStatus == "uncertain" -> CalendarNoticeStatus("Delivery unconfirmed")
    recipient.itemStatus == "read" -> CalendarNoticeStatus("Read", sent = true)
    recipient.itemStatus == "delivered" -> CalendarNoticeStatus("Delivered", sent = true)
    recipient.itemStatus == "sent" -> CalendarNoticeStatus("Sent", sent = true)
    recipient.itemStatus == "failed" || recipient.status == "failed" -> CalendarNoticeStatus("Failed",
        canRetry = recipient.itemStatus == "failed" || recipient.itemNativeId.isBlank())
    recipient.status == "cancelled" -> CalendarNoticeStatus("Cancelled")
    recipient.status == "queued" -> CalendarNoticeStatus("Waiting")
    else -> CalendarNoticeStatus("Sending")
}

@Composable
internal fun CalendarDirectNoticeDialog(api: Api, flow: CalendarNoticeAfterSave, onDismiss: () -> Unit) {
    val proof = flow.proof
    if (proof == null) {
        AlertDialog(onDismissRequest = onDismiss, title = { Text("Event saved") },
            text = { Text("The saved event could not be verified for direct notices.") },
            confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } })
        return
    }
    val profileId = proof.request.profileId
    val profile = LocalProfiles.current
    val profileActive = profile?.loaded == true && profile.activeProfile.id == profileId
    val activeNow by rememberUpdatedState(profileActive)
    val accounts = LocalAccounts.current
    val scope = rememberCoroutineScope()
    var refresh by remember(flow) { mutableIntStateOf(0) }
    var preview by remember(flow) { mutableStateOf<CalendarNoticePreview?>(null) }
    var status by remember(flow) { mutableStateOf<Broadcast?>(null) }
    var busy by remember(flow) { mutableStateOf(true) }
    var error by remember(flow) { mutableStateOf<String?>(null) }
    var checkStatus by remember(flow) { mutableStateOf(false) }

    suspend fun nativeMatches(): Boolean = CalendarHook.verifyNoticeProof?.invoke(proof) == true

    LaunchedEffect(flow, refresh, profileActive) {
        preview = null
        error = null
        busy = true
        try {
            if (!profileActive) {
                error = "Return to the profile that saved this event."
            } else if (!nativeMatches()) {
                error = "The saved event changed or is unavailable. Review is paused."
            } else {
                val next = api.previewCalendarNotice(proof, flow.audience)
                if (next.dispatchId > 0) status = api.getCalendarNotice(profileId, next.dispatchId)
                else if (next.matches(flow.audience)) preview = next
                else error = "The selected chats changed. Direct notices are paused."
                checkStatus = false
            }
        } catch (e: Exception) {
            e.rethrowCancellation()
            error = if (checkStatus) "The sending status could not be checked." else "The direct notice review could not be loaded."
        } finally {
            busy = false
        }
    }

    val dispatchId = status?.id ?: 0L
    LaunchedEffect(api, profileId, profileActive, dispatchId) {
        if (!profileActive || dispatchId <= 0) return@LaunchedEffect
        coroutineScope {
            val updates = Channel<Unit>(Channel.CONFLATED)
            launch(start = CoroutineStart.UNDISPATCHED) {
                api.client.events.filter { it.type() == "broadcasts.changed" || it.type() == "item.changed" }
                    .collect { updates.trySend(Unit) }
            }
            updates.trySend(Unit)
            for (update in updates) {
                try {
                    status = api.getCalendarNotice(profileId, dispatchId)
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = "Could not refresh notice status."
                }
            }
        }
    }

    fun send(review: CalendarNoticePreview) {
        if (busy || !profileActive || checkStatus) return
        busy = true
        error = null
        scope.launch {
            try {
                if (nativeMatches() && activeNow) status = api.confirmCalendarNotice(profileId, review.reviewId)
                else {
                    preview = null
                    error = "The saved event changed or is unavailable. Review is paused."
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                checkStatus = true
                error = "MOST could not confirm whether notices were queued. Check status."
            } finally {
                busy = false
            }
        }
    }

    fun retry(recipient: BroadcastRecipient) {
        if (busy || !profileActive || dispatchId <= 0 || !calendarNoticeStatus(recipient).canRetry) return
        busy = true
        error = null
        scope.launch {
            try {
                if (nativeMatches() && activeNow) status = api.retryCalendarNotice(profileId, dispatchId, recipient.id)
                else error = "The saved event changed or is unavailable. Retry is paused."
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = "Could not retry this notice. Check its status."
            } finally {
                busy = false
            }
        }
    }

    val review = preview.takeIf { profileActive }
    val sent = status.takeIf { profileActive }
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(if (sent != null) "Direct notices" else "Review direct notices") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (busy) LinearProgressIndicator(Modifier.fillMaxWidth())
                if (error != null) Text(error.orEmpty(), color = MaterialTheme.colorScheme.error)
                if (sent != null) {
                    val confirmed = sent.recipients.count { calendarNoticeStatus(it).sent }
                    Text("$confirmed of ${sent.total} sent", style = MaterialTheme.typography.labelLarge)
                    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 320.dp)) {
                        items(sent.recipients, key = { it.id }) { recipient ->
                            val delivery = calendarNoticeStatus(recipient)
                            Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                Column(Modifier.weight(1f)) {
                                    Text(recipient.name.ifBlank { "Recipient" })
                                    Text("${networkLabel(recipient.network)} · ${delivery.text}", style = MaterialTheme.typography.bodySmall)
                                }
                                if (delivery.canRetry) TextButton(enabled = !busy, onClick = { retry(recipient) }) { Text("Retry") }
                            }
                        }
                    }
                } else if (review != null) {
                    Text(review.text)
                    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 300.dp)) {
                        items(review.recipients, key = { it.key }) { recipient ->
                            Column(Modifier.fillMaxWidth().padding(vertical = 5.dp)) {
                                Text(recipient.name.ifBlank { "Recipient" })
                                val network = networkWithAccount(accounts, recipient.network, recipient.accountId)
                                Text(listOf(network, recipient.label).distinct().filter { it.isNotBlank() }.joinToString(" · "),
                                    style = MaterialTheme.typography.bodySmall)
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            when {
                sent != null || !profileActive -> TextButton(enabled = !busy, onClick = onDismiss) { Text("Done") }
                checkStatus -> TextButton(enabled = !busy, onClick = { refresh++ }) { Text("Check status") }
                review != null -> Button(enabled = !busy, onClick = { send(review) }) { Text("Send notices") }
                else -> TextButton(enabled = !busy, onClick = { refresh++ }) { Text("Review again") }
            }
        },
        dismissButton = if (sent == null && profileActive) ({
            TextButton(enabled = !busy, onClick = onDismiss) { Text("Close") }
        }) else null,
    )
}
