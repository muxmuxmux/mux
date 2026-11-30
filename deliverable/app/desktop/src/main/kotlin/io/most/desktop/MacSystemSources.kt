package io.most.desktop

import io.most.shared.CalendarAccess
import io.most.shared.CalendarHook
import io.most.shared.CalendarOccurrence
import io.most.shared.CalendarOccurrenceDetails
import io.most.shared.EventPerson
import io.most.shared.CoreClient
import io.most.shared.SystemSourcesHook
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.*
import java.util.prefs.Preferences

private val macSources = setOf("maccontacts", "maccalendar", "imessage", "macphotos")

internal class MacSystemSources(
    private val core: CoreClient, private val preferences: Preferences, private val scope: CoroutineScope,
) {
    private val locks = macSources.associateWith { Mutex() }
    private var enabled = macSources.filterTo(mutableSetOf()) { preferences.getBoolean("system-source-$it", false) }

    fun bind() {
        SystemSourcesHook.states.value = enabled.associateWith { "syncing" }
        SystemSourcesHook.sync = ::request
        SystemSourcesHook.stop = ::stop
        SystemSourcesHook.openMessages = {
            runCatching { ProcessBuilder("/usr/bin/open", "-b", "com.apple.MobileSMS").start() }
        }
        CalendarHook.workspaceAvailable = true
        CalendarHook.access.value = CalendarAccess.Unavailable
        CalendarHook.occurrences = ::occurrences
        CalendarHook.details = ::details
        CalendarHook.resync = { if ("maccalendar" in enabled) scope.launch { sync("maccalendar", false) } }
    }

    fun unbind() {
        SystemSourcesHook.states.value = emptyMap()
        SystemSourcesHook.sync = null
        SystemSourcesHook.stop = null
        SystemSourcesHook.openMessages = null
        CalendarHook.workspaceAvailable = false
        CalendarHook.access.value = CalendarAccess.Unavailable
        CalendarHook.occurrences = null
        CalendarHook.details = null
        CalendarHook.resync = null
    }

    private fun request(source: String) {
        if (source !in macSources) return
        preferences.putBoolean("system-source-$source", true)
        enabled.add(source)
        SystemSourcesHook.states.value += source to "syncing"
        scope.launch { sync(source, true) }
    }

    private suspend fun stop(source: String) {
        val lock = locks[source] ?: return
        enabled.remove(source)
        preferences.remove("system-source-$source")
        lock.withLock {
            SystemSourcesHook.states.value -= source
            if (source == "macphotos") {
                try {
                    core.call("desktop.photos.stop")
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    // The next helper start has no enabled Photos reader.
                }
            }
            if (source == "maccalendar") CalendarHook.access.value = CalendarAccess.Unavailable
        }
    }

    suspend fun refresh() {
        for (source in enabled.toList()) sync(source, false)
    }

    fun refreshing(): Boolean = SystemSourcesHook.states.value.values.any {
        it in setOf("catching_up", "limited_catching_up", "waiting")
    }

    private suspend fun sync(source: String, request: Boolean) = locks.getValue(source).withLock {
        if (source !in enabled) return@withLock
        if (request) SystemSourcesHook.states.value += source to "syncing"
        val state = try {
            core.call("desktop.sources.run", buildJsonObject {
                put("source", source)
                put("request", request)
            }).jsonPrimitive.content
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            "core_unavailable"
        }
        if (source in enabled) {
            SystemSourcesHook.states.value += source to state
            if (source == "maccalendar") {
                if (state == "ready") {
                    CalendarHook.access.value = CalendarAccess.On
                    CalendarHook.changed.value++
                } else if (state !in setOf("error", "core_unavailable")) {
                    CalendarHook.access.value = CalendarAccess.Unavailable
                }
            }
        }
    }

    private suspend fun details(id: String): CalendarOccurrenceDetails {
        check("maccalendar" in enabled) { "Mac Calendar is unavailable" }
        val result = core.call("desktop.calendar.details", buildJsonObject { put("event_id", id) }).jsonObject
        val attendees = result["attendees"]?.jsonArray.orEmpty().map { row ->
            val value = row.jsonObject
            EventPerson(
                name = value["name"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                email = value["email"]?.jsonPrimitive?.contentOrNull.orEmpty(),
                status = attendeeStatus(value["status"]?.jsonPrimitive?.intOrNull),
                role = if (value["organizer"]?.jsonPrimitive?.booleanOrNull == true) "organizer" else "",
            )
        }
        return CalendarOccurrenceDetails(
            attendees = attendees.filterNot { it.role == "organizer" },
            organizer = attendees.firstOrNull { it.role == "organizer" },
            reminders = result["reminders"]?.jsonArray.orEmpty().mapNotNull { it.jsonPrimitive.intOrNull },
            selfStatus = attendeeStatus(result["self_status"]?.jsonPrimitive?.intOrNull).ifBlank { null },
        )
    }

    private fun attendeeStatus(status: Int?): String = when (status) {
        1 -> "accepted"
        2 -> "declined"
        3 -> "invited"
        4 -> "tentative"
        else -> ""
    }

    private suspend fun occurrences(ids: Set<String>, start: Long, end: Long, zone: String): List<CalendarOccurrence> {
        if ("maccalendar" !in enabled) return emptyList()
        return core.call("desktop.calendar.occurrences", buildJsonObject {
            put("calendar_ids", JsonArray(ids.map(::JsonPrimitive)))
            put("start", start)
            put("end", end)
        }).jsonArray.map { row ->
            val value = row.jsonObject
            fun text(key: String) = value[key]?.jsonPrimitive?.contentOrNull.orEmpty()
            CalendarOccurrence(
                eventId = text("event_id"), calendarId = text("calendar_id"),
                start = value.getValue("begin").jsonPrimitive.long,
                end = value.getValue("end").jsonPrimitive.long,
                allDay = value["all_day"]?.jsonPrimitive?.booleanOrNull == true,
                title = text("title"), location = text("location"), description = text("description"),
                organizer = text("organizer"), zone = text("tz").ifBlank { zone },
                cancelled = value["status"]?.jsonPrimitive?.intOrNull == 2, uid = text("uid"),
                recurring = value["recurring"]?.jsonPrimitive?.booleanOrNull == true,
            )
        }
    }
}
