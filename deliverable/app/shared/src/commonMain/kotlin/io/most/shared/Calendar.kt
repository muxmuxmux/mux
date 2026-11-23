package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.sizeIn
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.AssistChip
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

// The phone's calendar (calendar-meetings.md): event cards in threads, the hub's Agenda strip, the
// Upcoming screen with its settings, and Join. The platform reads the calendar; shared screens show
// it and offer the opt-in.

/** Whether the phone's calendar is read. */
enum class CalendarAccess { Unavailable, NotGranted, On }

/** The platform's side of the phone calendar. Android sets it at start; elsewhere it stays unavailable. */
object CalendarHook {
    /** The current access, refreshed by the platform whenever it may have changed. */
    val access = MutableStateFlow(CalendarAccess.Unavailable)

    /** Asks for READ_CALENDAR and, once granted, syncs. Called only from a "Use phone calendar" tap. */
    var request: (() -> Unit)? = null

    /** Reads the calendar again now (after a calendar was switched on or off). */
    var resync: (() -> Unit)? = null

    /** Opens one event instance in the phone's calendar app. */
    var openEvent: ((eventId: String, beginMs: Long, endMs: Long) -> Unit)? = null
}

@Serializable
data class EventPerson(val name: String = "", val email: String = "", val status: String = "")

/** What an event item stores (the core's devicecalendar.Payload). */
@Serializable
data class EventPayload(
    val calendarId: String = "",
    val calendar: String = "",
    val color: String = "",
    val eventId: String = "",
    val title: String = "",
    val start: Long = 0,
    val end: Long = 0,
    val allDay: Boolean = false,
    val location: String = "",
    val description: String = "",
    val organizer: EventPerson? = null,
    val attendees: List<EventPerson> = emptyList(),
    val selfStatus: String = "",
    val organizedByMe: Boolean = false,
    val reminders: List<Int> = emptyList(),
    val cancelled: Boolean = false,
    val recurring: Boolean = false,
    val joinUrl: String = "",
    val joinKind: String = "",
)

/** Another item of an event's activity: its invitation email, or the same event elsewhere. */
@Serializable
data class ActivitySource(
    val itemId: Long,
    val kind: String = "",
    val conversationId: Long = 0,
    val accountId: String = "",
    val network: String = "",
    val title: String = "",
)

/** One event instance on the Agenda or Upcoming. */
@Serializable
data class AgendaEntry(
    val item: Item,
    val title: String = "",
    val threadKind: String = "",
    val threadPersonId: Long? = null,
    val sources: List<ActivitySource> = emptyList(),
)

@Serializable
data class CalendarChoice(
    val id: String,
    val accountName: String = "",
    val accountType: String = "",
    val name: String = "",
    val color: Long = 0,
    val access: Int = 0,
    val visible: Boolean = true,
    val on: Boolean = false,
)

@Serializable
data class CalendarSettings(val reminders: Boolean = false, val calendars: List<CalendarChoice> = emptyList())

/** The event an item holds, or null for any other item. */
fun Item.eventPayload(): EventPayload? =
    if (kind != "event") null else payload?.let { runCatching { MostJson.decodeFromJsonElement<EventPayload>(it) }.getOrNull() }

suspend fun Api.agenda(fromTs: Long, toTs: Long, profileId: String? = null): List<AgendaEntry> =
    client.request("calendar.agenda", buildJsonObject {
        put("from_ts", fromTs); put("to_ts", toTs); profileId?.let { put("profile_id", it) }
    })

suspend fun Api.calendarSettings(): CalendarSettings = client.request("calendar.settings")

suspend fun Api.setEventReminders(on: Boolean): CalendarSettings =
    client.request("calendar.set_reminders", buildJsonObject { put("on", on) })

suspend fun Api.setCalendarOn(id: String, on: Boolean): CalendarSettings =
    client.request("calendar.set_calendar", buildJsonObject { put("id", id); put("on", on) })

suspend fun Api.activitySources(itemId: Long): List<ActivitySource> =
    client.request("calendar.sources", buildJsonObject { put("item_id", itemId) })

/** The Join button's label for a meeting service. */
fun joinLabel(kind: String): String = when (kind) {
    "zoom" -> "Join Zoom"
    "meet" -> "Join Meet"
    "teams" -> "Join Teams"
    else -> "Join"
}

private fun EventPayload.calEvent(ts: Long) = CalEvent(title, if (start > 0) start else ts, maxOf(end, start), allDay, location, description)

/** "#RRGGBB" as a colour, or null. */
fun parseHexColor(hex: String): Color? {
    val v = hex.removePrefix("#").takeIf { it.length == 6 }?.toLongOrNull(16) ?: return null
    return Color(0xFF000000 or v)
}

private fun rsvpLabel(status: String): String = when (status) {
    "accepted" -> "Going"
    "tentative" -> "Maybe"
    "declined" -> "Declined"
    else -> "Not answered"
}

/** Whether a calendar event has started and not ended. */
private fun EventPayload.inProgress(now: Long) = start <= now && end > now

/**
 * The event card of an event item (calendar-meetings.md "Event card"): D's event card content with
 * the calendar's colour, the attendees and RSVP, Join, the activity's other sources and Open in
 * calendar.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun CalendarEventCard(api: Api, item: Item, onOpenConversation: ((Long, String) -> Unit)? = null) {
    val p = item.eventPayload()
    if (p == null) {
        Text(item.summary)
        return
    }
    val open = rememberUrlOpener {}
    val sources by produceState(emptyList<ActivitySource>(), item.id) {
        value = try { api.activitySources(item.id) } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    val accent = parseHexColor(p.color) ?: MaterialTheme.colorScheme.primary
    Row(Modifier.sizeIn(maxWidth = 340.dp).clip(RoundedCornerShape(14.dp))
        .background(MaterialTheme.colorScheme.surfaceVariant)) {
        Box(Modifier.width(4.dp).height(64.dp).background(accent))
        Column(Modifier.padding(horizontal = 10.dp, vertical = 8.dp)) {
            if (p.cancelled) {
                Text("Cancelled", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.error)
                Text(p.title, fontWeight = FontWeight.SemiBold, textDecoration = TextDecoration.LineThrough, maxLines = 2,
                    overflow = TextOverflow.Ellipsis)
            } else {
                EventCardContent(p.calEvent(item.ts))
            }
            if (p.calendar.isNotBlank()) {
                Text(p.calendar, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (p.attendees.isNotEmpty()) {
                val names = p.attendees.map { it.name.ifBlank { it.email } }
                val shown = names.take(3).joinToString(", ") + if (names.size > 3) " +${names.size - 3}" else ""
                Text("With $shown", style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
            if (!p.organizedByMe && !p.cancelled) {
                Text("You: " + rsvpLabel(p.selfStatus), style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), modifier = Modifier.padding(top = 4.dp)) {
                if (p.joinUrl.isNotBlank() && !p.cancelled && p.end > MinuteClock.now) {
                    FilledTonalButton(onClick = { open(p.joinUrl) }) { Text(joinLabel(p.joinKind)) }
                }
                for (s in sources) {
                    AssistChip(onClick = { onOpenConversation?.invoke(s.conversationId, s.title) },
                        label = { Text(sourceLabel(s), maxLines = 1) },
                        leadingIcon = { NetworkIcon(s.network, 14) })
                }
                CalendarHook.openEvent?.let { openEvent ->
                    TextButton(onClick = { openEvent(p.eventId, p.start, p.end) }) { Text("Open in calendar") }
                }
            }
        }
    }
}

private fun sourceLabel(s: ActivitySource): String = when (s.kind) {
    "email" -> "Invite · " + networkLabel(s.network)
    "event" -> "Event · " + networkLabel(s.network)
    else -> networkLabel(s.network)
}

/** "Today", "Tomorrow", then "Thu 27 Nov": a day header of the Upcoming list. */
fun upcomingDay(ts: Long, now: Long): String {
    val t = localParts(ts)
    val n = localParts(now)
    return when (t.epochDay - n.epochDay) {
        0L -> "Today"
        1L -> "Tomorrow"
        else -> listOf("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")[t.weekday - 1] +
            " " + t.day + " " + listOf("Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec")[t.month - 1]
    }
}

private fun clockOf(ms: Long): String = localParts(ms).let { "${it.hour}:${it.minute.toString().padStart(2, '0')}" }

/** The time column of an agenda row: "Now", "All day" or "14:00". */
fun agendaTime(p: EventPayload, ts: Long, now: Long): String = when {
    p.allDay -> "All day"
    p.inProgress(now) -> "Now"
    else -> clockOf(ts)
}

/** Reloads [load] now, on calendar and hub changes, and every minute. */
@Composable
private fun rememberAgenda(api: Api, key: Any?, load: suspend () -> List<AgendaEntry>): List<AgendaEntry>? {
    val minute = MinuteClock.now / 60_000
    return produceState<List<AgendaEntry>?>(null, api, key, minute) {
        suspend fun reload() {
            value = try { load() } catch (e: Exception) { e.rethrowCancellation(); value }
        }
        reload()
        api.client.events.collect { if (it.type() == "calendar.changed" || it.type() == "core.ready") reload() }
    }.value
}

/**
 * The hub's pinned Agenda strip (calendar-meetings.md "Agenda and Upcoming"): events in progress or
 * starting in the next 24 hours, up to three, each with Join; nothing when there are none.
 */
@Composable
fun AgendaStrip(api: Api, profileId: String?, onOpen: (AgendaEntry) -> Unit, onMore: () -> Unit) {
    val access by CalendarHook.access.collectAsState()
    if (access == CalendarAccess.Unavailable) return
    val entries = rememberAgenda(api, profileId) {
        val now = nowMillis()
        api.agenda(now, now + 24 * 3_600_000L, profileId)
    }?.filter { it.item.eventPayload()?.cancelled != true }
    if (entries.isNullOrEmpty()) return
    val open = rememberUrlOpener {}
    val now = MinuteClock.now
    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 4.dp).clip(RoundedCornerShape(12.dp))
        .background(MaterialTheme.colorScheme.secondaryContainer.copy(alpha = 0.5f)).padding(vertical = 4.dp)) {
        for (e in entries.take(3)) {
            val p = e.item.eventPayload() ?: continue
            AgendaRow(e, p, now, compact = true, onClick = { onOpen(e) }, onJoin = { open(p.joinUrl) })
        }
        if (entries.size > 3) {
            Text("+${entries.size - 3} more", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.primary,
                modifier = Modifier.clickable(onClick = onMore).padding(horizontal = 12.dp, vertical = 4.dp))
        }
    }
}

@Composable
private fun AgendaRow(e: AgendaEntry, p: EventPayload, now: Long, compact: Boolean, onClick: () -> Unit, onJoin: () -> Unit) {
    Row(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 12.dp, vertical = if (compact) 4.dp else 8.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(8.dp).clip(CircleShape).background(parseHexColor(p.color) ?: MaterialTheme.colorScheme.primary))
        Text(agendaTime(p, e.item.ts, now), style = MaterialTheme.typography.labelLarge,
            fontWeight = if (p.inProgress(now)) FontWeight.Bold else FontWeight.Normal,
            modifier = Modifier.width(64.dp).padding(start = 8.dp))
        Column(Modifier.weight(1f)) {
            Text(p.title.ifBlank { e.title }, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold,
                textDecoration = if (p.cancelled) TextDecoration.LineThrough else null)
            if (!compact) {
                val sub = listOfNotNull(
                    if (!p.allDay) "${clockOf(p.start)}–${clockOf(p.end)}" else null,
                    p.location.takeIf { it.isNotBlank() && !it.startsWith("http") },
                    p.calendar.takeIf { it.isNotBlank() },
                ).joinToString(" · ")
                if (sub.isNotBlank()) Text(sub, style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        if (p.joinUrl.isNotBlank() && !p.cancelled) {
            TextButton(onClick = onJoin) { Text(joinLabel(p.joinKind)) }
        }
    }
}

/** The "Use phone calendar" card: shown while calendar access is not granted. */
@Composable
fun PhoneCalendarCard(modifier: Modifier = Modifier) {
    val access by CalendarHook.access.collectAsState()
    if (access != CalendarAccess.NotGranted) return
    Card(modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp)) {
        Column(Modifier.padding(12.dp)) {
            Text("Phone calendar", style = MaterialTheme.typography.titleSmall)
            Text("Show your events in each person's thread, an agenda on the hub, and Join buttons for Zoom, Meet " +
                "and Teams. Uses the calendars already on this phone; no sign-in needed, nothing leaves the phone.",
                style = MaterialTheme.typography.bodySmall)
            Button(onClick = { CalendarHook.request?.invoke() }, modifier = Modifier.padding(top = 6.dp)) {
                Text("Use phone calendar")
            }
        }
    }
}

/**
 * The Upcoming screen (calendar-meetings.md "Agenda and Upcoming"): events from now to 14 days ahead
 * by day, in the active profile, with Calendars… and Event reminders in its menu.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun UpcomingScreen(api: Api, onBack: () -> Unit, onOpen: (AgendaEntry) -> Unit) {
    val profileId = LocalProfiles.current?.scopeId
    val access by CalendarHook.access.collectAsState()
    var settings by remember { mutableStateOf<CalendarSettings?>(null) }
    var menu by remember { mutableStateOf(false) }
    var picking by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    fun act(block: suspend () -> CalendarSettings) {
        scope.launch {
            try { settings = block(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
        }
    }
    LaunchedEffect(api) { act { api.calendarSettings() } }
    val entries = rememberAgenda(api, profileId) {
        val now = nowMillis()
        api.agenda(now, now + 14 * 86_400_000L, profileId)
    }
    val open = rememberUrlOpener { error = it }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Upcoming") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } }, actions = {
            Box {
                IconButton(onClick = { menu = true }) { Icon(Glyphs.More, contentDescription = "More", modifier = Modifier.size(22.dp)) }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(text = { Text("Calendars…") }, onClick = { menu = false; picking = true })
                    val on = settings?.reminders == true
                    DropdownMenuItem(
                        text = { Text(if (on) "Event reminders ✓" else "Event reminders") },
                        onClick = { menu = false; act { api.setEventReminders(!on) } },
                    )
                }
            }
        })
    }) { padding ->
        Column(Modifier.fillMaxSize().padding(padding)) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(12.dp)) }
            PhoneCalendarCard()
            if (access == CalendarAccess.Unavailable) {
                Text("The phone calendar is read on Android. On this device, events arrive with the Mac calendar source.",
                    modifier = Modifier.padding(16.dp))
            }
            if (settings?.reminders == true) {
                Text("Event reminders are on: most reminds you at each event's alert time, with Join.",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
            }
            val list = entries
            when {
                list == null -> Text("Loading…", modifier = Modifier.padding(16.dp))
                list.isEmpty() && access == CalendarAccess.On -> Text("Nothing in the next 14 days.", modifier = Modifier.padding(16.dp))
                else -> LazyColumn(Modifier.fillMaxSize()) {
                    val now = MinuteClock.now
                    val byDay = list.groupBy { upcomingDay(maxOf(it.item.ts, now), now) }
                    for ((dayLabel, rows) in byDay) {
                        item(key = "d$dayLabel") {
                            Text(dayLabel, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary,
                                modifier = Modifier.padding(start = 16.dp, top = 12.dp, bottom = 2.dp))
                        }
                        items(rows, key = { "e${it.item.id}" }) { e ->
                            val p = e.item.eventPayload() ?: return@items
                            AgendaRow(e, p, now, compact = false, onClick = { onOpen(e) }, onJoin = { open(p.joinUrl) })
                        }
                    }
                }
            }
        }
    }
    if (picking) {
        CalendarsDialog(settings?.calendars.orEmpty(), onDismiss = { picking = false }) { id, on ->
            act { api.setCalendarOn(id, on).also { CalendarHook.resync?.invoke() } }
        }
    }
}

/** Calendars…: every calendar of every account with a switch (calendar-meetings.md "Which calendars"). */
@Composable
private fun CalendarsDialog(calendars: List<CalendarChoice>, onDismiss: () -> Unit, onSet: (String, Boolean) -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Calendars") },
        text = {
            if (calendars.isEmpty()) Text("No calendars yet. They appear once the phone calendar has synced.")
            else LazyColumn(Modifier.height(420.dp)) {
                for ((account, cals) in calendars.groupBy { it.accountName }) {
                    item(key = "a$account") {
                        Text(account, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.padding(top = 8.dp))
                    }
                    items(cals, key = { "c${it.id}" }) { c ->
                        Row(Modifier.fillMaxWidth().padding(vertical = 2.dp), verticalAlignment = Alignment.CenterVertically) {
                            Box(Modifier.size(10.dp).clip(CircleShape).background(Color(0xFF000000 or (c.color and 0xFFFFFF))))
                            Column(Modifier.weight(1f).padding(horizontal = 8.dp)) {
                                Text(c.name.ifBlank { c.accountName }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (c.access < 500) Text("Read-only", style = MaterialTheme.typography.labelSmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            Switch(checked = c.on, onCheckedChange = { onSet(c.id, it) })
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } },
    )
}

/** The screen an agenda entry opens: the person's thread, or the event's own conversation. */
fun agendaScreen(e: AgendaEntry): Screen {
    val person = e.threadPersonId
    return if (e.threadKind == "person" && person != null) Screen.Person(person)
    else Screen.Channel(e.item.conversationId, e.title)
}
