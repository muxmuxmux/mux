package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Scaffold
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal val LocalCalendarOpenEvent = staticCompositionLocalOf<((CalendarEventReference) -> Unit)?> { null }
internal val LocalCalendarOpenSource = staticCompositionLocalOf<((ActivitySource) -> Unit)?> { null }

@Serializable
sealed interface CalendarEventReference {
    @Serializable
    data class Delivery(val conversationId: Long) : CalendarEventReference

    @Serializable
    data class Occurrence(val event: CalendarOccurrence, val accountId: String, val zone: String) : CalendarEventReference

    @Serializable
    data class Timeline(
        val conversationId: Long, val itemId: Long = 0, val timestamp: Long = 0,
    ) : CalendarEventReference
}

internal fun Item.eventReference() = CalendarEventReference.Timeline(conversationId, id, ts)

internal data class CalendarEventDetail(
    val event: CalendarOccurrence,
    val zone: String,
    val calendar: WorkspaceCalendar? = null,
    val settings: CalendarWorkspace? = null,
    val calendarName: String = "",
    val color: Color? = null,
    val details: CalendarOccurrenceDetails? = null,
    val meetingUrl: String = "",
    val sources: List<ActivitySource> = emptyList(),
    val editOptions: List<CalendarEditOption> = emptyList(),
    val native: Boolean = false,
    val deleteOptions: List<CalendarDeleteOption> = emptyList(),
    val avatarItem: Item? = null,
)

internal fun EventPayload.inboxOccurrence(timestamp: Long, zone: String): CalendarOccurrence {
    val begin = if (start != 0L) start else timestamp
    val finish = maxOf(end, begin)
    return CalendarOccurrence(eventId, calendarId, begin, finish, allDay, title, location, description,
        organizer?.email.orEmpty(), tz, cancelled, uid,
        providerStart = if (allDay) calendarDay(begin, zone) * CalendarDayMs else begin,
        providerEnd = if (allDay) calendarDay(finish, zone) * CalendarDayMs else finish,
        recurring = recurring, eventType = eventType, pictureUri = pictureUri,
    )
}

internal fun inboxEventMatches(candidate: CalendarOccurrence, expected: CalendarOccurrence, mac: Boolean = false): Boolean =
    candidate.calendarId == expected.calendarId && candidate.eventId == expected.eventId &&
        candidate.allDay == expected.allDay &&
        (if (mac && expected.allDay) candidate.start == expected.start else candidate.providerStart == expected.providerStart) &&
        (expected.uid.isBlank() || candidate.uid == expected.uid)

private suspend fun Api.readCalendarOccurrence(
    expected: CalendarOccurrence, calendar: WorkspaceCalendar, zone: String, fromTimeline: Boolean, profile: String? = null,
): CalendarOccurrence? {
    val from = zoneMillis(calendarDay(expected.start, zone), 0, 0, zone)
    val to = zoneMillis(calendarDay(expected.start, zone) + 1, 0, 0, zone)
    val ids = setOf(calendar.id)
    val events = if (calendar.subscription) calendarSubscriptionOccurrences(profile, ids, from, to, zone)
    else CalendarHook.occurrences?.invoke(ids, from, to, zone).orEmpty()
    return events.singleOrNull {
        inboxEventMatches(it, expected, mac = fromTimeline && calendar.accountId.startsWith("maccalendar:"))
    }
}

internal suspend fun Api.confirmCalendarReceipt(
    receipt: MuxAICalendarEventReceipt, profile: String,
): CalendarEventReference.Occurrence? {
    if (receipt.profileId != profile || CalendarHook.access.value != CalendarAccess.On) return null
    val calendar = calendarWorkspace(profile).shown.singleOrNull {
        !it.subscription && it.id == receipt.calendarId && it.accountId == receipt.accountId
    } ?: return null
    val expected = receipt.occurrence()
    val event = readCalendarOccurrence(expected, calendar, receipt.zone, fromTimeline = false)
        ?.takeIf { !it.cancelled && it.providerEnd == expected.providerEnd } ?: return null
    return CalendarEventReference.Occurrence(event, receipt.accountId, receipt.zone)
}

internal suspend fun Api.confirmMuxAIEventNavigation(
    id: Long, target: MuxAIAppCalendarEvent, profile: String, current: () -> Boolean,
): CalendarEventReference? {
    if (id <= 0 || target.conversationId <= 0 || target.timestamp <= 0 || target.start <= 0 ||
        target.end < target.start || target.accountId.isBlank() || target.calendarId.isBlank() || target.eventId.isBlank()) return null
    val zone = localZoneId()
    val expected = CalendarOccurrence(target.eventId, target.calendarId, target.start, target.end, target.allDay, uid = target.uid,
        providerStart = if (target.allDay) calendarDay(target.start, zone) * CalendarDayMs else target.start,
        providerEnd = if (target.allDay) calendarDay(target.end, zone) * CalendarDayMs else target.end)
    val access = CalendarHook.access.value
    val calendar = calendarWorkspace(profile).shown.singleOrNull {
        it.id == target.calendarId && it.accountId == target.accountId
    } ?: return null
    if (!current()) return null
    if (calendar.subscription || access == CalendarAccess.On) {
        val active = readCalendarOccurrence(expected, calendar, zone, fromTimeline = true, profile = profile)
        val macAllDay = target.allDay && target.accountId.startsWith("maccalendar:")
        if (current() && active != null && !active.cancelled &&
            (if (macAllDay) active.end == expected.end else active.providerEnd == expected.providerEnd)) {
            return CalendarEventReference.Occurrence(active, target.accountId, zone)
        }
    }
    if (!current() || !target.surfaced) return null
    val item = client.request<Item?>("calendar.timeline_occurrence", buildJsonObject {
        put("profile_id", profile)
        put("conversation_id", target.conversationId)
        put("item_id", id)
        put("start", target.timestamp)
    })
    val payload = item?.eventPayload() ?: return null
    if (!current() || item.id != id || item.accountId != target.accountId || item.conversationId != target.conversationId ||
        payload.cancelled || payload.eventId != target.eventId || payload.calendarId != target.calendarId ||
        payload.start != target.start || maxOf(payload.start, payload.end) != target.end ||
        (target.uid.isNotBlank() && payload.uid != target.uid)) return null
    return CalendarEventReference.Timeline(target.conversationId, id, target.timestamp)
}

private suspend fun Api.resolveCalendarEvent(
    reference: CalendarEventReference, profile: String?, activeProfile: String, access: CalendarAccess,
): CalendarEventDetail? {
    suspend fun readNative(
        expected: CalendarOccurrence, calendar: WorkspaceCalendar, zone: String, fromTimeline: Boolean,
    ): CalendarOccurrence? {
        return readCalendarOccurrence(expected, calendar, zone, fromTimeline, profile)
    }

    suspend fun details(
        event: CalendarOccurrence, zone: String, calendar: WorkspaceCalendar,
        settings: CalendarWorkspace, fallback: CalendarEventDetail? = null,
    ): CalendarEventDetail {
        val native = !calendar.subscription
        val loaded = if (native) try {
            CalendarHook.details?.invoke(event.eventId)
        } catch (e: Exception) {
            e.rethrowCancellation()
            null
        } else null
        val editable = if (native && calendar.writable && !event.cancelled) try {
            CalendarHook.editOptions?.invoke(event, calendar, zone).orEmpty()
        } catch (e: Exception) {
            e.rethrowCancellation()
            emptyList()
        } else emptyList()
        val deletable = if (native && calendar.writable && !event.cancelled) try {
            CalendarHook.deleteOptions?.invoke(event, calendar).orEmpty()
        } catch (e: Exception) {
            e.rethrowCancellation()
            emptyList()
        } else emptyList()
        val sources = fallback?.sources ?: try {
            calendarOccurrenceSources(event, calendar, profile)
        } catch (e: Exception) {
            e.rethrowCancellation()
            emptyList()
        }
        return CalendarEventDetail(
            event = event.copy(recurring = event.recurring || fallback?.event?.recurring == true),
            zone, calendar, settings,
            details = loaded ?: fallback?.details,
            meetingUrl = fallback?.meetingUrl.orEmpty(),
            sources = sources,
            editOptions = editable,
            native = native,
            deleteOptions = deletable,
            avatarItem = fallback?.avatarItem,
        )
    }

    return when (reference) {
        is CalendarEventReference.Delivery -> null
        is CalendarEventReference.Occurrence -> {
            val settings = calendarWorkspace(profile).forCalendarAccess(access == CalendarAccess.On)
            val calendar = settings.shown.singleOrNull {
                it.id == reference.event.calendarId && it.accountId == reference.accountId
            } ?: return null
            val event = readNative(reference.event, calendar, reference.zone, fromTimeline = false) ?: return null
            details(event, reference.zone, calendar, settings)
        }
        is CalendarEventReference.Timeline -> {
            val item = if (reference.itemId == 0L) {
                items(reference.conversationId).lastOrNull {
                    it.kind == "event" && !it.redacted && it.conversationId == reference.conversationId
                }
            } else {
                client.request<Item?>("calendar.timeline_occurrence", buildJsonObject {
                    put("profile_id", activeProfile)
                    put("conversation_id", reference.conversationId)
                    put("item_id", reference.itemId)
                    put("start", reference.timestamp)
                })
            } ?: return null
            val payload = item.eventPayload() ?: return null
            val zone = localZoneId()
            val snapshot = payload.inboxOccurrence(item.ts, zone)
            val sources = try { activitySources(item.id, profile) } catch (e: Exception) {
                e.rethrowCancellation()
                emptyList()
            }
            val fallback = CalendarEventDetail(
                snapshot, zone, calendarName = payload.calendar, color = parseHexColor(payload.color),
                details = CalendarOccurrenceDetails(payload.attendees, payload.reminders, payload.organizer,
                    selfStatus = payload.selfStatus.takeUnless { payload.organizedByMe }),
                meetingUrl = payload.joinUrl, sources = sources, avatarItem = item,
            )
            try {
                if (item.accountId.isBlank() || access != CalendarAccess.On) return fallback
                val settings = calendarWorkspace(profile)
                val calendar = settings.shown.singleOrNull {
                    !it.subscription && it.id == snapshot.calendarId && it.accountId == item.accountId
                } ?: return fallback
                val live = readNative(snapshot, calendar, zone, fromTimeline = true) ?: return fallback
                details(live, zone, calendar, settings, fallback)
            } catch (e: Exception) {
                e.rethrowCancellation()
                fallback
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CalendarEventDetailsPage(api: Api, route: Screen.CalendarEventDetails, onBack: () -> Unit) {
    val delivery = route.event as? CalendarEventReference.Delivery
    if (delivery != null) {
        CalendarDeliveryDetailsPage(api, route.profileId, delivery.conversationId, onBack)
        return
    }
    val profiles = LocalProfiles.current
    val editor = LocalCalendarEventEditor.current
    val access by CalendarHook.access.collectAsState()
    val version by CalendarHook.changed.collectAsState()
    val activeProfile = profiles?.active ?: GlobalProfileId
    val profileReady = profiles?.loaded != false && profiles?.scopeId == route.profileId
    var retry by remember(route) { mutableIntStateOf(0) }
    var revision by remember(route) { mutableIntStateOf(0) }
    LaunchedEffect(api, route) {
        api.client.events.collect { event ->
            if (event.type() in CalendarSettingsEvents ||
                (event.type() == "prefs.changed" && (event["key"] as? JsonPrimitive)?.content == ActiveProfilePref)) revision++
        }
    }
    // A calendar change reads the event again. The one shown, and its scroll position, stay meanwhile;
    // Edit and Delete wait, because they act on the event as it was read.
    var rereading by remember(route) { mutableStateOf(false) }
    val result by key(api, route, profileReady, activeProfile, access) {
        produceState<Result<CalendarEventDetail?>?>(null, version, retry, revision) {
            if (value?.getOrNull() == null) value = null
            rereading = true
            if (profileReady) value = try {
                Result.success(api.resolveCalendarEvent(route.event, route.profileId, activeProfile, access))
            } catch (e: Exception) {
                e.rethrowCancellation()
                Result.failure(e)
            }
            rereading = false
        }
    }
    val detail = result?.getOrNull().takeIf { profileReady }
    var scopeMenu by remember(route) { mutableStateOf(false) }
    val editOptions = detail?.editOptions.orEmpty()
    val deleteOptions = detail?.deleteOptions.orEmpty()
    val scope = rememberCoroutineScope()
    var deleteMenu by remember(route, profileReady) { mutableStateOf(false) }
    val deleteSelection = remember(route, profileReady) { CalendarDeleteSelection() }
    var deleting by remember(route) { mutableStateOf(false) }
    var deleteError by remember(route) { mutableStateOf("") }
    var deleteOutcomeUnknown by remember(route) { mutableStateOf(false) }

    fun confirmDelete(option: CalendarDeleteOption) {
        val write = CalendarHook.delete ?: return
        if (deleting || deleteOutcomeUnknown || deleteSelection.confirm(option) == null) return
        deleting = true
        deleteError = ""
        scope.launch {
            fun profileMatches() = profiles?.loaded != false && profiles?.scopeId == route.profileId
            try {
                confirmCalendarDelete(option, allowWriting = {
                    if (!profileMatches()) throw CalendarWriteProblem("Return to the profile that opened this event.")
                    CalendarHook.allowWriting()
                }, currentCalendar = {
                    val workspace = api.calendarWorkspace(route.profileId)
                    if (!profileMatches()) null else workspace.writable.singleOrNull {
                        it.id == option.calendar.id && it.accountId == option.calendar.accountId
                    }
                }, delete = write)
                onBack()
            } catch (e: Exception) {
                e.rethrowCancellation()
                val problem = e as? CalendarWriteProblem
                deleteOutcomeUnknown = problem?.outcomeUnknown == true
                deleteError = problem?.message ?: "The event could not be deleted. Check the phone calendar."
            } finally {
                deleting = false
            }
        }
    }
    fun edit(option: CalendarEditOption) {
        val shown = detail ?: return
        val settings = shown.settings ?: return
        scopeMenu = false
        editor?.invoke(calendarEventForm(
            route.profileId, settings, calendarDay(shown.event.start, shown.zone), shown.zone, option,
        ))
    }
    Scaffold(
        floatingActionButton = {
            val shown = detail
            if (shown != null && !deleting) {
                val eventId = shown.avatarItem?.id ?: (route.event as? CalendarEventReference.Timeline)?.itemId
                val occurrence = route.event as? CalendarEventReference.Occurrence
                ReportMuxPageSelection(muxAICalendarPage(calendarDay(shown.event.start, shown.zone), shown.event.title, eventId, occurrence))
            }
        },
        topBar = {
            TopAppBar(title = { Text("Event details") }, navigationIcon = { BackIconButton(onBack) },
                actions = {
                    if (CalendarHook.delete != null && deleteOptions.isNotEmpty()) Box {
                        TextButton(enabled = !deleting && !deleteOutcomeUnknown && !rereading, onClick = {
                            val option = deleteOptions.singleOrNull()
                            if (option == null) deleteMenu = true else deleteSelection.choose(option)
                        }) { Text("Delete event") }
                        DropdownMenu(expanded = deleteMenu, onDismissRequest = { deleteMenu = false }) {
                            for (option in deleteOptions) DropdownMenuItem(text = { Text(option.scope.label) }, enabled = !rereading, onClick = {
                                deleteMenu = false
                                deleteSelection.choose(option)
                            })
                        }
                    }
                    if (editor != null && editOptions.isNotEmpty()) Box {
                        IconButton(enabled = !deleting && !rereading, onClick = {
                            editOptions.singleOrNull()?.let(::edit) ?: run { scopeMenu = true }
                        }) { Icon(Glyphs.Compose, contentDescription = "Edit event") }
                        DropdownMenu(expanded = scopeMenu, onDismissRequest = { scopeMenu = false }) {
                            for (option in editOptions) DropdownMenuItem(
                                text = { Text(option.scope.label) }, enabled = !rereading, onClick = { edit(option) },
                            )
                        }
                    }
                })
        },
    ) { padding ->
        Box(Modifier.fillMaxSize().padding(padding), contentAlignment = Alignment.TopCenter) {
            when {
                detail != null -> Column {
                    if (deleteError.isNotEmpty()) Text(deleteError, color = MaterialTheme.colorScheme.error,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                    if (deleting) LinearProgressIndicator(Modifier.fillMaxWidth())
                    CalendarEventDetailContent(api, detail)
                }
                profiles?.loaded != false && !profileReady -> CalendarMessage("This event belongs to another profile")
                result == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                result?.isFailure == true -> CalendarMessage("Event details could not be loaded", onRetry = { retry++ })
                else -> CalendarMessage("This event is no longer available", onRetry = { retry++ })
            }
        }
    }
    deleteSelection.pending?.takeIf { profileReady }?.let { option ->
        CalendarDeleteConfirmation(option, onDismiss = deleteSelection::dismiss, onConfirm = { confirmDelete(option) })
    }
}

@Composable
internal fun CalendarDeleteConfirmation(option: CalendarDeleteOption, onDismiss: () -> Unit, onConfirm: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Delete event?") },
        text = {
            val scope = if (option.scope == CalendarDeleteScope.EntireSeries)
                "Delete the entire series?" else "Delete only this event?"
            Text(if (option.mayNotifyGuests) "$scope The calendar service may notify guests." else scope)
        },
        confirmButton = { TextButton(onClick = onConfirm) { Text("Delete") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

internal fun calendarParticipants(organizerAddress: String, details: CalendarOccurrenceDetails?): List<EventPerson> {
    val people = details?.attendees.orEmpty()
    val organizerEmail = calendarGuestEmail(organizerAddress)?.lowercase()
    val organizer = details?.organizer ?: people.firstOrNull { it.role == "organizer" }
        ?: people.firstOrNull { organizerEmail != null && it.calendarContactEmail() == organizerEmail }
        ?: organizerAddress.takeIf { it.isNotBlank() }?.let {
            if (calendarGuestEmail(it) != null) EventPerson(email = it) else EventPerson(name = it)
        }
    val seenAddresses = mutableSetOf<String>()
    return buildList<EventPerson> {
        if (organizer != null) add(organizer.copy(role = "organizer"))
        addAll(people.filterNot { it.role == "organizer" })
    }.filter { person ->
        (person.name.isNotBlank() || person.email.isNotBlank()) &&
            (calendarGuestEmail(person.email)?.lowercase()?.let(seenAddresses::add) ?: true)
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
