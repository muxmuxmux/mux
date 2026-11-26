package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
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
internal fun CalendarDetails(api: Api, event: CalendarOccurrence, calendar: WorkspaceCalendar?, zone: String, onDismiss: () -> Unit) {
    val open = rememberUrlOpener {}
    val details by produceState<CalendarOccurrenceDetails?>(null, event.eventId) {
        value = try { CalendarHook.details?.invoke(event.eventId) } catch (e: Exception) {
            e.rethrowCancellation()
            null
        }
    }
    val link = remember(event.location, event.description) { calendarMeetingLink(event.location, event.description) }
    val first = calendarDay(event.start, zone)
    val last = calendarDay(event.effectiveEnd - 1, zone)
    val date = calendarDayHeading(first) + if (last != first) " – ${calendarDayHeading(last)}" else ""
    AlertDialog(onDismissRequest = onDismiss, title = { Text(event.label) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    CalendarColorDot(calendar)
                    Text(calendar?.label.orEmpty(), style = MaterialTheme.typography.labelLarge)
                }
                Text(date, fontWeight = FontWeight.SemiBold)
                Text(if (event.allDay) "All day" else "${calendarTimeLabel(event.start, zone)}–${calendarTimeLabel(event.effectiveEnd, zone)}")
                if (!event.allDay && event.zone.isNotBlank() && event.zone != zone) {
                    Text("Time zone · ${event.zone}", style = MaterialTheme.typography.labelMedium)
                }
                if (event.cancelled) CalendarFormError("Cancelled")
                if (event.location.isNotBlank() && event.location != link?.second) {
                    CalendarDetailLine("Location", event.location)
                }
                if (event.organizer.isNotBlank()) CalendarDetailLine("Organizer", event.organizer)
                details?.let {
                    if (it.attendees.isNotEmpty()) CalendarDetailLine("Attendees", it.attendees.joinToString("\n") { person ->
                        val name = person.name.ifBlank { person.email }
                        val status = when (person.status) {
                            "accepted" -> "Going"
                            "declined" -> "Declined"
                            "tentative" -> "Maybe"
                            else -> ""
                        }
                        if (status.isNotBlank()) "$name · $status" else name
                    })
                    if (it.reminders.isNotEmpty()) CalendarDetailLine("Alerts", it.reminders.joinToString(", ", transform = ::calendarReminderLabel))
                }
                if (event.description.isNotBlank()) CalendarDetailLine("Description", event.description)
                MatchedCalendarInvitation(api, event)
                if (!event.cancelled && link != null) TextButton(onClick = { open(link.second) }) { Text(joinLabel(link.first)) }
                CalendarHook.openEvent?.let { launch ->
                    TextButton(onClick = { launch(event.eventId, event.start, event.end) }) { Text("Open in calendar") }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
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
private fun CalendarColorDot(calendar: WorkspaceCalendar?) {
    Box(Modifier.size(9.dp).clip(CircleShape).background(calendarColor(calendar)))
}

@Composable
private fun CalendarAccountHeading(account: String, modifier: Modifier) {
    Text(account, modifier = modifier, style = MaterialTheme.typography.titleSmall, maxLines = 2,
        overflow = TextOverflow.Ellipsis)
}

@Composable
internal fun CalendarEditor(
    api: Api, profileId: String?, settings: CalendarWorkspace, date: Long, today: Long, zone: String, onDismiss: () -> Unit,
) {
    val writable = settings.writable
    val scope = rememberCoroutineScope()
    var calendarId by rememberSaveable { mutableStateOf(settings.defaultId) }
    val calendar = writable.firstOrNull { it.id == calendarId }
    var guests by rememberSaveable(stateSaver = jsonSaver(ListSerializer(CalendarGuest.serializer()))) {
        mutableStateOf(emptyList())
    }
    var addingGuests by remember { mutableStateOf(false) }
    val guestAccess by produceState<CalendarGuestAccess?>(null, calendar) {
        value = null
        if (calendar != null) value = try {
            CalendarHook.guestAccess?.invoke(calendar) ?: CalendarGuestAccess(false)
        } catch (e: Exception) {
            e.rethrowCancellation()
            CalendarGuestAccess(false)
        }
    }
    val canAddGuests = guestAccess?.allowed == true
    val organizer = guestAccess?.owner.orEmpty().lowercase()
    val validGuests = guests.isEmpty() || (canAddGuests && guests.none { it.email.lowercase() == organizer })
    var summary by rememberSaveable { mutableStateOf("") }
    var location by rememberSaveable { mutableStateOf("") }
    var description by rememberSaveable { mutableStateOf("") }
    var allDay by rememberSaveable { mutableStateOf(false) }
    val initialStart = if (date == today) minOf(22, zoneParts(nowMillis(), zone).hour + 1) * 60 else 9 * 60
    var dayStart by rememberSaveable { mutableLongStateOf(date) }
    var dayEnd by rememberSaveable { mutableLongStateOf(date) }
    var timeStart by rememberSaveable { mutableIntStateOf(initialStart) }
    var timeEnd by rememberSaveable { mutableIntStateOf(initialStart + 60) }
    var reminder by rememberSaveable { mutableIntStateOf(-1) }
    var input by remember { mutableStateOf<CalendarInput?>(null) }
    var saving by remember { mutableStateOf(false) }
    var message by remember { mutableStateOf("") }

    fun save() {
        if (saving || calendar == null || !validGuests) return
        val start = calendarDraftTime(dayStart, if (allDay) 0 else timeStart, zone, allDay)
        val finish = calendarDraftTime(if (allDay) dayEnd + 1 else dayEnd, if (allDay) 0 else timeEnd, zone, allDay)
        if (start == null || finish == null) {
            message = "Choose a time that exists on this date"
            return
        }
        if (finish <= start) {
            message = "The event must end after it starts"
            return
        }
        val write = CalendarHook.write ?: return
        val draft = CalendarDraft(
            calendar.id, summary, start, finish, zone, allDay, location, description, reminder.takeIf { it >= 0 },
            calendar.accountName, calendar.accountType, guests,
        )
        saving = true
        message = ""
        scope.launch {
            try {
                if (!CalendarHook.allowWriting()) {
                    message = "Allow calendar editing in Android to save this event"
                } else {
                    write(draft)
                    onDismiss()
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                message = "Could not save the event. Check that the calendar still allows editing and alerts."
            } finally {
                saving = false
            }
        }
    }
    AlertDialog(onDismissRequest = { if (!saving) onDismiss() }, title = { Text("New event") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(summary, { summary = it }, label = { Text("Title") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                CalendarWritableOption(calendarId, writable, onChange = { calendarId = it })
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text("All day", modifier = Modifier.weight(1f))
                    Switch(allDay, { allDay = it })
                }
                CalendarEditorWhen("Starts", dayStart, timeStart, allDay,
                    onDate = { input = CalendarInput.StartDate }, onTime = { input = CalendarInput.StartTime })
                CalendarEditorWhen("Ends", dayEnd, timeEnd, allDay,
                    onDate = { input = CalendarInput.EndDate }, onTime = { input = CalendarInput.EndTime })
                OutlinedTextField(location, { location = it }, label = { Text("Location") }, singleLine = true, modifier = Modifier.fillMaxWidth())
                OutlinedTextField(description, { description = it }, label = { Text("Description") }, maxLines = 4, modifier = Modifier.fillMaxWidth())
                CalendarOption("Alert", reminder.toString(), listOf(-1, 0, 5, 10, 15, 30, 60, 1440).map {
                    it.toString() to if (it < 0) "None" else calendarReminderLabel(it)
                }, onChange = { reminder = it.toInt() })
                CalendarGuestList(
                    guests, onAdd = if (canAddGuests && !saving) ({ addingGuests = true }) else null,
                    onRemove = if (!saving) ({ guest -> guests = guests - guest }) else null,
                    unavailable = if (calendar != null && guestAccess?.allowed == false) "This calendar does not support adding guests."
                    else if (!validGuests && canAddGuests) "Remove the calendar organizer from the guest list to save." else null,
                )
                if (guests.isNotEmpty() && validGuests) Text("Your calendar service may notify guests when you save.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                if (message.isNotBlank()) CalendarFormError(message)
            }
        },
        confirmButton = {
            Button(onClick = ::save, enabled = !saving && summary.isNotBlank() && calendar != null && validGuests) {
                Text(if (saving) "Saving…" else "Save")
            }
        },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !saving) { Text("Cancel") } },
    )
    if (addingGuests) CalendarGuestPicker(api, profileId, guests.mapTo(mutableSetOf(organizer)) { it.email.lowercase() },
        onAdd = { guests = guests + it }, onDismiss = { addingGuests = false })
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
private fun CalendarOption(label: String, selection: String, options: List<Pair<String, String>>, enabled: Boolean = true, onChange: (String) -> Unit) {
    val current = options.firstOrNull { it.first == selection }?.second ?: "Choose"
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
