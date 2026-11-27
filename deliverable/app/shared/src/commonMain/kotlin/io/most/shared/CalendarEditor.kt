package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TimeInput
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.serializer
import kotlin.uuid.ExperimentalUuidApi
import kotlin.uuid.Uuid

@Composable
internal fun CalendarChooser(
    settings: CalendarWorkspace,
    onChange: suspend (String, Boolean?) -> CalendarWorkspace,
    onDismiss: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }
    fun apply(id: String, shown: Boolean?) {
        if (busy) return
        busy = true
        message = ""
        scope.launch {
            try {
                onChange(id, shown)
            } catch (e: Exception) {
                e.rethrowCancellation()
                message = "Calendar setting could not be saved"
            } finally {
                busy = false
            }
        }
    }
    AlertDialog(onDismissRequest = onDismiss, title = { Text("Calendars") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                if (message.isNotBlank()) CalendarFormError(message)
                if (settings.calendars.isEmpty()) Text("Add a calendar account to this profile in Settings.")
                for ((account, calendars) in calendarAccountGroups(settings.calendars)) {
                    CalendarAccountHeading(account, Modifier.padding(top = 12.dp, bottom = 2.dp))
                    for (calendar in calendars) {
                        Row(Modifier.fillMaxWidth().padding(vertical = 3.dp), verticalAlignment = Alignment.CenterVertically) {
                            CalendarColorDot(calendar)
                            Column(Modifier.weight(1f).padding(horizontal = 8.dp)) {
                                Text(calendar.label, style = MaterialTheme.typography.bodyMedium)
                                if (settings.defaultId == calendar.id) Text("Default for new events",
                                    style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.primary)
                                else if (!calendar.writable) Text("Read-only", style = MaterialTheme.typography.labelSmall)
                            }
                            Switch(checked = calendar.shown, enabled = !busy,
                                onCheckedChange = { apply(calendar.id, it) })
                        }
                    }
                }
                if (settings.writable.isNotEmpty()) {
                    HorizontalDivider(Modifier.padding(top = 8.dp))
                    CalendarOption("Default for new events", settings.defaultId, settings.writable.map { it.id to it.label },
                        enabled = !busy, onChange = { apply(it, null) })
                }
            }
        }, confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
    )
}

@Composable
internal fun CalendarDetails(
    api: Api, event: CalendarOccurrence, calendar: WorkspaceCalendar?, zone: String, version: Int,
    onEdit: (CalendarEditOption) -> Unit, onDismiss: () -> Unit,
    fallback: CalendarDetailsFallback? = null, providerAvailable: Boolean = true,
) {
    val open = rememberUrlOpener {}
    val loaded by produceState<CalendarOccurrenceDetails?>(null, event.eventId, version, providerAvailable) {
        value = null
        if (providerAvailable) value = try { CalendarHook.details?.invoke(event.eventId) }
        catch (e: Exception) {
            e.rethrowCancellation(); null
        }
    }
    val details = loaded ?: fallback?.details
    var chooseEditScope by remember(event.key) { mutableStateOf(false) }
    val editOptions by produceState(emptyList<CalendarEditOption>(), event, calendar, version, providerAvailable) {
        value = emptyList()
        if (providerAvailable && calendar?.shown == true && calendar.writable && !event.cancelled) {
            value = try { CalendarHook.editOptions?.invoke(event, calendar, zone).orEmpty() }
            catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        }
    }
    val snapshotMeetingUrl = fallback?.meetingUrl.orEmpty().takeUnless { providerAvailable }.orEmpty()
    val link = remember(event.location, event.description, snapshotMeetingUrl) {
        calendarMeetingLink(event.location, event.description, snapshotMeetingUrl)
    }
    val first = calendarDay(event.start, zone)
    val last = calendarDay(event.effectiveEnd - 1, zone)
    val date = calendarDayHeading(first) + if (last != first) " – ${calendarDayHeading(last)}" else ""
    AlertDialog(onDismissRequest = onDismiss, title = { Text(event.label) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    CalendarColorDot(calendar, fallback?.color)
                    Text(calendar?.label ?: fallback?.calendarName.orEmpty(), style = MaterialTheme.typography.labelLarge)
                }
                Text(date, fontWeight = FontWeight.SemiBold)
                Text(if (event.allDay) "All day" else "${calendarTimeLabel(event.start, zone)}–${calendarTimeLabel(event.effectiveEnd, zone)}")
                if (!event.allDay && event.zone.isNotBlank() && event.zone != zone) {
                    Text("Time zone · ${event.zone}", style = MaterialTheme.typography.labelMedium)
                }
                if (event.cancelled) CalendarFormError("Cancelled")
                if (event.location.isNotBlank() && event.location != link?.second) {
                    CalendarLocation(event.location)
                }
                CalendarParticipants(api, event.organizer, details, onOpenProfile = { onDismiss() })
                details?.reminders?.takeIf { it.isNotEmpty() }?.let { alerts ->
                    CalendarDetailLine("Alerts", alerts.joinToString(", ", transform = ::calendarReminderLabel))
                }
                val response = if (loaded != null) loaded?.selfStatus?.let(::rsvpLabel) else fallback?.response
                if (!event.cancelled) response?.let { CalendarDetailLine("Your calendar response", it) }
                if (event.description.isNotBlank()) CalendarDetailLine("Description", event.description)
                if (providerAvailable) MatchedCalendarInvitation(api, event)
                if (!event.cancelled && link != null) TextButton(onClick = { open(link.second) }) { Text(joinLabel(link.first)) }
                if (providerAvailable) CalendarHook.openEvent?.let { launch ->
                    TextButton(onClick = { launch(event.eventId, event.providerStart, event.providerEnd) }) { Text("Open in calendar") }
                }
            }
        },
        confirmButton = {
            if (editOptions.isNotEmpty()) TextButton(onClick = {
                val option = editOptions.singleOrNull()
                if (option != null) onEdit(option) else chooseEditScope = true
            }) { Text("Edit") }
            else TextButton(onClick = onDismiss) { Text("Done") }
        },
        dismissButton = if (editOptions.isEmpty()) null else ({ TextButton(onClick = onDismiss) { Text("Done") } }),
    )
    if (chooseEditScope) AlertDialog(
        onDismissRequest = { chooseEditScope = false }, title = { Text("Edit recurring event") },
        text = {
            Column {
                for (option in editOptions) TextButton(onClick = { onEdit(option) }) { Text(option.scope.label) }
            }
        },
        confirmButton = { TextButton(onClick = { chooseEditScope = false }) { Text("Cancel") } },
    )
}

@Composable
private fun CalendarDetailLine(label: String, text: String) {
    Column {
        Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(text, style = MaterialTheme.typography.bodyMedium)
    }
}

private fun calendarMeetingLink(vararg fields: String): Pair<String, String>? {
    for (field in fields) {
        val match = CalendarMeetingPattern.find(field) ?: continue
        val url = match.value.trimEnd('.', ',', ';', ')')
        val service = when {
            url.startsWith("zoommtg:", ignoreCase = true) || url.contains("zoom.us/", ignoreCase = true) -> "zoom"
            url.contains("meet.google.com/", ignoreCase = true) -> "meet"
            else -> "teams"
        }
        return service to url
    }
    return null
}

private val CalendarMeetingPattern = Regex(
    """(?i)\b(?:https://(?:(?:[\w-]+\.)?zoom\.us/(?:j|w)/\d+|meet\.google\.com/[a-z]{3}-[a-z]{4}-[a-z]{3}|teams\.(?:microsoft\.com|live\.com)/(?:l/meetup-join|meet)/[^\s"'<>]+)[^\s"'<>]*|zoommtg://[^\s"'<>]+)""",
)

@Composable
private fun CalendarColorDot(calendar: WorkspaceCalendar?, fallback: androidx.compose.ui.graphics.Color? = null) {
    val color = if (calendar == null) fallback ?: calendarColor(null) else calendarColor(calendar)
    Box(Modifier.size(9.dp).clip(CircleShape).background(color))
}

@Composable
private fun CalendarAccountHeading(account: String, modifier: Modifier) {
    Text(account, modifier = modifier, style = MaterialTheme.typography.titleSmall, maxLines = 2,
        overflow = TextOverflow.Ellipsis)
}

@Composable
@OptIn(ExperimentalUuidApi::class)
internal fun CalendarEditor(
    api: Api, profileId: String?, settings: CalendarWorkspace, date: Long, today: Long, zone: String,
    edit: CalendarEditOption? = null, onDismiss: () -> Unit, calendarError: String? = null,
) {
    val writable = settings.writable
    val scope = rememberCoroutineScope()
    val initialCalendarId = rememberSaveable { edit?.calendar?.id ?: settings.defaultId }
    var calendarId by rememberSaveable { mutableStateOf(initialCalendarId) }
    val calendar = writable.firstOrNull {
        it.id == calendarId && (edit == null || it.accountId == edit.calendar.accountId)
    }
    var guests by rememberSaveable(stateSaver = jsonSaver(ListSerializer(CalendarGuest.serializer()))) {
        mutableStateOf(edit?.guests.orEmpty())
    }
    var groups by rememberSaveable(stateSaver = jsonSaver(ListSerializer(CalendarGroupAudience.serializer()))) {
        mutableStateOf(emptyList())
    }
    var addingGuests by remember { mutableStateOf(false) }
    var addingGroup by remember { mutableStateOf(false) }
    var reviewingGroup by remember { mutableStateOf<Long?>(null) }
    val guestAccess by produceState<CalendarGuestAccess?>(edit?.guestAccess, calendar, edit) {
        value = edit?.guestAccess
        if (calendar != null && edit == null) value = try {
            CalendarHook.guestAccess?.invoke(calendar) ?: CalendarGuestAccess(false)
        } catch (e: Exception) {
            e.rethrowCancellation()
            CalendarGuestAccess(false)
        }
    }
    val canAddGuests = calendar != null && guestAccess?.allowed == true
    val canSendNotices = edit == null && calendar != null && guestAccess?.directNotices == true && profileId != null
    val organizer = guestAccess?.owner.orEmpty().lowercase()
    val guestsForSave = calendarGuestListWithGroups(guests, groups)
    val needsDestination = groups.any { group -> group.seats.any { it.needsDestination(organizer) } }
    val directedGroups = groups.filter { group -> group.seats.any { it.included && it.directConversationId > 0 } }
    val noticeAudience = remember(directedGroups) { calendarNoticeAudience(directedGroups) }
    val overlappingNotice = calendarNoticeEmailOverlap(directedGroups, guestsForSave)
    val validNotice = directedGroups.isEmpty() || (canSendNotices && noticeAudience != null && !overlappingNotice)
    val validGuests = !needsDestination && (guestsForSave == edit?.guests || guestsForSave.isEmpty() ||
        (canAddGuests && guestsForSave.none { it.email.lowercase() == organizer }))
    val noticeOperationId = rememberSaveable { Uuid.random().toString() }
    var summary by rememberSaveable { mutableStateOf(edit?.title.orEmpty()) }
    var location by rememberSaveable { mutableStateOf(edit?.location.orEmpty()) }
    var description by rememberSaveable { mutableStateOf(edit?.description.orEmpty()) }
    var allDay by rememberSaveable { mutableStateOf(edit?.allDay ?: false) }
    val defaultStart = if (date == today) minOf(22, zoneParts(nowMillis(), zone).hour + 1) * 60 else 9 * 60
    val startParts = edit?.let { zoneParts(it.start, it.startZone) }
    val endParts = edit?.let { zoneParts(it.end, it.endZone) }
    val initialDayStart = startParts?.epochDay ?: date
    val initialDayEnd = when {
        endParts == null -> date
        edit?.allDay == true -> endParts.epochDay - 1
        else -> endParts.epochDay
    }
    val initialStart = if (edit?.allDay == false && startParts != null) startParts.hour * 60 + startParts.minute else defaultStart
    val initialEnd = if (edit?.allDay == false && endParts != null) endParts.hour * 60 + endParts.minute else defaultStart + 60
    val startZone = if (allDay) "UTC" else edit?.takeUnless { it.allDay }?.startZone ?: zone
    val endZone = if (allDay) "UTC" else edit?.takeUnless { it.allDay }?.endZone ?: zone
    var dayStart by rememberSaveable { mutableLongStateOf(initialDayStart) }
    var dayEnd by rememberSaveable { mutableLongStateOf(initialDayEnd) }
    var timeStart by rememberSaveable { mutableIntStateOf(initialStart) }
    var timeEnd by rememberSaveable { mutableIntStateOf(initialEnd) }
    var alerts by rememberSaveable(stateSaver = jsonSaver(ListSerializer(Int.serializer()))) {
        mutableStateOf(edit?.alerts.orEmpty())
    }
    var input by remember { mutableStateOf<CalendarInput?>(null) }
    var saving by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }
    var saveOutcomeUnknown by rememberSaveable { mutableStateOf(false) }
    var noticeAfterSave by remember { mutableStateOf<CalendarNoticeAfterSave?>(null) }
    var confirmDiscard by rememberSaveable { mutableStateOf(false) }
    val startChanged = edit == null || allDay != edit.allDay || dayStart != initialDayStart || (!allDay && timeStart != initialStart)
    val endChanged = edit == null || allDay != edit.allDay || dayEnd != initialDayEnd || (!allDay && timeEnd != initialEnd)
    val titleValid = summary.isNotBlank() || (edit != null && summary == edit.title)
    val dirty = summary != edit?.title.orEmpty() || location != edit?.location.orEmpty() ||
        description != edit?.description.orEmpty() || allDay != (edit?.allDay ?: false) ||
        dayStart != initialDayStart || dayEnd != initialDayEnd || timeStart != initialStart || timeEnd != initialEnd ||
        alerts != edit?.alerts.orEmpty() || guests != edit?.guests.orEmpty() || groups.isNotEmpty() ||
        calendarId != initialCalendarId
    fun close() {
        if (saving) return
        if (dirty && !saveOutcomeUnknown) confirmDiscard = true else onDismiss()
    }

    val reviewingNotice = noticeAfterSave
    if (reviewingNotice != null) {
        CalendarEditorFrame("Event saved", onBack = onDismiss) { padding ->
            Box(Modifier.fillMaxSize().padding(padding))
            CalendarDirectNoticeDialog(api, reviewingNotice, onDismiss)
        }
        return
    }
    PlatformBackHandler(enabled = LocalScreenActive.current && (dirty || saving)) { close() }

    fun save() {
        if (saving || saveOutcomeUnknown || calendar == null || !validGuests || !validNotice) return
        val start = if (!startChanged) edit!!.start else calendarDraftTime(dayStart, if (allDay) 0 else timeStart, startZone, allDay)
        val finish = if (!endChanged) edit!!.end else calendarDraftTime(if (allDay) dayEnd + 1 else dayEnd,
            if (allDay) 0 else timeEnd, endZone, allDay)
        if (start == null || finish == null) {
            message = "Choose a time that exists on this date"
            return
        }
        if (finish <= start && (startChanged || endChanged)) {
            message = "The event must end after it starts"
            return
        }
        val write = CalendarHook.write ?: return
        val draft = CalendarDraft(
            calendar.id, summary, start, finish, startZone, endZone, allDay, location, description, alerts,
            calendar.accountName, calendar.accountType, guestsForSave, edit?.let { CalendarEditRequest(it, startChanged, endChanged) },
            calendarAccountId = calendar.accountId,
            notice = if (noticeAudience != null && profileId != null) CalendarNoticeSaveRequest(profileId, noticeOperationId) else null,
        )
        saving = true
        message = ""
        scope.launch {
            try {
                if (!CalendarHook.allowWriting()) {
                    message = "Allow calendar editing in Android to save this event"
                } else {
                    val saved = write(draft)
                    if (noticeAudience == null) onDismiss()
                    else noticeAfterSave = CalendarNoticeAfterSave(saved.noticeProof, noticeAudience)
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                if ((e as? CalendarWriteProblem)?.outcomeUnknown == true) saveOutcomeUnknown = true
                message = (e as? CalendarWriteProblem)?.message
                    ?: "Could not save the event. Check that the calendar still allows editing and alerts."
            } finally {
                saving = false
            }
        }
    }
    CalendarEditorFrame(
        if (edit == null) "New event" else "Edit event", onBack = ::close,
        action = {
            TextButton(onClick = ::save, enabled = !saving && !saveOutcomeUnknown && titleValid && calendar != null && validGuests && validNotice) {
                Text(if (saving) "Saving…" else "Save")
            }
        },
    ) { padding ->
        Box(Modifier.fillMaxSize().padding(padding).imePadding(), contentAlignment = Alignment.TopCenter) {
            Column(Modifier.widthIn(max = 620.dp).fillMaxWidth().verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (calendarError != null) CalendarFormError(calendarError)
                OutlinedTextField(summary, { summary = it }, label = { Text("Title") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                if (edit == null) CalendarWritableOption(calendarId, writable, onChange = { calendarId = it })
                else {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        CalendarColorDot(edit.calendar)
                        Text(edit.calendar.label)
                    }
                    if (edit.scope != CalendarEditScope.Single) Text(edit.scope.label, style = MaterialTheme.typography.labelLarge)
                    if (calendar == null) CalendarFormError("This calendar is no longer available in this profile.")
                }
                if (edit?.scope == CalendarEditScope.Series) {
                    Text("The recurring schedule stays the same.", style = MaterialTheme.typography.bodySmall)
                    CalendarHook.editEvent?.let { launch ->
                        TextButton(onClick = { launch(edit.source.eventId, edit.source.providerStart, edit.source.providerEnd) }) {
                            Text("Edit schedule in phone calendar")
                        }
                    }
                } else {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("All day", modifier = Modifier.weight(1f))
                        Switch(allDay, { allDay = it })
                    }
                    CalendarEditorWhen("Starts", dayStart, timeStart, allDay,
                        onDate = { input = CalendarInput.StartDate }, onTime = { input = CalendarInput.StartTime })
                    CalendarEditorWhen("Ends", dayEnd, timeEnd, allDay,
                        onDate = { input = CalendarInput.EndDate }, onTime = { input = CalendarInput.EndTime })
                    if (!allDay && (startZone != zone || endZone != zone)) CalendarDetailLine("Time zone",
                        if (startZone == endZone) startZone else "$startZone → $endZone")
                }
                OutlinedTextField(location, { location = it }, label = { Text("Location") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                OutlinedTextField(description, { description = it }, label = { Text("Description") }, maxLines = 4, modifier = Modifier.fillMaxWidth())
                for (alert in alerts) Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text(calendarReminderLabel(alert), modifier = Modifier.weight(1f))
                    TextButton(onClick = { alerts = alerts - alert }, enabled = !saving) { Text("Remove") }
                }
                CalendarOption("Alerts", "", listOf(0, 5, 10, 15, 30, 60, 1440).filterNot { it in alerts }.map {
                    it.toString() to calendarReminderLabel(it)
                }, enabled = !saving, placeholder = "Add alert", onChange = { alerts = (alerts + it.toInt()).sortedDescending() })
                CalendarGuestList(
                    guests, onAdd = if (canAddGuests && !saving) ({ addingGuests = true }) else null,
                    onRemove = if (!saving && (edit == null || canAddGuests)) ({ guest -> guests = guests - guest }) else null,
                    unavailable = when {
                        needsDestination -> "Choose a destination or leave out each unresolved group member."
                        !validNotice && !canSendNotices -> "Choose a calendar you own for direct notices or change those destinations."
                        !validNotice && directedGroups.size > 1 -> "Choose direct notices from one group room."
                        overlappingNotice -> "Choose email or a direct notice for anyone included both ways."
                        !validNotice -> "Choose one eligible direct chat per person."
                        !validGuests && canAddGuests -> "Remove the calendar organizer from the guest list to save."
                        calendar != null && guestAccess?.allowed == false -> "Email guest changes are unavailable for this event."
                        else -> null
                    },
                )
                for (group in groups) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(group.room.title.ifBlank { "Group guests" }, style = MaterialTheme.typography.bodyMedium)
                            Text("${group.seats.count { it.included }} members included", style = MaterialTheme.typography.bodySmall)
                        }
                        TextButton(enabled = !saving, onClick = { reviewingGroup = group.room.id }) { Text("Review") }
                        TextButton(enabled = !saving, onClick = { groups = groups - group }) { Text("Remove") }
                    }
                }
                if (profileId != null && (canAddGuests || canSendNotices)) {
                    TextButton(enabled = !saving, onClick = { addingGroup = true }) { Text("Add group") }
                }
                if ((guestsForSave.isNotEmpty() || edit?.mayNotifyGuests == true) && validGuests) Text("Your calendar service may notify guests when you save.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (directedGroups.isNotEmpty() && validNotice) Text("Review direct notices after the event is saved.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (message.isNotBlank()) CalendarFormError(message)
            }
        }
    }
    if (confirmDiscard) AlertDialog(
        onDismissRequest = { confirmDiscard = false }, title = { Text("Discard changes?") },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Discard") } },
        dismissButton = { TextButton(onClick = { confirmDiscard = false }) { Text("Keep editing") } },
    )
    if (addingGuests) CalendarGuestPicker(api, profileId, guestsForSave.mapTo(mutableSetOf(organizer)) { it.email.lowercase() },
        onAdd = { guests = guests + it }, onDismiss = { addingGuests = false })
    if (addingGroup && profileId != null) CalendarGroupPicker(api, profileId, organizer, groups.mapTo(mutableSetOf()) { it.room.id }, canAddGuests,
        onAdd = { group -> groups = groups + group; addingGroup = false; reviewingGroup = group.room.id },
        onDismiss = { addingGroup = false })
    groups.firstOrNull { it.room.id == reviewingGroup }?.let { group ->
        CalendarGroupMembers(group, organizer,
            allowEmail = canAddGuests,
            allowDirect = canSendNotices && directedGroups.none { it.room.id != group.room.id },
            onChange = { revised -> groups = groups.map { if (it.room.id == revised.room.id) revised else it } },
            onDismiss = { reviewingGroup = null })
    }
    when (input) {
        CalendarInput.StartDate -> CalendarEditorDate(dayStart, onDismiss = { input = null }) { next ->
            dayEnd += next - dayStart
            dayStart = next
        }
        CalendarInput.EndDate -> CalendarEditorDate(dayEnd, onDismiss = { input = null }) { dayEnd = it }
        CalendarInput.StartTime -> CalendarEditorTime(timeStart, onDismiss = { input = null }) {
            timeStart = it
            if (dayStart == dayEnd && timeEnd <= it) {
                timeEnd = (it + 60) % 1440
                if (timeEnd < it) dayEnd += 1
            }
        }
        CalendarInput.EndTime -> CalendarEditorTime(timeEnd, onDismiss = { input = null }) { timeEnd = it }
        null -> Unit
    }
}

private enum class CalendarInput { StartDate, EndDate, StartTime, EndTime }

private fun calendarDraftTime(day: Long, minutes: Int, zone: String, allDay: Boolean): Long? {
    val instant = zoneMillis(day, minutes / 60, minutes % 60, zone)
    if (allDay) return instant
    val loc = zoneParts(instant, zone)
    return instant.takeIf { loc.epochDay == day && loc.hour * 60 + loc.minute == minutes }
}

private fun calendarReminderLabel(minutes: Int): String = when (minutes) {
    0 -> "At start"
    60 -> "1 hour before"
    1440 -> "1 day before"
    else -> "$minutes min before"
}

@Composable
private fun CalendarEditorWhen(label: String, day: Long, minutes: Int, allDay: Boolean, onDate: () -> Unit, onTime: () -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text(label, modifier = Modifier.weight(1f), style = MaterialTheme.typography.bodyMedium)
        val parts = calendarDateParts(day)
        TextButton(onClick = onDate) {
            Text("${CalendarMonths[parts.month - 1].take(3)} ${parts.day}", maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (!allDay) TextButton(onClick = onTime) { Text("${minutes / 60}:${(minutes % 60).toString().padStart(2, '0')}") }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CalendarEditorDate(day: Long, onDismiss: () -> Unit, onSet: (Long) -> Unit) {
    val state = rememberDatePickerState(initialSelectedDateMillis = day * CalendarDayMs)
    DatePickerDialog(onDismissRequest = onDismiss,
        confirmButton = {
            TextButton(onClick = { state.selectedDateMillis?.let { onSet(it / CalendarDayMs) }; onDismiss() }) { Text("Set date") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    ) { DatePicker(state = state) }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CalendarEditorTime(minutes: Int, onDismiss: () -> Unit, onSet: (Int) -> Unit) {
    val state = rememberTimePickerState(initialHour = minutes / 60, initialMinute = minutes % 60, is24Hour = true)
    AlertDialog(onDismissRequest = onDismiss, title = { Text("Time") }, text = { TimeInput(state) },
        confirmButton = {
            TextButton(onClick = { onSet(state.hour * 60 + state.minute); onDismiss() }) { Text("Set time") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

@Composable
private fun CalendarOption(
    label: String, selection: String, options: List<Pair<String, String>>, enabled: Boolean = true,
    placeholder: String = "Choose", onChange: (String) -> Unit,
) {
    val current = options.firstOrNull { it.first == selection }?.second ?: placeholder
    CalendarOptionMenu(label, current, enabled && options.isNotEmpty(), onChange) { select ->
        for ((key, text) in options) {
            DropdownMenuItem(text = { Text(text) }, onClick = { select(key) },
                trailingIcon = if (key == selection) ({ Icon(Glyphs.Check, contentDescription = "Selected") }) else null)
        }
    }
}

@Composable
private fun CalendarWritableOption(selection: String, calendars: List<WorkspaceCalendar>, onChange: (String) -> Unit) {
    val groups = remember(calendars) { calendarAccountGroups(calendars) }
    val selected = calendars.firstOrNull { it.id == selection }
    val account = groups.firstOrNull { group -> group.calendars.any { it.id == selection } }
    CalendarOptionMenu(
        "Calendar", selected?.label?.ifBlank { "Calendar" } ?: "Choose", calendars.isNotEmpty(),
        onChange, selected, account?.label,
    ) { select ->
        for ((name, choices) in groups) {
            CalendarAccountHeading(name, Modifier.padding(start = 12.dp, end = 12.dp, top = 10.dp, bottom = 2.dp))
            for (calendar in choices) {
                DropdownMenuItem(
                    text = { Text(calendar.label.ifBlank { "Calendar" }) },
                    onClick = { select(calendar.id) },
                    leadingIcon = { CalendarColorDot(calendar) },
                    trailingIcon = if (calendar.id == selection) ({ Icon(Glyphs.Check, contentDescription = "Selected") }) else null,
                )
            }
        }
    }
}

@Composable
private fun CalendarOptionMenu(
    label: String,
    current: String,
    enabled: Boolean,
    onChange: (String) -> Unit,
    calendar: WorkspaceCalendar? = null,
    account: String? = null,
    content: @Composable ColumnScope.((String) -> Unit) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().clip(MaterialTheme.shapes.small)
            .clickable(enabled = enabled) { open = true }.padding(vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (calendar != null) CalendarColorDot(calendar)
                    Text(current, style = MaterialTheme.typography.bodyLarge, maxLines = 2, overflow = TextOverflow.Ellipsis)
                }
                if (account != null) Text(account, style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Spacer(Modifier.size(8.dp))
            Icon(Glyphs.ArrowDown, contentDescription = null, modifier = Modifier.size(16.dp))
        }
        DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
            content { key ->
                open = false
                onChange(key)
            }
        }
    }
}

@Composable
private fun CalendarFormError(message: String) {
    Text(message, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
}
