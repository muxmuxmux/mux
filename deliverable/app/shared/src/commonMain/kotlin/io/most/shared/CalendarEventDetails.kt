package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.dp

internal val LocalCalendarOpenProfile = staticCompositionLocalOf<((Long) -> Unit)?> { null }

internal data class CalendarDetailsFallback(
    val calendarName: String, val color: Color?, val details: CalendarOccurrenceDetails,
    val meetingUrl: String, val response: String?,
)

private data class InboxCalendarEvent(val settings: CalendarWorkspace, val calendar: WorkspaceCalendar, val event: CalendarOccurrence)

internal fun EventPayload.inboxOccurrence(timestamp: Long, zone: String): CalendarOccurrence {
    val begin = if (start != 0L) start else timestamp
    val finish = maxOf(end, begin)
    return CalendarOccurrence(eventId, calendarId, begin, finish, allDay, title, location, description,
        organizer?.email.orEmpty(), tz, cancelled, uid,
        providerStart = if (allDay) calendarDay(begin, zone) * CalendarDayMs else begin,
        providerEnd = if (allDay) calendarDay(finish, zone) * CalendarDayMs else finish,
    )
}

internal fun inboxEventMatches(candidate: CalendarOccurrence, expected: CalendarOccurrence): Boolean =
    candidate.calendarId == expected.calendarId && candidate.eventId == expected.eventId &&
        candidate.providerStart == expected.providerStart && candidate.allDay == expected.allDay &&
        (expected.uid.isBlank() || candidate.uid == expected.uid)

@Composable
internal fun InboxCalendarDetails(api: Api, item: Item, payload: EventPayload, response: String?, onDismiss: () -> Unit) {
    val profiles = LocalProfiles.current
    val profile = profiles?.takeIf { it.loaded }?.activeProfile?.id
    val zone = localZoneId()
    val access by CalendarHook.access.collectAsState()
    val version by CalendarHook.changed.collectAsState()
    val snapshot = remember(payload, item.ts, zone) { payload.inboxOccurrence(item.ts, zone) }
    val fallback = remember(payload, response) { CalendarDetailsFallback(
        payload.calendar, parseHexColor(payload.color),
        CalendarOccurrenceDetails(payload.attendees, payload.reminders, payload.organizer), payload.joinUrl, response,
    ) }
    val live by produceState<InboxCalendarEvent?>(null, api, profile, access, version, snapshot) {
        value = null
        if (item.accountId.isNotBlank() && profile != null && access == CalendarAccess.On) {
            value = try {
                val settings = api.calendarWorkspace(profile)
                val calendar = settings.shown.firstOrNull { it.id == snapshot.calendarId && it.accountId == item.accountId }
                val found = calendar?.let {
                    CalendarHook.occurrences?.invoke(setOf(it.id), snapshot.start - CalendarDayMs,
                        snapshot.start + CalendarDayMs, zone)?.singleOrNull { event -> inboxEventMatches(event, snapshot) }
                }
                if (calendar != null && found != null) InboxCalendarEvent(settings, calendar, found) else null
            } catch (e: Exception) {
                e.rethrowCancellation()
                null
            }
        }
    }
    val accountEvent = live
    var edit by remember(profile, item.id) { mutableStateOf<CalendarEditOption?>(null) }
    val chosen = edit
    if (chosen == null) {
        CalendarDetails(api, accountEvent?.event ?: snapshot, accountEvent?.calendar, zone, version,
            onEdit = { edit = it }, onDismiss = onDismiss, fallback = fallback, providerAvailable = accountEvent != null)
    } else {
        val today = calendarDay(MinuteClock.now, zone)
        CalendarEditor(api, profile, accountEvent?.settings ?: CalendarWorkspace(), calendarDay(snapshot.start, zone),
            today, zone, edit = chosen, onDismiss = onDismiss)
    }
}

internal fun calendarParticipants(organizerAddress: String, details: CalendarOccurrenceDetails?): List<EventPerson> {
    val people = details?.attendees.orEmpty()
    val organizer = details?.organizer ?: people.firstOrNull { it.role == "organizer" }
        ?: people.firstOrNull { organizerAddress.isNotBlank() && it.email.equals(organizerAddress, ignoreCase = true) }
        ?: organizerAddress.takeIf { it.isNotBlank() }?.let {
            if (calendarGuestEmail(it) != null) EventPerson(email = it) else EventPerson(name = it)
        }
    return buildList {
        if (organizer != null) add(organizer.copy(role = "organizer"))
        addAll(people.filterNot { guest ->
            guest.role == "organizer" || (organizer != null && organizer.email.isNotBlank() &&
                guest.email.equals(organizer.email, ignoreCase = true))
        })
    }.filter { it.name.isNotBlank() || it.email.isNotBlank() }
        .distinctBy { person -> person.email.trim().lowercase().ifBlank { "${person.role}/${person.name}" } }
}

internal fun calendarExactContact(email: String, people: List<PersonSummary>): PersonSummary? {
    val address = calendarGuestEmail(email) ?: return null
    return people.distinctBy { it.id }.singleOrNull { person ->
        person.identities.any { identity -> identity.emails.any { it.trim().equals(address, ignoreCase = true) } }
    }
}

@Composable
internal fun CalendarParticipants(api: Api, organizer: String, details: CalendarOccurrenceDetails?, onOpenProfile: (Long) -> Unit) {
    val people = remember(organizer, details) { calendarParticipants(organizer, details) }
    if (people.isEmpty()) return
    val profiles = LocalProfiles.current
    val activeProfile = profiles?.takeIf { it.loaded }?.activeProfile?.id
    val openProfile = LocalCalendarOpenProfile.current
    val emails = people.mapNotNull { calendarGuestEmail(it.email) }.distinctBy { it.lowercase() }
    val contacts by produceState<Pair<String?, Map<String, PersonSummary>>>(null to emptyMap(), api, activeProfile, emails) {
        value = activeProfile to emptyMap()
        if (activeProfile != null) for (email in emails) {
            val result = try {
                calendarExactContact(email, api.searchPeople(email, limit = 50, profileId = activeProfile, forMerge = true))
            } catch (e: Exception) {
                e.rethrowCancellation()
                null
            }
            if (result != null) value = activeProfile to (value.second + (email.lowercase() to result))
        }
    }
    var selected by remember(activeProfile, people) { mutableStateOf<EventPerson?>(null) }
    val clipboard = LocalClipboardManager.current
    Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
        Text("People", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        for (person in people) {
            val match = contacts.second[person.email.trim().lowercase()].takeIf { contacts.first == activeProfile }
            val title = match?.displayName.orEmpty().ifBlank { person.name.ifBlank { person.email } }
            val role = when (person.role) {
                "organizer" -> "Organizer"
                "optional" -> "Optional guest"
                "required" -> "Required guest"
                "resource" -> "Resource"
                else -> "Guest"
            }
            val response = when (person.status) {
                "accepted" -> "Going"
                "declined" -> "Declined"
                "tentative" -> "Maybe"
                "invited" -> "Invited"
                else -> ""
            }
            Row(
                Modifier.fillMaxWidth().clickable(onClickLabel = if (match != null && openProfile != null) "Open profile" else "Show participant details") {
                    if (match != null && openProfile != null) {
                        onOpenProfile(match.id)
                        openProfile(match.id)
                    } else selected = person
                }.padding(vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                Avatar(title, "", match?.avatar.orEmpty(), api, size = 32)
                Column(Modifier.weight(1f)) {
                    Text(title, style = MaterialTheme.typography.bodyMedium)
                    Text(listOf(role, response).filter { it.isNotBlank() }.joinToString(" · "),
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
    selected?.let { person ->
        AlertDialog(
            onDismissRequest = { selected = null },
            title = { Text(person.name.ifBlank { "Participant" }) },
            text = { Text(person.email.ifBlank { "No email address on this event" }) },
            confirmButton = { TextButton(onClick = { selected = null }) { Text("Done") } },
            dismissButton = if (person.email.isBlank()) null else ({
                TextButton(onClick = { clipboard.setText(AnnotatedString(person.email)); selected = null }) {
                    Text("Copy email")
                }
            }),
        )
    }
}

private val LocationScheme = Regex("^[a-z][a-z0-9+.-]*:(?!\\s)", RegexOption.IGNORE_CASE)
private val WebMapLocation = Regex("^https://(?:www\\.google\\.com/maps(?:[/?]|$)|maps\\.google\\.com[/?]|maps\\.app\\.goo\\.gl/|maps\\.apple\\.com[/?])[^\\s]*$", RegexOption.IGNORE_CASE)
private val Coordinates = Regex("^(?:geo:)?(-?\\d+(?:\\.\\d+)?),\\s*(-?\\d+(?:\\.\\d+)?)$", RegexOption.IGNORE_CASE)

internal fun calendarMapTarget(location: String): MapsTarget? {
    val place = location.lineSequence().firstOrNull { it.isNotBlank() }?.trim().orEmpty()
    if (place.isBlank() || place.filter { it.isLetter() }.lowercase() in setOf("online", "virtual", "remote", "zoom", "googlemeet", "microsoftteams")) return null
    Coordinates.matchEntire(place)?.let { match ->
        val lat = match.groupValues[1].toDoubleOrNull()
        val lon = match.groupValues[2].toDoubleOrNull()
        return if (lat != null && lon != null && lat in -90.0..90.0 && lon in -180.0..180.0) MapsTarget(lat, lon) else null
    }
    return if (LocationScheme.containsMatchIn(place)) null else MapsTarget(address = place)
}

internal fun calendarMapLink(location: String): String? = location.trim().takeIf(WebMapLocation::matches)

@Composable
internal fun CalendarLocation(location: String) {
    val maps = rememberMapsOpener()
    val open = rememberUrlOpener {}
    val target = remember(location) { calendarMapTarget(location) }
    val link = remember(location) { calendarMapLink(location) }
    var error by remember(location) { mutableStateOf<String?>(null) }
    val action: (() -> Unit)? = when {
        target != null -> ({ error = maps.show(target) })
        link != null -> ({ open(link) })
        else -> null
    }
    Row(
        modifier = Modifier.fillMaxWidth().then(if (action == null) Modifier else Modifier.clickable(onClickLabel = "Open in Maps", onClick = action)),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text("Location", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(location, style = MaterialTheme.typography.bodyMedium)
        }
        if (action != null) Icon(Glyphs.OpenExternal, contentDescription = null, modifier = Modifier.size(18.dp))
    }
    error?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error) }
}
