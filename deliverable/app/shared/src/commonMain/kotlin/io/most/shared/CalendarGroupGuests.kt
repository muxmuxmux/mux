package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class CalendarRosterRoom(
    val conversationId: Long, val label: String = "", val network: String = "", val accountId: String = "",
) {
    val id get() = conversationId
    val title get() = label
}

@Serializable
internal data class CalendarRosterMember(
    val key: String, val name: String = "", val emails: List<String> = emptyList(),
    val personId: Long = 0L, val reason: String = "", val routes: List<CalendarRosterRoom> = emptyList(),
)

@Serializable
internal data class CalendarLocalRoster(
    val rooms: List<CalendarRosterRoom> = emptyList(),
    val conversationId: Long = 0L,
    val members: List<CalendarRosterMember> = emptyList(),
    val unresolvedCount: Int = 0,
    val incomplete: Boolean = false,
) {
    val room get() = rooms.firstOrNull { it.id == conversationId }
}

internal suspend fun Api.calendarLocalRoster(groupId: Long, profileId: String, conversationId: Long): CalendarLocalRoster =
    client.request("calendar.group_invite_candidates", buildJsonObject {
        put("group_id", groupId)
        put("profile_id", profileId)
        if (conversationId > 0) put("conversation_id", conversationId)
    })

@Serializable
internal data class CalendarGroupSeat(
    val member: CalendarRosterMember,
    val email: String = "",
    val included: Boolean = true,
    val directConversationId: Long = 0L,
) {
    val directRoute get() = member.routes.firstOrNull { it.id > 0 && it.id == directConversationId }
}

@Serializable
internal data class CalendarGroupAudience(
    val room: CalendarRosterRoom,
    val seats: List<CalendarGroupSeat>,
    val unavailable: Int = 0,
    val incomplete: Boolean = false,
    val groupId: Long = 0L,
)

internal fun CalendarLocalRoster.toAudience(organizer: String, groupId: Long = 0L, allowEmail: Boolean = true): CalendarGroupAudience? {
    val source = room ?: return null
    val contacts = members.distinctBy { it.key }.filter { it.personId > 0 }
    val seats = contacts.map { member ->
        val emails = member.emails.mapNotNull(::calendarGuestEmail).distinctBy { it.lowercase() }
        CalendarGroupSeat(member.copy(emails = emails), email = emails.singleOrNull().orEmpty().takeIf { allowEmail }.orEmpty(),
            included = emails.singleOrNull()?.equals(organizer, ignoreCase = true) != true)
    }
    val unavailable = (unresolvedCount - contacts.count { it.reason.isNotBlank() }).coerceAtLeast(0)
    return CalendarGroupAudience(source, seats, unavailable, incomplete, groupId)
}

internal fun calendarGuestListWithGroups(guests: List<CalendarGuest>, groups: List<CalendarGroupAudience>): List<CalendarGuest> =
    (guests + groups.flatMap { group ->
        group.seats.filter { it.included && it.directConversationId == 0L }.mapNotNull { seat ->
            calendarGuestEmail(seat.email)?.let { CalendarGuest(it, seat.member.name) }
        }
    }).distinctBy { it.email.lowercase() }

internal fun CalendarGroupSeat.needsDestination(organizer: String): Boolean =
    included && if (directConversationId > 0) directRoute == null
    else calendarGuestEmail(email) == null || email.equals(organizer, ignoreCase = true)

@Composable
internal fun CalendarGroupPicker(
    api: Api, profileId: String, organizer: String, existing: Set<Long>, allowEmail: Boolean,
    onAdd: (CalendarGroupAudience) -> Unit, onDismiss: () -> Unit,
) {
    var query by rememberSaveable { mutableStateOf("") }
    val accounts = LocalAccounts.current
    var group by remember(profileId) { mutableStateOf<Thread?>(null) }
    var roomId by rememberSaveable { mutableLongStateOf(0L) }
    var groupsFailed by remember(profileId) { mutableStateOf(false) }
    var rosterFailed by remember(profileId, group, roomId) { mutableStateOf(false) }
    val groups by produceState<List<Thread>?>(null, api, profileId) {
        value = try {
            api.threads(HubFilter(kinds = listOf("group"), profileId = profileId))
                .filter { it.groupId != 0L || it.conversationKind == "group" }
        } catch (e: Exception) {
            e.rethrowCancellation()
            groupsFailed = true
            emptyList()
        }
    }
    val roster by produceState<CalendarLocalRoster?>(null, group, roomId, profileId) {
        value = null
        val selected = group ?: return@produceState
        try {
            value = api.calendarLocalRoster(selected.groupId.takeIf { it > 0 } ?: selected.conversationId, profileId, roomId)
        } catch (e: Exception) {
            e.rethrowCancellation()
            rosterFailed = true
        }
    }
    val selected = group
    val groupId = selected?.let { it.groupId.takeIf { id -> id > 0 } ?: it.conversationId } ?: 0L
    val audience = roster?.toAudience(organizer, groupId, allowEmail)
    val failed = if (selected == null) groupsFailed else rosterFailed
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(selected?.title ?: "Add group") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (failed) Text(if (selected == null) "Groups could not be loaded." else "The group roster could not be loaded.",
                    color = MaterialTheme.colorScheme.error)
                if (selected == null) {
                    OutlinedTextField(query, { query = it }, label = { Text("Search groups") }, singleLine = true,
                        modifier = Modifier.fillMaxWidth())
                    val matches = groups.orEmpty().filter { it.title.contains(query.trim(), ignoreCase = true) }
                    if (groups == null) LinearProgressIndicator(Modifier.fillMaxWidth())
                    else if (matches.isEmpty() && !failed) Text("No matching groups")
                    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 330.dp)) {
                        items(matches, key = { it.id }) { item ->
                            Row(Modifier.fillMaxWidth().clickable { roomId = 0; group = item }.padding(vertical = 8.dp),
                                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Avatar(item.title, item.networks.firstOrNull().orEmpty(), item.avatar, api, size = 32)
                                Text(item.title.ifBlank { "Unnamed group" })
                            }
                        }
                    }
                } else if (roster == null && !failed) {
                    LinearProgressIndicator(Modifier.fillMaxWidth())
                } else if (audience != null) {
                    Text(if (audience.room.id in existing) "This room is already in the event."
                        else "${audience.seats.size} members available to review")
                    CalendarRosterAvailability(audience)
                } else if (roster != null) {
                    val rooms = roster?.rooms.orEmpty()
                    if (rooms.isNotEmpty()) Text("Choose a room")
                    else Text("There is no verified local roster for this group.")
                    LazyColumn(Modifier.fillMaxWidth().heightIn(max = 330.dp)) {
                        items(rooms, key = { it.id }) { room ->
                            val network = room.network.takeIf { it.isNotBlank() }?.let { networkWithAccount(accounts, it, room.accountId) }
                            TextButton(onClick = { roomId = room.id }) {
                                Text(if (network == null) room.title else "${room.title} · $network")
                            }
                        }
                    }
                }
            }
        },
        confirmButton = {
            if (audience != null && audience.seats.isNotEmpty() && audience.room.id !in existing) {
                TextButton(onClick = { onAdd(audience) }) { Text("Review members") }
            } else TextButton(onClick = onDismiss) { Text("Done") }
        },
        dismissButton = if (selected == null) null else ({
            TextButton(onClick = { group = null; roomId = 0 }) { Text("Back") }
        }),
    )
}

@Composable
internal fun CalendarGroupMembers(
    audience: CalendarGroupAudience, organizer: String, allowEmail: Boolean, allowDirect: Boolean,
    onChange: (CalendarGroupAudience) -> Unit, onDismiss: () -> Unit,
) {
    var chooseAddress by remember { mutableStateOf<String?>(null) }
    val accounts = LocalAccounts.current
    val chosen = audience.seats.firstOrNull { it.member.key == chooseAddress }
    fun replace(next: CalendarGroupSeat) = onChange(audience.copy(seats = audience.seats.map {
        if (it.member.key == next.member.key) next else it
    }))
    fun applyAddress(email: String) {
        val seat = chosen ?: return
        replace(seat.copy(email = email, included = true, directConversationId = 0))
        chooseAddress = null
    }
    fun applyDirect(conversationId: Long) {
        val seat = chosen ?: return
        replace(seat.copy(email = "", included = true, directConversationId = conversationId))
        chooseAddress = null
    }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(audience.room.title.ifBlank { "Group guests" }) },
        text = {
            Column {
                CalendarRosterAvailability(audience)
                LazyColumn(Modifier.fillMaxWidth().heightIn(max = 350.dp)) {
                    items(audience.seats, key = { it.member.key }) { seat ->
                        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                            Checkbox(seat.included, { replace(seat.copy(included = it)) },
                                modifier = Modifier.semantics { contentDescription = "Include ${seat.member.name.ifBlank { "group member" }}" })
                            Column(Modifier.weight(1f).padding(vertical = 7.dp)) {
                                Text(seat.member.name.ifBlank { "Group member" })
                                val route = seat.directRoute
                                val destination = when {
                                    !seat.included -> "Left out"
                                    seat.needsDestination(organizer) -> "Choose a destination"
                                    route != null -> "Direct notice · ${networkWithAccount(accounts, route.network, route.accountId)}"
                                    else -> seat.email
                                }
                                Text(destination,
                                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            TextButton(onClick = { chooseAddress = seat.member.key }) {
                                Text(if (seat.email.isBlank() && seat.directRoute == null) "Choose" else "Change")
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
    )
    if (chosen != null) CalendarGroupDestination(chosen, organizer, allowEmail, allowDirect,
        onEmail = ::applyAddress, onDirect = ::applyDirect, onDismiss = { chooseAddress = null })
}

@Composable
private fun CalendarRosterAvailability(audience: CalendarGroupAudience) {
    val unavailable = audience.unavailable
    if (unavailable > 0 || audience.incomplete) {
        Text(when (unavailable) {
            0 -> "The phone has an incomplete roster for this room."
            1 -> "1 member is unavailable in this profile."
            else -> "$unavailable members are unavailable in this profile."
        },
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun CalendarGroupDestination(
    member: CalendarGroupSeat, organizer: String, allowEmail: Boolean, allowDirect: Boolean,
    onEmail: (String) -> Unit, onDirect: (Long) -> Unit, onDismiss: () -> Unit,
) {
    var typed by rememberSaveable(member.member.key) { mutableStateOf("") }
    val accounts = LocalAccounts.current
    val address = calendarGuestEmail(typed)?.takeUnless { it.equals(organizer, ignoreCase = true) }
    val routes = if (allowDirect) member.member.routes else emptyList()
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(member.member.name.ifBlank { "Choose an email" }) },
        text = {
            LazyColumn(Modifier.fillMaxWidth().heightIn(max = 350.dp)) {
                if (allowEmail) {
                    item { Text("Calendar invitation by email", style = MaterialTheme.typography.labelMedium) }
                    items(member.member.emails) { option ->
                        TextButton(enabled = !option.equals(organizer, ignoreCase = true), onClick = { onEmail(option) }) { Text(option) }
                    }
                    item {
                        OutlinedTextField(typed, { typed = it }, label = { Text("Email address") }, singleLine = true,
                            modifier = Modifier.fillMaxWidth())
                    }
                }
                if (routes.isNotEmpty()) {
                    item { Text("Direct notice", style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(top = 10.dp)) }
                    items(routes, key = { it.id }) { route ->
                        val network = networkWithAccount(accounts, route.network, route.accountId)
                        TextButton(onClick = { onDirect(route.id) }) { Text("$network · ${route.title}") }
                    }
                } else if (!allowEmail) {
                    item { Text("No eligible destination for this member. Leave them out to continue.") }
                }
            }
        },
        confirmButton = {
            if (allowEmail) TextButton(enabled = address != null, onClick = { address?.let(onEmail) }) { Text("Use email") }
            else TextButton(onClick = onDismiss) { Text("Done") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}
