package io.most.shared

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

@Composable
fun CalendarScreen(api: Api, profileId: String?, query: String?) {
    val access by CalendarHook.access.collectAsState()
    if (access != CalendarAccess.On) {
        if (access == CalendarAccess.NotGranted) PhoneCalendarCard(Modifier.padding(top = 12.dp))
        else CalendarMessage("Phone calendar is unavailable")
        return
    }
    var workspace by remember(api, profileId) { mutableStateOf<CalendarWorkspace?>(null) }
    var settingsError by remember(api, profileId) { mutableStateOf<String?>(null) }
    var settingsRetry by remember { mutableIntStateOf(0) }
    val configLock = remember(api, profileId) { Mutex() }
    val calendarState = rememberSaveableStateHolder()
    LaunchedEffect(api, profileId, settingsRetry) {
        suspend fun load() = configLock.withLock {
            try {
                workspace = api.calendarWorkspace(profileId)
                settingsError = null
            } catch (e: Exception) {
                e.rethrowCancellation()
                settingsError = "Calendars could not be loaded"
            }
        }
        coroutineScope {
            launch {
                api.client.events.filter { it.type() in CalendarSettingsEvents }.collect { load() }
            }
            load()
        }
    }
    val settings = workspace
    if (settings == null) {
        if (settingsError != null) CalendarMessage(settingsError.orEmpty(), onRetry = { settingsRetry++ })
        else LinearProgressIndicator(Modifier.fillMaxWidth())
        return
    }
    calendarState.SaveableStateProvider("calendar-browse") {
        CalendarWorkspaceContent(api, settings, query, onCalendarChange = { id, shown ->
            configLock.withLock {
                api.setCalendarWorkspaceCalendar(profileId, id, shown).also { workspace = it }
            }
        })
    }
}

private val CalendarSettingsEvents = setOf("calendar.workspace_changed", "profiles.changed")

@Composable
internal fun CalendarWorkspaceContent(
    api: Api,
    settings: CalendarWorkspace,
    query: String?,
    onCalendarChange: suspend (String, Boolean?) -> CalendarWorkspace,
) {
    val zone = localZoneId()
    val now = MinuteClock.now
    val today = calendarDay(now, zone)
    var day by rememberSaveable { mutableLongStateOf(today) }
    var viewName by rememberSaveable { mutableStateOf(CalendarView.Schedule.name) }
    val view = CalendarView.valueOf(viewName)
    var pickerMonth by remember { mutableStateOf<Long?>(null) }
    var showCalendars by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }
    var selected by remember { mutableStateOf<CalendarOccurrence?>(null) }
    val changeVersion by CalendarHook.changed.collectAsState()
    var retry by remember { mutableIntStateOf(0) }
    val calendars = settings.calendars.associateBy { it.id }
    val visible = settings.shown.mapTo(mutableSetOf()) { it.id }
    val dates = calendarViewDates(view, day)
    val searchRange = today - 365..today + 365
    val loadRange = if (query != null) searchRange else dates
    val shouldRead = query == null || query.isNotBlank()
    val read by produceState(CalendarLoad(), visible, loadRange, shouldRead, changeVersion, zone, retry) {
        value = CalendarLoad()
        if (!shouldRead || visible.isEmpty()) {
            value = CalendarLoad(emptyList())
        } else {
            value = try {
                CalendarLoad(CalendarHook.occurrences?.invoke(
                    visible, zoneMillis(loadRange.first, 0, 0, zone), zoneMillis(loadRange.last + 1, 0, 0, zone), zone,
                ).orEmpty())
            } catch (e: Exception) {
                e.rethrowCancellation()
                CalendarLoad(failed = true)
            }
        }
    }
    val results by produceState(emptyList<CalendarOccurrence>(), query, read.events) {
        value = emptyList()
        if (!query.isNullOrBlank()) {
            delay(170)
            value = read.events.orEmpty().filter { calendarMatch(it, query) }
        }
    }
    Box(Modifier.fillMaxSize()) {
        Column(Modifier.fillMaxSize()) {
            if (query == null) {
                CalendarToolbar(
                    view, day, dates,
                    onView = { viewName = it.name },
                    onPicker = { pickerMonth = calendarMonthStart(day) },
                    onToday = { day = today },
                    onMove = { by ->
                        day = when (view) {
                            CalendarView.Month -> calendarShiftMonth(day, by)
                            CalendarView.Week -> day + 7 * by
                            CalendarView.ThreeDays -> day + 3 * by
                            CalendarView.Day -> day + by
                            CalendarView.Schedule -> day + 28 * by
                        }
                    },
                    onCalendars = { showCalendars = true },
                )
            }
            val open: (CalendarOccurrence) -> Unit = { selected = it }
            when {
                query != null && query.isBlank() -> CalendarMessage("Search calendar events")
                read.failed -> CalendarMessage("Events could not be loaded", onRetry = { retry++ })
                read.events == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                query != null -> CalendarAgenda(results, zone, today, now, onOpen = open, calendars = calendars, searching = true)
                visible.isEmpty() -> CalendarMessage(
                    if (calendars.isEmpty()) "No calendars in this profile" else "No calendars are visible",
                    retryLabel = "Show calendars",
                    onRetry = if (calendars.isNotEmpty()) ({ showCalendars = true }) else null,
                )
                view == CalendarView.Month -> CalendarMonth(dates, day, today, read.events.orEmpty(), calendars, zone,
                    onChooseDay = { day = it; viewName = CalendarView.Day.name }, onOpenEvent = open)
                view == CalendarView.Schedule -> CalendarAgenda(read.events.orEmpty(), zone, dates.first, now,
                    onOpen = open, calendars = calendars)
                else -> CalendarTimeGrid(dates, today, now, zone, read.events.orEmpty(), calendars, open)
            }
        }
        if (query == null && settings.writable.isNotEmpty()) {
            ExtendedFloatingActionButton(
                onClick = { editing = true },
                icon = { Icon(Glyphs.Add, contentDescription = null) },
                text = { Text("New event") },
                modifier = Modifier.align(Alignment.BottomEnd).padding(16.dp),
            )
        }
    }
    val picker = pickerMonth
    if (picker != null) {
        val markers by produceState(emptyList<CalendarOccurrence>(), picker, visible, changeVersion) {
            val range = calendarViewDates(CalendarView.Month, picker)
            value = try {
                CalendarHook.occurrences?.invoke(
                    visible, zoneMillis(range.first, 0, 0, zone), zoneMillis(range.last + 1, 0, 0, zone), zone,
                ).orEmpty()
            } catch (e: Exception) {
                e.rethrowCancellation()
                emptyList()
            }
        }
        CalendarDatePicker(
            displayedMonth = picker, day = day, today = today, zone = zone, events = markers, calendars = calendars,
            onMonth = { pickerMonth = it }, onChoose = { day = it; pickerMonth = null },
            onDismiss = { pickerMonth = null },
        )
    }
    if (showCalendars) CalendarChooser(settings, onCalendarChange, onDismiss = { showCalendars = false })
    if (editing) CalendarEditor(settings, day, today, zone, onDismiss = { editing = false })
    selected?.let { event ->
        CalendarDetails(api, event, calendars[event.calendarId], zone, onDismiss = { selected = null })
    }
}

private data class CalendarLoad(val events: List<CalendarOccurrence>? = null, val failed: Boolean = false)

@Composable
internal fun CalendarMessage(message: String, retryLabel: String = "Retry", onRetry: (() -> Unit)? = null) {
    Column(Modifier.fillMaxSize().padding(horizontal = 20.dp), horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center) {
        Text(message, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (onRetry != null) TextButton(onClick = onRetry) { Text(retryLabel) }
    }
}

@Composable
private fun CalendarToolbar(
    view: CalendarView, day: Long, dates: LongRange,
    onView: (CalendarView) -> Unit, onPicker: () -> Unit, onToday: () -> Unit, onMove: (Int) -> Unit,
    onCalendars: () -> Unit,
) {
    val open = rememberUrlOpener {}
    var menu by remember { mutableStateOf(false) }
    val heading = when (view) {
        CalendarView.Day -> calendarDateParts(day).let {
            "${CalendarWeekdays[it.weekday - 1].take(3)}, ${CalendarMonths[it.month - 1].take(3)} ${it.day}"
        }
        CalendarView.Week, CalendarView.ThreeDays -> {
            val start = calendarDateParts(dates.first)
            val end = calendarDateParts(dates.last)
            val firstMonth = CalendarMonths[start.month - 1].take(3)
            val lastMonth = CalendarMonths[end.month - 1].take(3)
            if (start.month == end.month) "$firstMonth ${start.day}–${end.day}"
            else "$firstMonth ${start.day} – $lastMonth ${end.day}"
        }
        else -> calendarMonthHeading(day)
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        CalendarArrow(false, "Previous ${view.label.lowercase()}") { onMove(-1) }
        TextButton(onClick = onPicker, modifier = Modifier.weight(1f)) {
            Text(heading, style = MaterialTheme.typography.titleLarge, maxLines = 1, overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false))
            Icon(Glyphs.ArrowDown, contentDescription = "Choose date", modifier = Modifier.padding(start = 4.dp).size(15.dp))
        }
        CalendarArrow(true, "Next ${view.label.lowercase()}") { onMove(1) }
        OutlinedButton(onClick = onToday) { Text("Today") }
        Box {
            IconButton(onClick = { menu = true }) { Icon(Glyphs.More, contentDescription = "Calendar options") }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                DropdownMenuItem(text = { Text("Calendars") }, onClick = { menu = false; onCalendars() })
                DropdownMenuItem(text = { Text("Open Google Tasks") }, onClick = {
                    menu = false
                    open("https://tasks.google.com/")
                })
            }
        }
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        for (choice in CalendarView.entries) {
            val selected = choice == view
            val palette = MaterialTheme.colorScheme
            Surface(
                selected = selected,
                onClick = { onView(choice) },
                modifier = Modifier.weight(1f),
                shape = RoundedCornerShape(8.dp),
                color = if (selected) palette.secondaryContainer else Color.Transparent,
                contentColor = if (selected) palette.onSecondaryContainer else palette.onSurfaceVariant,
                border = BorderStroke(1.dp, if (selected) palette.secondaryContainer else palette.outlineVariant),
            ) {
                Box(Modifier.padding(horizontal = 2.dp, vertical = 7.dp), contentAlignment = Alignment.Center) {
                    Text(choice.label, style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

@Composable
internal fun CalendarArrow(forward: Boolean, description: String, onClick: () -> Unit) {
    IconButton(onClick = onClick, modifier = Modifier.size(36.dp)) {
        Icon(Glyphs.ArrowDown, contentDescription = description,
            modifier = Modifier.size(18.dp).graphicsLayer { rotationZ = if (forward) -90f else 90f })
    }
}

@Composable
internal fun calendarColor(calendar: WorkspaceCalendar?): Color =
    calendar?.color?.takeIf { it != 0L }?.let { Color(0xff000000 or (it and 0xffffff)) } ?: MaterialTheme.colorScheme.primary

@Composable
internal fun CalendarDayLabel(day: Long, today: Long, selected: Boolean = false, modifier: Modifier = Modifier) {
    val highlighted = today == day || selected
    Box(modifier.size(25.dp).clip(CircleShape).background(
        if (highlighted) MaterialTheme.colorScheme.primary else Color.Transparent
    ), contentAlignment = Alignment.Center) {
        Text(calendarDateParts(day).day.toString(), style = MaterialTheme.typography.labelMedium,
            color = if (highlighted) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface,
            fontWeight = if (highlighted) FontWeight.Bold else FontWeight.Medium)
    }
}
