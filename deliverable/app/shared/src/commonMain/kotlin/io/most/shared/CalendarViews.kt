package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp

@Composable
internal fun CalendarAgenda(
    events: List<CalendarOccurrence>,
    zone: String,
    start: Long,
    now: Long,
    onOpen: (CalendarOccurrence) -> Unit,
    calendars: Map<String, WorkspaceCalendar>,
    searching: Boolean = false,
) {
    if (events.isEmpty()) {
        CalendarMessage(if (searching) "No matching events" else "No events in this period")
        return
    }
    val grouped = remember(events, start, zone, searching) {
        events.groupBy { event -> calendarDay(event.start, zone).let { if (searching) it else maxOf(start, it) } }
    }
    val today = calendarDay(now, zone)
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(start = 12.dp, end = 12.dp, bottom = if (searching) 10.dp else 84.dp)) {
        grouped.forEach { (day, list) ->
            item(key = "day/$day") {
                Text(
                    if (day == today) "Today · ${calendarDayHeading(day)}" else calendarDayHeading(day),
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.padding(start = 8.dp, top = 20.dp, bottom = 6.dp),
                )
            }
            val before = if (searching || day != today) list.size else {
                list.indexOfFirst { !it.allDay && it.start >= now }.let { if (it < 0) list.size else it }
            }
            items(list.take(before), key = { it.key }) { event ->
                AgendaRow(event, zone, calendars[event.calendarId]) { onOpen(event) }
            }
            if (!searching && day == today) item("now/$day") { ScheduleNow(now, zone) }
            items(list.drop(before), key = { it.key }) { event ->
                AgendaRow(event, zone, calendars[event.calendarId]) { onOpen(event) }
            }
        }
    }
}

@Composable
private fun ScheduleNow(now: Long, zone: String) {
    Row(Modifier.fillMaxWidth().padding(vertical = 7.dp), verticalAlignment = Alignment.CenterVertically) {
        Text("Now · ${calendarTimeLabel(now, zone)}", color = MaterialTheme.colorScheme.primary,
            style = MaterialTheme.typography.labelSmall, modifier = Modifier.padding(horizontal = 8.dp))
        HorizontalDivider(Modifier.weight(1f), color = MaterialTheme.colorScheme.primary.copy(alpha = .5f))
    }
}

@Composable
private fun AgendaRow(event: CalendarOccurrence, zone: String, calendar: WorkspaceCalendar?, onOpen: () -> Unit) {
    val accent = calendarColor(calendar)
    Surface(modifier = Modifier.padding(vertical = 3.dp).fillMaxWidth(), color = MaterialTheme.colorScheme.surfaceContainerLow,
        shape = RoundedCornerShape(10.dp), onClick = onOpen) {
        Row(Modifier.padding(horizontal = 10.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically) {
            Box(Modifier.width(3.dp).height(32.dp).clip(RoundedCornerShape(2.dp)).background(accent))
            Column(Modifier.width(79.dp).padding(start = 8.dp)) {
                Text(if (event.allDay) "All day" else calendarTimeLabel(event.start, zone),
                    style = MaterialTheme.typography.labelMedium)
                if (!event.allDay) Text(calendarTimeLabel(event.effectiveEnd, zone), style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            Column(Modifier.weight(1f)) {
                Text(event.label, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.SemiBold,
                    textDecoration = if (event.cancelled) TextDecoration.LineThrough else TextDecoration.None,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
                if (event.location.isNotBlank()) {
                    Text(event.location, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
    }
}

@Composable
internal fun CalendarMonth(
    dates: LongRange, selected: Long, today: Long, events: List<CalendarOccurrence>,
    calendars: Map<String, WorkspaceCalendar>, zone: String,
    onChooseDay: (Long) -> Unit, onOpenEvent: (CalendarOccurrence) -> Unit,
) {
    val currentMonth = calendarDateParts(selected).month
    Column(Modifier.fillMaxSize().padding(horizontal = 8.dp)) {
        CalendarWeekLabels()
        Column(Modifier.fillMaxWidth().weight(1f).verticalScroll(rememberScrollState())) {
            for (weekStart in dates step 7) {
                val week = weekStart until weekStart + 7
                val bars = remember(events, week, zone) { calendarBars(events, week, zone) }
                BoxWithConstraints(Modifier.fillMaxWidth().height(90.dp)) {
                    val cell = maxWidth / 7
                    Row(Modifier.fillMaxSize()) {
                        for (day in week) {
                            val part = calendarDateParts(day)
                            val overflow = bars.count { bar -> bar.lane >= 3 && (day - weekStart).toInt() in bar.first until bar.first + bar.length }
                            Column(
                                Modifier.weight(1f).height(90.dp)
                                    .border(0.5.dp, MaterialTheme.colorScheme.outlineVariant)
                                    .clickable { onChooseDay(day) }
                                    .semantics { contentDescription = calendarDayHeading(day) },
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                Box(Modifier.padding(top = 2.dp)) {
                                    if (part.month != currentMonth && day != today) Text(part.day.toString(),
                                        style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = .6f),
                                        modifier = Modifier.padding(top = 4.dp))
                                    else CalendarDayLabel(day, today)
                                }
                                Spacer(Modifier.weight(1f))
                                if (overflow > 0) Text("+$overflow", style = MaterialTheme.typography.labelSmall,
                                    modifier = Modifier.padding(bottom = 1.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                    for (bar in bars.filter { it.lane < 3 }) {
                        CalendarStrip(bar.event, calendars[bar.event.calendarId],
                            Modifier.offset(x = cell * bar.first, y = 28.dp + 16.dp * bar.lane)
                                .width(cell * bar.length).padding(horizontal = 2.dp).height(15.dp),
                            onClick = { onOpenEvent(bar.event) })
                    }
                }
            }
            Spacer(Modifier.height(79.dp))
        }
    }
}

@Composable
private fun CalendarWeekLabels() {
    Row(Modifier.fillMaxWidth()) {
        for (weekday in CalendarWeekdays) Box(Modifier.weight(1f).height(26.dp), contentAlignment = Alignment.Center) {
            Text(weekday.take(2), style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

@Composable
internal fun CalendarDatePicker(
    displayedMonth: Long, day: Long, today: Long, zone: String, events: List<CalendarOccurrence>,
    calendars: Map<String, WorkspaceCalendar>,
    onMonth: (Long) -> Unit, onChoose: (Long) -> Unit, onDismiss: () -> Unit,
) {
    val month = calendarDateParts(displayedMonth).month
    val dates = calendarViewDates(CalendarView.Month, displayedMonth)
    AlertDialog(onDismissRequest = onDismiss, title = { Text("Choose date") },
        text = {
            Column {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    CalendarArrow(false, "Previous month") { onMonth(calendarShiftMonth(displayedMonth, -1)) }
                    Text(calendarMonthHeading(displayedMonth), modifier = Modifier.weight(1f),
                        style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    CalendarArrow(true, "Next month") { onMonth(calendarShiftMonth(displayedMonth, 1)) }
                }
                CalendarWeekLabels()
                for (week in dates step 7) {
                    Row(Modifier.fillMaxWidth()) {
                        for (date in week until week + 7) {
                            val colors = remember(events, date, zone) {
                                events.filter { calendarOnDay(it, date, zone) }.map { it.calendarId }.distinct().take(3)
                            }
                            Column(
                                Modifier.weight(1f).height(40.dp).clip(RoundedCornerShape(8.dp))
                                    .clickable { onChoose(date) }
                                    .semantics { contentDescription = calendarDayHeading(date) },
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                val dateParts = calendarDateParts(date)
                                if (dateParts.month != month && date != day && date != today) {
                                    Text(dateParts.day.toString(), style = MaterialTheme.typography.labelSmall,
                                        color = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = .6f),
                                        modifier = Modifier.padding(top = 5.dp, bottom = 3.dp))
                                } else CalendarDayLabel(date, today, selected = date == day)
                                Row(horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                                    for (calendarId in colors) Box(
                                        Modifier.size(4.dp).clip(CircleShape).background(calendarColor(calendars[calendarId])),
                                    )
                                }
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = { onChoose(today) }) { Text("Today") } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Close") } },
    )
}

@Composable
private fun CalendarStrip(
    event: CalendarOccurrence, calendar: WorkspaceCalendar?, modifier: Modifier, onClick: () -> Unit,
) {
    val accent = calendarColor(calendar)
    val shape = RoundedCornerShape(3.dp)
    Row(modifier.clip(shape).background(accent.copy(alpha = .17f)).clickable(onClick = onClick),
        verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.width(2.dp).height(13.dp).background(accent))
        Text(event.label, modifier = Modifier.padding(horizontal = 2.dp),
            style = MaterialTheme.typography.labelSmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
            textDecoration = if (event.cancelled) TextDecoration.LineThrough else TextDecoration.None)
    }
}

@Composable
internal fun CalendarTimeGrid(
    days: LongRange, today: Long, now: Long, zone: String, events: List<CalendarOccurrence>,
    calendars: Map<String, WorkspaceCalendar>, onOpen: (CalendarOccurrence) -> Unit,
) {
    val hourHeight = 52.dp
    val labelWidth = 40.dp
    val verticalLine = MaterialTheme.colorScheme.outlineVariant
    val dayCount = days.count()
    val nowParts = zoneParts(now, zone)
    val todayColumn = (today - days.first).toInt().takeIf { it in 0 until dayCount }
    val spanning = remember(events, zone) { events.filter { it.allDay || calendarSpansDays(it, zone) } }
    val bars = remember(spanning, days, zone) { calendarBars(spanning, days, zone) }
    val lanes = (bars.maxOfOrNull { it.lane } ?: -1) + 1
    val timed = remember(events, spanning, zone) {
        (events - spanning.toSet()).groupBy { calendarDay(it.start, zone) }
            .mapValues { (_, list) -> calendarTimed(list, zone) }
    }
    val firstTime = (timed.values.flatten().minOfOrNull { it.start } ?: 9 * 60) / 60
    val initialHour = maxOf(0, minOf(firstTime, nowParts.hour.takeIf { todayColumn != null } ?: firstTime) - 1)
    val scroll = rememberScrollState(with(LocalDensity.current) { (hourHeight * initialHour).roundToPx() })
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().heightIn(min = 54.dp), verticalAlignment = Alignment.CenterVertically) {
            Spacer(Modifier.width(labelWidth))
            for (day in days) {
                Column(Modifier.weight(1f), horizontalAlignment = Alignment.CenterHorizontally) {
                    val p = calendarDateParts(day)
                    Text(CalendarWeekdays[p.weekday - 1].take(3), style = MaterialTheme.typography.labelSmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant)
                    CalendarDayLabel(day, today)
                }
            }
        }
        if (lanes > 0) {
            Row(Modifier.fillMaxWidth().padding(bottom = 4.dp), verticalAlignment = Alignment.Top) {
                Text("All day", modifier = Modifier.padding(top = 4.dp).width(labelWidth),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
                BoxWithConstraints(Modifier.weight(1f).height(19.dp * lanes)) {
                    val width = maxWidth / dayCount
                    for (bar in bars) {
                        CalendarStrip(bar.event, calendars[bar.event.calendarId],
                            Modifier.offset(x = width * bar.first, y = 19.dp * bar.lane).width(width * bar.length)
                                .padding(horizontal = 2.dp).height(17.dp), onClick = { onOpen(bar.event) })
                    }
                }
            }
        }
        HorizontalDivider()
        Column(Modifier.fillMaxWidth().weight(1f).verticalScroll(scroll)) {
            Row(Modifier.fillMaxWidth()) {
                Column(Modifier.width(labelWidth)) {
                    for (hour in 0 until 24) Box(Modifier.height(hourHeight).fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
                        Text("$hour:00", style = MaterialTheme.typography.labelSmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
                BoxWithConstraints(Modifier.weight(1f).height(hourHeight * 24)) {
                    val width = maxWidth / dayCount
                    Column(Modifier.fillMaxWidth()) {
                        repeat(24) {
                            Box(Modifier.fillMaxWidth().height(hourHeight)) {
                                HorizontalDivider(color = verticalLine, thickness = 1.dp)
                            }
                        }
                    }
                    for ((index, date) in days.withIndex()) {
                        Box(Modifier.offset(x = width * index).height(hourHeight * 24).width(1.dp).background(verticalLine))
                        for (block in timed[date].orEmpty()) {
                            val blockWidth = width / block.columns
                            TimedEvent(
                                block.event, calendars[block.event.calendarId], zone, blockWidth,
                                Modifier.offset(x = width * index + blockWidth * block.column,
                                    y = hourHeight * (block.start / 60f))
                                    .width(blockWidth).height(hourHeight * ((block.end - block.start) / 60f))
                                    .padding(horizontal = 1.dp),
                                onClick = { onOpen(block.event) },
                            )
                        }
                    }
                    if (todayColumn != null) {
                        val y = hourHeight * ((nowParts.hour * 60 + nowParts.minute) / 60f)
                        Box(Modifier.offset(x = width * todayColumn, y = y).width(width).height(2.dp)
                            .background(MaterialTheme.colorScheme.error))
                        Box(Modifier.offset(x = width * todayColumn, y = y - 2.dp).size(6.dp)
                            .clip(CircleShape).background(MaterialTheme.colorScheme.error))
                    }
                }
            }
            Spacer(Modifier.height(84.dp))
        }
    }
}

@Composable
private fun TimedEvent(
    event: CalendarOccurrence, calendar: WorkspaceCalendar?, zone: String,
    width: Dp, modifier: Modifier, onClick: () -> Unit,
) {
    val accent = calendarColor(calendar)
    Surface(modifier = modifier, onClick = onClick, color = accent.copy(alpha = .20f), shape = RoundedCornerShape(4.dp)) {
        Column(Modifier.padding(horizontal = if (width < 60.dp) 2.dp else 5.dp, vertical = 2.dp)) {
            Text(event.label, style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold,
                maxLines = if (width < 60.dp) 2 else 1, overflow = TextOverflow.Ellipsis,
                textDecoration = if (event.cancelled) TextDecoration.LineThrough else TextDecoration.None)
            if (width >= 64.dp) Text(calendarTimeLabel(event.start, zone), style = MaterialTheme.typography.labelSmall,
                maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}
