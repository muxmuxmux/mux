package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FloatingActionButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.builtins.nullable

@Composable
internal fun CalendarScreen(
    api: Api, profileId: String?, query: String?, view: CalendarView, onView: (CalendarView) -> Unit,
    header: CalendarHeadingActions,
    initialDay: Long? = null,
) {
    val access by CalendarHook.access.collectAsState()
    var workspace by remember(api, profileId) { mutableStateOf<CalendarWorkspace?>(null) }
    var settingsError by remember(api, profileId) { mutableStateOf<String?>(null) }
    var settingsRetry by remember { mutableIntStateOf(0) }
    var subscriptionVersion by remember(api, profileId) { mutableIntStateOf(0) }
    val configLock = remember(api, profileId) { Mutex() }
    val calendarState = rememberSaveableStateHolder()
    LaunchedEffect(api, profileId, access, settingsRetry) {
        suspend fun load() = configLock.withLock {
            try {
                workspace = api.calendarWorkspace(profileId)
                settingsError = null
                subscriptionVersion++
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
        val permitted = remember(settings, access) { settings.forCalendarAccess(access == CalendarAccess.On) }
        CalendarWorkspaceContent(api, profileId, permitted, query, view, onView, initialDay,
            requestPhoneAccess = access == CalendarAccess.NotGranted, subscriptionVersion = subscriptionVersion,
            header = header,
            onCalendarChange = { id, shown ->
                configLock.withLock {
                    api.setCalendarWorkspaceCalendar(profileId, id, shown).also { workspace = it; subscriptionVersion++ }
                }
            },
            onSubscriptionChange = { action ->
                configLock.withLock {
                    api.changeCalendarSubscription(profileId, action).also { workspace = it; subscriptionVersion++ }
                }
            })
    }
}

internal val CalendarSettingsEvents = setOf("calendar.workspace_changed", "profiles.changed")

@Composable
internal fun CalendarWorkspaceContent(
    api: Api,
    profileId: String?,
    settings: CalendarWorkspace,
    query: String?,
    view: CalendarView,
    onView: (CalendarView) -> Unit,
    initialDay: Long? = null,
    requestPhoneAccess: Boolean,
    subscriptionVersion: Int,
    onCalendarChange: suspend (String, Boolean?) -> CalendarWorkspace,
    onSubscriptionChange: suspend (CalendarSubscriptionAction) -> CalendarWorkspace,
    header: CalendarHeadingActions,
) {
    val active = LocalScreenActive.current
    val zone = localZoneId()
    val now = MinuteClock.now
    val today = calendarDay(now, zone)
    var day by rememberSaveable { mutableLongStateOf(initialDay ?: today) }
    var pickerMonth by remember { mutableStateOf<Long?>(null) }
    var showCalendars by remember { mutableStateOf(false) }
    val headingAction = header.pending
    LaunchedEffect(headingAction) {
        when (headingAction) {
            CalendarHeadingAction.ChooseDate -> pickerMonth = calendarMonthStart(day)
            CalendarHeadingAction.ManageCalendars -> showCalendars = true
            null -> return@LaunchedEffect
        }
        header.pending = null
    }
    val editor = LocalCalendarEventEditor.current
    val openEvent = LocalCalendarOpenEvent.current
    val changeVersion by CalendarHook.changed.collectAsState()
    var retry by remember { mutableIntStateOf(0) }
    var deliveryVersion by remember(api, profileId) { mutableIntStateOf(0) }
    LaunchedEffect(api, profileId, active) {
        if (!active) return@LaunchedEffect
        api.client.events.filter { it.type() == TrackingChangedEvent }.collect { deliveryVersion++ }
    }
    val calendars = settings.calendars.associateBy { it.id }
    val sources = settings.calendarSourceIds()
    val dates = calendarViewDates(view, day)
    val heading = calendarHeadingText(view, day, dates)
    SideEffect { header.dateLabel = heading }
    val showNewEvent = settings.writable.isNotEmpty() && editor != null
    val draftState = key(profileId, view, dates, zone, query, showNewEvent) {
        rememberSaveable(stateSaver = jsonSaver(CalendarGridDraft.serializer().nullable)) {
            mutableStateOf<CalendarGridDraft?>(null)
        }
    }
    var gridDraft by draftState
    fun expandGridDraft() {
        val draft = gridDraft ?: return
        val openEditor = editor?.takeIf { showNewEvent } ?: return
        gridDraft = null
        openEditor(calendarEventForm(profileId, settings, draft.day, zone, gridDraft = draft))
    }
    PlatformBackHandler(enabled = LocalScreenActive.current && gridDraft != null) { gridDraft = null }

    val move = key(api, profileId, view, dates, query, zone) {
        val scope = rememberCoroutineScope()
        remember {
            CalendarMoveState(
                scope,
                editOptions = { event, calendar -> CalendarHook.editOptions?.invoke(event, calendar, zone).orEmpty() },
                resolveCalendar = { original ->
                    api.calendarWorkspace(profileId).writable.singleOrNull {
                        it.id == original.id && it.accountId == original.accountId &&
                            it.accountName == original.accountName && it.accountType == original.accountType
                    }
                },
                allowWriting = { CalendarHook.allowWriting() },
                write = { draft ->
                    val save = CalendarHook.write ?: throw CalendarWriteProblem("Calendar editing is unavailable.")
                    save(draft)
                },
            )
        }
    }
    val searchRange = today - 365..today + 365
    val loadRange = if (query != null) searchRange else dates
    val shouldRead = query == null || query.isNotBlank()
    suspend fun load(range: LongRange): CalendarSourceRead {
        val from = zoneMillis(range.first, 0, 0, zone)
        val to = zoneMillis(range.last + 1, 0, 0, zone)
        return readCalendarSources(sources,
            phone = { CalendarHook.occurrences?.invoke(it, from, to, zone) ?: error("Phone calendar unavailable") },
            subscriptions = { api.calendarSubscriptionOccurrences(profileId, it, from, to, zone) },
            deliveries = { api.calendarDeliveryEstimates(profileId, from, to, zone) },
        )
    }
    val phoneVersion = changeVersion.takeIf { sources.phone.isNotEmpty() }
    val linkedVersion = subscriptionVersion.takeIf { sources.subscriptions.isNotEmpty() }
    val read by key(api, profileId, sources, loadRange, shouldRead) {
        produceState(
            CalendarSourceRead(null), active, phoneVersion, linkedVersion, zone, retry, deliveryVersion,
        ) {
            if (active) value = if (!shouldRead) CalendarSourceRead(emptyList()) else load(loadRange)
        }
    }
    val events = remember(read.events, now) { read.events.orEmpty().filter { !it.isDelivery || it.effectiveEnd > now } }
    // Null while a search waits or runs, which is not the same as finding nothing.
    val results by produceState<List<CalendarOccurrence>?>(null, query, events) {
        value = null
        if (!query.isNullOrBlank()) {
            delay(170)
            value = events.filter { calendarMatch(it, query) }
        }
    }
    BoxWithConstraints(Modifier.fillMaxSize().imePadding()) {
        val liftNewEvent = showNewEvent && maxWidth < CalendarControlsSingleRowWidth
        val assistantPage = muxAICalendarPage(day, heading)
        ReportMuxPageSelection(assistantPage.takeIf { query == null && gridDraft == null })
        val controlInset = if (liftNewEvent) CalendarBrowseBottomSpacing + CalendarNewEventLift else CalendarBrowseBottomSpacing
        val bottomSpacing = controlInset
        Column(Modifier.fillMaxSize()) {
            val open: (CalendarOccurrence) -> Unit = { event ->
                if (event.isDelivery) openEvent?.invoke(CalendarEventReference.Delivery(event.deliveryId))
                else calendars[event.calendarId]?.let { calendar ->
                    openEvent?.invoke(CalendarEventReference.Occurrence(event, calendar.accountId, zone))
                }
            }
            if (read.failed && read.events != null) {
                Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text("Some calendar items could not be loaded.", modifier = Modifier.weight(1f),
                        style = MaterialTheme.typography.bodySmall)
                    TextButton(onClick = { retry++ }) { Text("Retry") }
                }
            }
            when {
                query != null && query.isBlank() -> CalendarMessage("Search Calendar")
                read.failed && read.events == null -> CalendarMessage("Calendar items could not be loaded", onRetry = { retry++ })
                read.events == null -> LinearProgressIndicator(Modifier.fillMaxWidth())
                query != null -> {
                    val found = results
                    if (found == null) LinearProgressIndicator(Modifier.fillMaxWidth())
                    else CalendarAgenda(api, found, zone, today, now, onOpen = open, calendars = calendars, searching = true)
                }
                sources.isEmpty && events.isEmpty() -> {
                    if (requestPhoneAccess) PhoneCalendarCard(Modifier.padding(top = 12.dp))
                    CalendarMessage(
                        if (calendars.isEmpty()) "No calendars in this profile" else "No calendars are visible",
                        retryLabel = "Manage calendars", onRetry = { showCalendars = true })
                }
                view == CalendarView.Month -> CalendarMonth(dates, day, today, events, calendars, zone,
                    onChooseDay = { day = it; onView(CalendarView.Day) }, onOpenEvent = open,
                    bottomSpacing = bottomSpacing, move = move)
                view == CalendarView.Schedule -> CalendarAgenda(api, events, zone, dates.first, now,
                    onOpen = open, calendars = calendars, bottomSpacing = bottomSpacing)
                else -> CalendarTimeGrid(
                    dates, today, now, zone, events, calendars, open, bottomSpacing, move,
                    draft = gridDraft,
                    onDraft = if (showNewEvent) ({ gridDraft = it }) else null,
                    onExpandDraft = ::expandGridDraft,
                )
            }
        }
        val draft = gridDraft
        if (draft != null && read.events != null) {
            CalendarGridDraftPeek(draft, zone, onExpand = ::expandGridDraft, onClose = { gridDraft = null },
                modifier = Modifier.align(Alignment.BottomCenter))
        } else if (query == null) {
            CalendarBrowseControls(
                view = view,
                onToday = { day = today },
                onMove = { day = calendarNavigationDay(view, day, it) },
                onNewEvent = if (showNewEvent) ({ editor?.invoke(calendarEventForm(profileId, settings, day, zone)) }) else null,
                liftNewEvent = liftNewEvent,
                modifier = Modifier.align(Alignment.BottomCenter),
            )
        }
    }
    CalendarMoveDialog(move, zone)
    val picker = pickerMonth
    if (picker != null) {
        val markers by produceState(emptyList<CalendarOccurrence>(), api, profileId, picker, sources, phoneVersion, linkedVersion, zone, deliveryVersion) {
            value = load(calendarViewDates(CalendarView.Month, picker)).events.orEmpty()
        }
        CalendarDatePicker(
            displayedMonth = picker, day = day, today = today, zone = zone, events = markers, calendars = calendars,
            onMonth = { pickerMonth = it }, onChoose = { day = it; pickerMonth = null },
            onDismiss = { pickerMonth = null },
        )
    }
    if (showCalendars) CalendarChooser(settings, onCalendarChange, onSubscriptionChange, requestPhoneAccess,
        onDismiss = { showCalendars = false })

}

@Composable
internal fun CalendarMessage(message: String, retryLabel: String = "Retry", onRetry: (() -> Unit)? = null) {
    Column(Modifier.fillMaxSize().padding(horizontal = 20.dp), horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center) {
        Text(message, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (onRetry != null) TextButton(onClick = onRetry) { Text(retryLabel) }
    }
}

private fun calendarHeadingText(view: CalendarView, day: Long, dates: LongRange): String =
    when (view) {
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
internal enum class CalendarHeadingAction { ChooseDate, ManageCalendars }

internal class CalendarHeadingActions {
    var pending by mutableStateOf<CalendarHeadingAction?>(null)
    var dateLabel by mutableStateOf("")
}

@Composable
internal fun CalendarHeadingTitle(dateLabel: String, title: @Composable () -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        title()
        if (dateLabel.isNotBlank()) Text(dateLabel,
            modifier = Modifier.weight(1f, fill = false).padding(start = 10.dp), maxLines = 1, overflow = TextOverflow.Ellipsis,
            style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
internal fun CalendarHeadingMenu(
    view: CalendarView, onView: (CalendarView) -> Unit,
    onPicker: () -> Unit, onCalendars: () -> Unit,
    button: @Composable (open: () -> Unit) -> Unit = { open ->
        IconButton(onClick = open) { Icon(Glyphs.More, contentDescription = "Calendar options") }
    },
    extraItems: @Composable (close: () -> Unit) -> Unit = {},
) {
    val open = rememberUrlOpener {}
    var expanded by remember { mutableStateOf(false) }
    Box {
        button { expanded = true }
        val close = { expanded = false }
        DropdownMenu(expanded = expanded, onDismissRequest = close) {
            for (choice in CalendarView.entries) {
                DropdownMenuItem(
                    text = { Text(choice.label) },
                    modifier = Modifier.semantics { selected = choice == view },
                    onClick = { close(); onView(choice) },
                )
            }
            HorizontalDivider()
            DropdownMenuItem(text = { Text("Choose date") }, onClick = { close(); onPicker() })
            DropdownMenuItem(text = { Text("Calendars") }, onClick = { close(); onCalendars() })
            DropdownMenuItem(text = { Text("Open Google Tasks") }, onClick = {
                close()
                open("https://tasks.google.com/")
            })
            extraItems(close)
        }
    }
}

internal val CalendarBrowseBottomSpacing = 84.dp
private val CalendarControlMargin = 16.dp
private val CalendarControlGap = 8.dp
private val CalendarArrowSize = 48.dp
private val CalendarTodayWidth = 72.dp
private val CalendarNewEventSize = 56.dp
private val CalendarNewEventLift = CalendarArrowSize + CalendarControlGap
private val CalendarControlsSingleRowWidth = CalendarArrowSize * 2 + CalendarTodayWidth +
    (CalendarNewEventSize + CalendarControlMargin + CalendarControlGap) * 2

@Composable
internal fun CalendarBrowseControls(
    view: CalendarView,
    onToday: () -> Unit,
    onMove: (Int) -> Unit,
    onNewEvent: (() -> Unit)?,
    liftNewEvent: Boolean,
    modifier: Modifier = Modifier,
) {
    val period = when (view) {
        CalendarView.ThreeDays -> "three days"
        CalendarView.Schedule -> "schedule period"
        else -> view.label.lowercase()
    }
    Box(modifier.fillMaxWidth()) {
        Surface(
            modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = CalendarControlMargin),
            color = MaterialTheme.colorScheme.surfaceContainerHigh,
            shape = CircleShape,
            shadowElevation = 4.dp,
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                CalendarArrow(false, "Previous $period", size = CalendarArrowSize) { onMove(-1) }
                TextButton(
                    onClick = onToday,
                    modifier = Modifier.size(width = CalendarTodayWidth, height = CalendarArrowSize),
                    contentPadding = PaddingValues(horizontal = 4.dp),
                ) { Text("Today", maxLines = 1, overflow = TextOverflow.Ellipsis) }
                CalendarArrow(true, "Next $period", size = CalendarArrowSize) { onMove(1) }
            }
        }
        if (onNewEvent != null) FloatingActionButton(
            onClick = onNewEvent,
            modifier = Modifier.align(Alignment.BottomEnd).padding(
                end = CalendarControlMargin,
                bottom = CalendarControlMargin + if (liftNewEvent) CalendarNewEventLift else 0.dp,
            ).size(CalendarNewEventSize),
        ) {
            Icon(Glyphs.Add, contentDescription = "New event", modifier = Modifier.size(24.dp))
        }
    }
}

@Composable
internal fun CalendarArrow(forward: Boolean, description: String, size: Dp = 36.dp, onClick: () -> Unit) {
    IconButton(onClick = onClick, modifier = Modifier.size(size)) {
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

@OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
@Composable
internal fun ProfileCalendarDate(api: Api, profileId: String?, day: Long, onBack: () -> Unit) {
    var view by rememberSaveable { mutableStateOf(CalendarView.Day) }
    val header = remember(profileId, day) { CalendarHeadingActions() }
    androidx.compose.material3.Scaffold(topBar = {
        androidx.compose.material3.TopAppBar(
            title = { CalendarHeadingTitle(header.dateLabel) { Text("Calendar") } },
            navigationIcon = { BackIconButton(onBack) },
            actions = {
                CalendarHeadingMenu(view, { view = it },
                    onPicker = { header.pending = CalendarHeadingAction.ChooseDate },
                    onCalendars = { header.pending = CalendarHeadingAction.ManageCalendars })
            },
        )
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            CalendarScreen(api, profileId, query = null, view = view, onView = { view = it }, header = header, initialDay = day)
        }
    }
}
