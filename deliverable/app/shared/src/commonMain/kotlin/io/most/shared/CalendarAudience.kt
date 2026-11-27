package io.most.shared

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class CalendarAudienceSelection(
    val personIds: Set<Long> = emptySet(),
    val groupIds: Set<Long> = emptySet(),
    val manualEmails: List<String> = emptyList(),
) {
    val isEmpty get() = personIds.isEmpty() && groupIds.isEmpty() && manualEmails.isEmpty()
}

@Serializable
internal data class CalendarAudienceChoice(
    val selection: CalendarAudienceSelection = CalendarAudienceSelection(),
    val excluded: Map<String, Long> = emptyMap(),
    val manualPeople: Map<String, CalendarManualGuest> = emptyMap(),
) {
    fun selecting(next: CalendarAudienceSelection): CalendarAudienceChoice {
        val readded = next.personIds - selection.personIds
        return copy(selection = next, excluded = excluded.filterValues { it !in readded },
            manualPeople = manualPeople.filterKeys { address -> next.manualEmails.any { it.equals(address, ignoreCase = true) } })
    }

    fun excluding(row: CalendarAudienceRow): CalendarAudienceChoice = copy(
        selection = selection.copy(personIds = selection.personIds - row.personId,
            manualEmails = selection.manualEmails.filterNot { it.equals(row.address, ignoreCase = true) }),
        excluded = if (row.key.isBlank()) excluded else excluded + (row.key to row.personId),
        manualPeople = manualPeople - row.address.lowercase(),
    )

    fun usingManualEmail(row: CalendarAudienceRow, address: String): CalendarAudienceChoice {
        val next = excluding(row)
        return next.copy(selection = next.selection.copy(
            manualEmails = (next.selection.manualEmails + address).distinctBy(String::lowercase),
        ), manualPeople = next.manualPeople + (address.lowercase() to CalendarManualGuest(row.name, row.avatar)))
    }

    fun removingEmail(address: String): CalendarAudienceChoice = copy(
        selection = selection.copy(manualEmails = selection.manualEmails.filterNot { it.equals(address, ignoreCase = true) }),
        manualPeople = manualPeople - address.lowercase(),
    )
}

@Serializable
internal data class CalendarManualGuest(val name: String, val avatar: String = "")

@Serializable
internal data class CalendarAudienceRoute(
    val conversationId: Long,
    val network: String,
    val accountId: String,
    val label: String = "",
)

@Serializable
internal data class CalendarAudienceRow(
    val key: String,
    val personId: Long = 0L,
    val name: String = "",
    val avatar: String = "",
    val address: String = "",
    val route: CalendarAudienceRoute? = null,
    val reason: String = "",
    val text: String = "",
) {
    val email get() = calendarGuestEmail(address)
    val chat get() = route?.takeIf { email == null && it.conversationId > 0 && it.network.isNotBlank() && it.accountId.isNotBlank() }
    val unresolved get() = email == null && chat == null
}

@Serializable
internal data class CalendarAudienceResult(
    val snapshotId: String = "",
    val rows: List<CalendarAudienceRow> = emptyList(),
    val attendeeEmails: List<String> = emptyList(),
    val hiddenCount: Int = 0,
    val incomplete: Boolean = false,
    val text: String = "",
) {
    val hasChat get() = rows.any { it.chat != null }
    val noticeText get() = (listOf(text) + rows.filter { it.chat != null }.map { it.text })
        .filter { it.isNotBlank() }.distinct().singleOrNull()

    fun matchesReview(review: CalendarAudienceResult): Boolean =
        snapshotId == review.snapshotId && matchesDestinations(review) && noticeText == review.noticeText

    fun matchesDestinations(other: CalendarAudienceResult): Boolean =
        attendeeEmails.map(String::lowercase).toSet() == other.attendeeEmails.map(String::lowercase).toSet() &&
            hiddenCount == other.hiddenCount && incomplete == other.incomplete &&
            rows.map { it.key to (it.email?.lowercase() to it.chat) }.toSet() ==
            other.rows.map { it.key to (it.email?.lowercase() to it.chat) }.toSet()

    fun guests(existing: List<CalendarGuest>): List<CalendarGuest> = attendeeEmails.map { email ->
        val label = existing.firstOrNull { it.email.equals(email, ignoreCase = true) }?.name
            ?: rows.firstOrNull { it.email.equals(email, ignoreCase = true) }?.name.orEmpty()
        CalendarGuest(email, label)
    }
}

internal data class CalendarAudienceRequest(
    val profileId: String, val calendar: WorkspaceCalendar, val choice: CalendarAudienceChoice,
    val existing: List<CalendarGuest>, val canInvite: Boolean, val edit: Boolean,
)

internal data class CalendarAudienceTime(val title: String, val start: Long, val end: Long, val allDay: Boolean, val tz: String)
internal data class CalendarAudienceDisplay(
    val request: CalendarAudienceRequest, val time: CalendarAudienceTime?, val result: CalendarAudienceResult?, val error: Boolean = false,
)

internal suspend fun Api.reviewCalendarAudience(
    request: CalendarAudienceRequest, time: CalendarAudienceTime? = null, resolveOnly: Boolean = time == null,
): CalendarAudienceResult = client.request("calendar.audience_review", buildJsonObject {
    put("profile_id", request.profileId)
    put("calendar_account_id", request.calendar.accountId)
    put("calendar_id", request.calendar.id)
    put("person_ids", longs(request.choice.selection.personIds.sorted()))
    put("group_ids", longs(request.choice.selection.groupIds.sorted()))
    val manual = if (request.canInvite) (request.existing.map { it.email } + request.choice.selection.manualEmails)
        .distinctBy(String::lowercase) else emptyList()
    put("manual_emails", JsonArray(manual.map(::JsonPrimitive)))
    put("excluded_keys", JsonArray(request.choice.excluded.keys.map(::JsonPrimitive)))
    put("can_invite", request.canInvite)
    put("edit", request.edit)
    if (resolveOnly) put("resolve_only", true)
    if (time != null) {
        put("title", time.title)
        put("start", time.start)
        put("end", time.end)
        put("all_day", time.allDay)
        put("tz", time.tz)
    }
})

internal suspend fun Api.validateCalendarAudience(profileId: String, snapshotId: String): CalendarAudienceResult =
    client.request("calendar.audience_validate", buildJsonObject {
        put("profile_id", profileId)
        put("snapshot_id", snapshotId)
    })

internal suspend fun Api.confirmCalendarAudience(profileId: String, snapshotId: String): Broadcast? =
    client.request("calendar.audience_confirm", buildJsonObject {
        put("profile_id", profileId)
        put("review_id", snapshotId)
    })

internal data class CalendarAudienceDeliveryReceipt(val verified: Boolean, val dispatch: Broadcast? = null)

internal suspend fun finishCalendarAudienceSave(
    profileId: String, review: CalendarAudienceResult, saved: CalendarSaveResult,
    verify: suspend (CalendarSavedNoticeProof) -> Boolean,
    confirm: suspend (String, String) -> Broadcast?,
): CalendarAudienceDeliveryReceipt {
    val proof = saved.noticeProof
    if (proof == null || !review.hasChat || review.snapshotId.isBlank() ||
        proof.eventId != saved.eventId || proof.request.profileId != profileId ||
        proof.request.operationId != review.snapshotId ||
        proof.verifiedAttendees?.map(String::lowercase)?.toSet() != review.attendeeEmails.map(String::lowercase).toSet() ||
        !verify(proof)) return CalendarAudienceDeliveryReceipt(false)
    return CalendarAudienceDeliveryReceipt(true, confirm(profileId, review.snapshotId))
}

internal fun calendarIncompleteAudience(result: CalendarAudienceResult?): String = when (val count = result?.hiddenCount ?: 0) {
    0 -> "Some group membership could not be verified."
    1 -> "1 group member could not be included."
    else -> "$count group members could not be included."
}

@Composable
internal fun CalendarPeoplePicker(
    api: Api, profileId: String, existing: CalendarAudienceSelection, canInvite: Boolean, organizer: String,
    onBack: () -> Unit, onAdd: (CalendarAudienceSelection) -> Unit,
) {
    var query by rememberSaveable { mutableStateOf("") }
    var selection by rememberSaveable(stateSaver = jsonSaver(CalendarAudienceSelection.serializer())) { mutableStateOf(existing) }
    val term = query.trim()
    var peopleError by remember(term) { mutableStateOf(false) }
    var groupsError by remember(profileId) { mutableStateOf(false) }
    val people by produceState<List<PersonSummary>?>(null, api, term, profileId) {
        value = null
        if (term.isNotEmpty()) delay(190)
        value = try {
            api.searchPeople(term, limit = 80, contacts = true, profileId = profileId, forMerge = true, newChat = true)
        } catch (e: Exception) {
            e.rethrowCancellation()
            peopleError = true
            emptyList()
        }
    }
    val groupThreads by produceState<List<Thread>?>(null, api, profileId) {
        value = try {
            api.threads(HubFilter(kinds = listOf("group"), profileId = profileId))
                .filter { it.groupId != 0L || it.conversationKind == "group" }
        } catch (e: Exception) {
            e.rethrowCancellation()
            groupsError = true
            emptyList()
        }
    }
    val groups = groupThreads.orEmpty().filter { it.title.contains(term, ignoreCase = true) }
    val typed = if (canInvite) calendarGuestEmail(term)?.takeUnless { it.equals(organizer, ignoreCase = true) } else null
    val count = selection.personIds.size + selection.groupIds.size + selection.manualEmails.size
    PlatformBackHandler(enabled = LocalScreenActive.current, onBack = onBack)
    NewChatFrame(title = "Add people", onBack = onBack, action = "Add", actionEnabled = selection != existing,
        onAction = { onAdd(selection) }) {
        OutlinedTextField(query, { query = it }, placeholder = { Text(if (canInvite) "Search people, groups, or email" else "Search people or groups") },
            singleLine = true, modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp))
        if (count > 0) PickerReason("$count selected")
        LazyColumn(Modifier.fillMaxSize().padding(bottom = 72.dp)) {
            if (typed != null) item("typed") {
                val checked = selection.manualEmails.any { it.equals(typed, ignoreCase = true) }
                ChatPickRow(api, typed, "", emptyList(), checked, {
                    selection = selection.copy(manualEmails = if (checked) selection.manualEmails.filterNot { it.equals(typed, ignoreCase = true) }
                        else selection.manualEmails + typed)
                }, description = "Email address")
            }
            items(people.orEmpty(), key = { "person/${it.id}" }) { person ->
                val checked = person.id in selection.personIds
                NewGroupContactRow(person, api, checked) {
                    selection = selection.copy(personIds = if (checked) selection.personIds - person.id else selection.personIds + person.id)
                }
            }
            items(groups, key = { "group/${it.id}" }) { group ->
                val id = group.groupId.takeIf { it > 0 } ?: group.conversationId
                val checked = id in selection.groupIds
                ChatPickRow(api, group.title.ifBlank { "Unnamed group" }, group.avatar, group.networks, checked, {
                    selection = selection.copy(groupIds = if (checked) selection.groupIds - id else selection.groupIds + id)
                }, description = "Group")
            }
            if (people == null || groupThreads == null) item { LinearProgressIndicator(Modifier.fillMaxWidth()) }
            if (peopleError || groupsError) item { PickerReason("Some local contacts or groups could not be loaded.", error = true) }
            if (people?.isEmpty() == true && groups.isEmpty() && typed == null && !peopleError && !groupsError) {
                item { PickerReason("No matching people or groups") }
            }
        }
    }
}

@Composable
internal fun CalendarAudienceLine(api: Api, row: CalendarAudienceRow, onRemove: (() -> Unit)?, onEmail: (() -> Unit)?) {
    val accounts = LocalAccounts.current
    val name = row.name.ifBlank { row.email ?: "Guest" }
    val detail = row.email?.let { "Calendar · $it" } ?: row.chat?.let {
        listOf(networkWithAccount(accounts, it.network, it.accountId), it.label).filter { text -> text.isNotBlank() }
            .distinct().joinToString(" · ")
    }
        ?: row.reason.ifBlank { "No eligible email or chat" }
    Row(Modifier.fillMaxWidth().padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)) {
        Avatar(name, "", row.avatar, api, size = 36)
        Column(Modifier.weight(1f)) {
            Text(name, style = MaterialTheme.typography.bodyMedium)
            Text(detail, style = MaterialTheme.typography.bodySmall,
                color = if (row.unresolved) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (onEmail != null) TextButton(onClick = onEmail) { Text("Email") }
        if (onRemove != null) IconButton(onClick = onRemove) {
            Icon(Glyphs.Close, contentDescription = "Remove $name", modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
internal fun CalendarAudienceEmail(row: CalendarAudienceRow, organizer: String, onAddress: (String) -> Unit, onDismiss: () -> Unit) {
    var typed by rememberSaveable(row.key) { mutableStateOf(row.email.orEmpty()) }
    val address = calendarGuestEmail(typed)?.takeUnless { it.equals(organizer, ignoreCase = true) }
    AlertDialog(onDismissRequest = onDismiss, title = { Text(row.name.ifBlank { "Guest email" }) },
        text = { OutlinedTextField(typed, { typed = it }, label = { Text("Email address") }, singleLine = true) },
        confirmButton = { TextButton(enabled = address != null, onClick = { address?.let(onAddress) }) { Text("Use email") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } })
}
