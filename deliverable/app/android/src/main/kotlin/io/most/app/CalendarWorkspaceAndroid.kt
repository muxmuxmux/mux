package io.most.app

import android.Manifest
import android.content.ContentProviderOperation
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.database.Cursor
import android.provider.CalendarContract
import android.provider.CalendarContract.Attendees
import android.provider.CalendarContract.Calendars
import android.provider.CalendarContract.Events
import android.provider.CalendarContract.Instances
import android.provider.CalendarContract.Reminders
import io.most.shared.CalendarDraft
import io.most.shared.CalendarGuest
import io.most.shared.CalendarGuestAccess
import io.most.shared.CalendarHook
import io.most.shared.CalendarOccurrence
import io.most.shared.CalendarOccurrenceDetails
import io.most.shared.EventPerson
import io.most.shared.calendarGuestEmail
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.time.Instant
import java.time.ZoneId
import java.time.ZoneOffset

/** Date-range access for Calendar, independent of the conversation sync window. */
object CalendarWorkspaceAndroid {
    fun connect(context: Context) {
        val app = context.applicationContext
        CalendarHook.workspaceAvailable = true
        CalendarHook.occurrences = { calendars, from, to, zone ->
            withContext(Dispatchers.IO) { occurrences(app, calendars, from, to, ZoneId.of(zone)) }
        }
        CalendarHook.details = { id -> withContext(Dispatchers.IO) { details(app, id) } }
        CalendarHook.guestAccess = { calendar ->
            withContext(Dispatchers.IO) {
                val access = calendarAccess(app, calendar.id.toLong(), calendar.accountName, calendar.accountType)
                CalendarGuestAccess(access?.guestType != null, access?.owner.orEmpty())
            }
        }
        CalendarHook.write = { draft ->
            withContext(Dispatchers.IO) { save(app, draft) }
            CalendarHook.changed.value++
            CalendarHook.resync?.invoke()
        }
    }

    private fun occurrences(
        context: Context, calendars: Set<String>, from: Long, to: Long, zone: ZoneId,
    ): List<CalendarOccurrence> {
        if (calendars.isEmpty()) return emptyList()
        require(calendars.all { it.toLongOrNull() != null })
        // The provider stores all-day bounds at UTC midnight. Read either edge before converting
        // those dates to the display zone. Timed events already carry absolute start and end.
        val day = 86_400_000L
        val uri = Instances.CONTENT_URI.buildUpon().also {
            ContentUris.appendId(it, from - day)
            ContentUris.appendId(it, to + day)
        }.build()
        val projection = arrayOf(
            Instances.EVENT_ID, Instances.CALENDAR_ID, Instances.BEGIN, Instances.END, Instances.ALL_DAY,
            Instances.TITLE, Instances.EVENT_LOCATION, Instances.DESCRIPTION, Instances.ORGANIZER,
            Instances.EVENT_TIMEZONE, Instances.STATUS, Instances.UID_2445, Instances.ORIGINAL_INSTANCE_TIME,
        )
        val results = mutableListOf<CalendarOccurrence>()
        for (chunk in calendars.chunked(200)) {
            val selection = "${Instances.CALENDAR_ID} IN (${chunk.joinToString(",") { "?" }})"
            context.contentResolver.query(uri, projection, selection, chunk.toTypedArray(), "${Instances.BEGIN} ASC")
                ?.use { cursor ->
                    while (cursor.moveToNext()) {
                        val allDay = cursor.getInt(4) != 0
                        val start = cursor.getLong(2).let { if (allDay) allDayInZone(it, zone) else it }
                        val end = cursor.getLong(3).let { if (allDay) allDayInZone(it, zone) else it }
                        if (start >= to || maxOf(end, start + 1) <= from) continue
                        results += CalendarOccurrence(
                            cursor.getLong(0).toString(), cursor.getLong(1).toString(), start, end, allDay,
                            cursor.text(5), cursor.text(6), cursor.text(7), cursor.text(8), cursor.text(9),
                            cursor.getInt(10) == Events.STATUS_CANCELED, uid = cursor.text(11),
                            originalStart = if (cursor.isNull(12)) 0 else cursor.getLong(12).let { if (allDay) allDayInZone(it, zone) else it },
                        )
                    }
                } ?: error("Calendar could not be read")
        }
        return results.distinctBy { it.key }.sortedBy { it.start }
    }

    private fun details(context: Context, eventId: String): CalendarOccurrenceDetails {
        require(eventId.toLongOrNull() != null)
        val resolver = context.contentResolver
        val people = mutableListOf<EventPerson>()
        resolver.query(
            Attendees.CONTENT_URI,
            arrayOf(Attendees.ATTENDEE_NAME, Attendees.ATTENDEE_EMAIL, Attendees.ATTENDEE_STATUS),
            "${Attendees.EVENT_ID} = ?", arrayOf(eventId), null,
        )?.use {
            while (it.moveToNext()) {
                val status = when (it.getInt(2)) {
                    Attendees.ATTENDEE_STATUS_ACCEPTED -> "accepted"
                    Attendees.ATTENDEE_STATUS_DECLINED -> "declined"
                    Attendees.ATTENDEE_STATUS_TENTATIVE -> "tentative"
                    Attendees.ATTENDEE_STATUS_INVITED -> "invited"
                    else -> ""
                }
                people += EventPerson(it.text(0), it.text(1), status)
            }
        }
        val reminders = mutableSetOf<Int>()
        resolver.query(
            Reminders.CONTENT_URI, arrayOf(Reminders.MINUTES, Reminders.METHOD),
            "${Reminders.EVENT_ID} = ?", arrayOf(eventId), null,
        )?.use {
            while (it.moveToNext()) {
                val method = it.getInt(1)
                if (method == Reminders.METHOD_ALERT || method == Reminders.METHOD_DEFAULT) {
                    it.getInt(0).takeIf { minutes -> minutes >= 0 }?.let { minutes -> reminders += minutes }
                }
            }
        }
        return CalendarOccurrenceDetails(people, reminders.sortedDescending())
    }

    private fun save(context: Context, draft: CalendarDraft) {
        check(context.checkSelfPermission(Manifest.permission.WRITE_CALENDAR) == PackageManager.PERMISSION_GRANTED) {
            "Allow calendar editing to save events"
        }
        val id = requireNotNull(draft.calendarId.toLongOrNull())
        require(draft.title.isNotBlank() && draft.end > draft.start)
        val zone = ZoneId.of(draft.zone)
        val cr = context.contentResolver
        val access = calendarAccess(context, id, draft.accountName, draft.accountType)
        check(access != null) {
            "This calendar is no longer writable"
        }
        if (draft.reminder != null) {
            check(access.maxReminders != 0) { "This calendar does not support event alerts" }
        }
        check(draft.guests.isEmpty() || access.guestType != null) { "This calendar does not support adding guests" }
        val organizer = access.owner
        val guestKeys = draft.guests.map { guest ->
            requireNotNull(calendarGuestEmail(guest.email)).lowercase()
        }
        require(guestKeys.size == guestKeys.toSet().size && organizer.lowercase() !in guestKeys)
        val start = if (draft.allDay) allDayInUtc(draft.start, zone) else draft.start
        val end = if (draft.allDay) allDayInUtc(draft.end, zone) else draft.end
        val timeZone = if (draft.allDay) "UTC" else zone.id
        val event = ContentProviderOperation.newInsert(Events.CONTENT_URI)
            .withValue(Events.CALENDAR_ID, id)
            .withValue(Events.TITLE, draft.title.trim())
            .withValue(Events.DTSTART, start)
            .withValue(Events.DTEND, end)
            .withValue(Events.EVENT_TIMEZONE, timeZone)
            .withValue(Events.EVENT_END_TIMEZONE, timeZone)
            .withValue(Events.ALL_DAY, if (draft.allDay) 1 else 0)
            .withValue(Events.EVENT_LOCATION, draft.location.trim())
            .withValue(Events.DESCRIPTION, draft.description.trim())
            .withValue(Events.HAS_ATTENDEE_DATA, 1)
        if (organizer.isNotBlank()) event.withValue(Events.ORGANIZER, organizer)
        val operations = arrayListOf(event.build())
        if (access.guestType != null) {
            operations += attendeeInsert(null, CalendarGuest(organizer), access.guestType, organizer = true)
            for (guest in draft.guests) operations += attendeeInsert(null, guest, access.guestType)
        }
        draft.reminder?.let { minutes ->
            operations += ContentProviderOperation.newInsert(Reminders.CONTENT_URI)
                .withValueBackReference(Reminders.EVENT_ID, 0)
                .withValue(Reminders.MINUTES, minutes)
                .withValue(Reminders.METHOD, Reminders.METHOD_ALERT)
                .build()
        }
        // Guard against the calendar being removed, reassigned, or losing access during the save.
        operations += calendarAssertion(id, access)
        check(cr.applyBatch(CalendarContract.AUTHORITY, operations).firstOrNull()?.uri != null) {
            "The phone calendar could not save this event"
        }
    }

    private data class CalendarWriteAccess(
        val accountName: String?,
        val accountType: String?,
        val accessLevel: Int,
        val maxReminders: Int?,
        val ownerColumn: String?,
        val attendeeTypes: String?,
    ) {
        val owner: String get() = calendarGuestEmail(ownerColumn.orEmpty()).orEmpty()
        val guestType: Int? get() {
            if (owner.isEmpty()) return null
            val allowed = attendeeTypes?.split(',')?.mapNotNull { it.trim().toIntOrNull() }
                ?: listOf(Attendees.TYPE_REQUIRED)
            return listOf(Attendees.TYPE_REQUIRED, Attendees.TYPE_OPTIONAL).firstOrNull { it in allowed }
        }
    }

    private fun calendarAccess(context: Context, id: Long, accountName: String, accountType: String): CalendarWriteAccess? =
        context.contentResolver.query(
            ContentUris.withAppendedId(Calendars.CONTENT_URI, id),
            arrayOf(Calendars.ACCOUNT_NAME, Calendars.ACCOUNT_TYPE, Calendars.CALENDAR_ACCESS_LEVEL,
                Calendars.MAX_REMINDERS, Calendars.OWNER_ACCOUNT, Calendars.ALLOWED_ATTENDEE_TYPES),
            null, null, null,
        )?.use {
            if (!it.moveToFirst() || it.text(0) != accountName || it.text(1) != accountType ||
                it.getInt(2) < Calendars.CAL_ACCESS_CONTRIBUTOR) null
            else CalendarWriteAccess(
                it.getString(0), it.getString(1), it.getInt(2), if (it.isNull(3)) null else it.getInt(3),
                it.getString(4), it.getString(5),
            )
        }

    private fun calendarAssertion(id: Long, access: CalendarWriteAccess) =
        ContentProviderOperation.newAssertQuery(ContentUris.withAppendedId(Calendars.CONTENT_URI, id))
            .withValue(Calendars.ACCOUNT_NAME, access.accountName)
            .withValue(Calendars.ACCOUNT_TYPE, access.accountType)
            .withValue(Calendars.CALENDAR_ACCESS_LEVEL, access.accessLevel)
            .withValue(Calendars.MAX_REMINDERS, access.maxReminders)
            .withValue(Calendars.OWNER_ACCOUNT, access.ownerColumn)
            .withValue(Calendars.ALLOWED_ATTENDEE_TYPES, access.attendeeTypes)
            .withExpectedCount(1)
            .build()

    private fun attendeeInsert(eventId: Long?, guest: CalendarGuest, type: Int, organizer: Boolean = false): ContentProviderOperation {
        val attendee = ContentProviderOperation.newInsert(Attendees.CONTENT_URI)
            .withValue(Attendees.ATTENDEE_EMAIL, guest.email)
            .withValue(Attendees.ATTENDEE_NAME, guest.name)
            .withValue(Attendees.ATTENDEE_TYPE, type)
            .withValue(Attendees.ATTENDEE_RELATIONSHIP, if (organizer) Attendees.RELATIONSHIP_ORGANIZER else Attendees.RELATIONSHIP_ATTENDEE)
            .withValue(Attendees.ATTENDEE_STATUS, if (organizer) Attendees.ATTENDEE_STATUS_ACCEPTED else Attendees.ATTENDEE_STATUS_NONE)
        if (eventId == null) attendee.withValueBackReference(Attendees.EVENT_ID, 0)
        else attendee.withValue(Attendees.EVENT_ID, eventId)
        return attendee.build()
    }

    private fun Cursor.text(i: Int) = getString(i).orEmpty()

    private fun allDayInZone(ms: Long, zone: ZoneId): Long =
        Instant.ofEpochMilli(ms).atZone(ZoneOffset.UTC).toLocalDate().atStartOfDay(zone).toInstant().toEpochMilli()

    private fun allDayInUtc(ms: Long, zone: ZoneId): Long =
        Instant.ofEpochMilli(ms).atZone(zone).toLocalDate().atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli()
}
