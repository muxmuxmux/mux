package io.most.app

import android.Manifest
import android.content.ContentProviderOperation
import android.content.ContentResolver
import android.content.Context
import android.content.pm.PackageManager
import android.provider.CalendarContract
import android.provider.CalendarContract.Calendars
import io.most.shared.CalendarCollectionDraft
import io.most.shared.CalendarCollectionSaveResult
import io.most.shared.CalendarWriteProblem
import io.most.shared.EverythingProfileId
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import java.security.MessageDigest
import java.time.ZoneId

private const val LOCAL_CALENDAR_ACCOUNT_PREFIX = "androidcalendar:${CalendarContract.ACCOUNT_TYPE_LOCAL}/"

internal data class LocalCalendarIdentity(val accountName: String, val providerName: String, val title: String) {
    val accountId: String get() = "$LOCAL_CALENDAR_ACCOUNT_PREFIX$accountName"

    companion object {
        fun from(draft: CalendarCollectionDraft): LocalCalendarIdentity {
            val title = draft.title.trim()
            if (title.isEmpty() || title.codePointCount(0, title.length) > 120 || title.any(Char::isISOControl)) {
                throw CalendarWriteProblem("Enter a calendar name with up to 120 characters.")
            }
            if (draft.profileId.isBlank() || draft.profileId == EverythingProfileId || draft.operationId.isBlank()) {
                throw CalendarWriteProblem("This calendar request no longer matches the active profile.")
            }
            return LocalCalendarIdentity("mux-${digest(draft.profileId)}", "mux-calendar-${digest(draft.operationId)}", title)
        }

        private fun digest(value: String): String =
            MessageDigest.getInstance("SHA-256").digest(value.encodeToByteArray()).joinToString("") { "%02x".format(it) }
    }
}

internal data class LocalCalendarRecord(
    val id: Long,
    val accountName: String,
    val accountType: String,
    val providerName: String,
    val title: String,
    val owner: String,
    val access: Int,
    val visible: Boolean,
) {
    fun confirms(expected: LocalCalendarIdentity): Boolean = id > 0 &&
        accountName == expected.accountName && accountType == CalendarContract.ACCOUNT_TYPE_LOCAL &&
        providerName == expected.providerName && title == expected.title && owner == expected.accountName &&
        access == Calendars.CAL_ACCESS_OWNER && visible
}

internal object CalendarCollectionAndroid {
    private val selection = "${Calendars.ACCOUNT_NAME} = ? AND ${Calendars.ACCOUNT_TYPE} = ? AND ${Calendars.NAME} = ?"

    fun create(context: Context, draft: CalendarCollectionDraft): CalendarCollectionSaveResult {
        val identity = LocalCalendarIdentity.from(draft)
        if (!PhoneCalendar.granted(context) ||
            context.checkSelfPermission(Manifest.permission.WRITE_CALENDAR) != PackageManager.PERMISSION_GRANTED
        ) {
            throw CalendarWriteProblem("Allow calendar access and editing to create a phone calendar.")
        }
        val resolver = context.contentResolver
        val args = arrayOf(identity.accountName, CalendarContract.ACCOUNT_TYPE_LOCAL, identity.providerName)
        val id = createLocalCalendar(identity, { read(resolver, args) }, { insert(resolver, identity, args) })
        return CalendarCollectionSaveResult(calendarId = id.toString(), accountId = identity.accountId)
    }

    private fun read(resolver: ContentResolver, args: Array<String>): List<LocalCalendarRecord> =
        resolver.query(
            Calendars.CONTENT_URI,
            arrayOf(Calendars._ID, Calendars.ACCOUNT_NAME, Calendars.ACCOUNT_TYPE, Calendars.NAME,
                Calendars.CALENDAR_DISPLAY_NAME, Calendars.OWNER_ACCOUNT, Calendars.CALENDAR_ACCESS_LEVEL, Calendars.VISIBLE),
            selection, args, null,
        )?.use { cursor ->
            // A second row already disproves a unique operation binding.
            buildList {
                while (size < 2 && cursor.moveToNext()) {
                    add(LocalCalendarRecord(cursor.getLong(0), cursor.getString(1).orEmpty(), cursor.getString(2).orEmpty(),
                        cursor.getString(3).orEmpty(), cursor.getString(4).orEmpty(), cursor.getString(5).orEmpty(),
                        cursor.getInt(6), cursor.getInt(7) == 1))
                }
            }
        } ?: throw CalendarWriteProblem("Android did not return the calendar list.")

    private fun insert(resolver: ContentResolver, identity: LocalCalendarIdentity, args: Array<String>): Long? {
        val local = Calendars.CONTENT_URI.buildUpon()
            .appendQueryParameter(CalendarContract.CALLER_IS_SYNCADAPTER, "true")
            .appendQueryParameter(Calendars.ACCOUNT_NAME, identity.accountName)
            .appendQueryParameter(Calendars.ACCOUNT_TYPE, CalendarContract.ACCOUNT_TYPE_LOCAL)
            .build()
        val absent = ContentProviderOperation.newAssertQuery(local)
            .withSelection(selection, args)
            .withExpectedCount(0)
            .build()
        val insert = ContentProviderOperation.newInsert(local)
            .withValue(Calendars.ACCOUNT_NAME, identity.accountName)
            .withValue(Calendars.ACCOUNT_TYPE, CalendarContract.ACCOUNT_TYPE_LOCAL)
            .withValue(Calendars.NAME, identity.providerName)
            .withValue(Calendars.CALENDAR_DISPLAY_NAME, identity.title)
            .withValue(Calendars.OWNER_ACCOUNT, identity.accountName)
            .withValue(Calendars.CALENDAR_ACCESS_LEVEL, Calendars.CAL_ACCESS_OWNER)
            .withValue(Calendars.CALENDAR_COLOR, 0xff3e9883.toInt())
            .withValue(Calendars.CALENDAR_TIME_ZONE, ZoneId.systemDefault().id)
            .withValue(Calendars.VISIBLE, 1)
            .withValue(Calendars.SYNC_EVENTS, 1)
            .build()
        val saved = resolver.applyBatch(CalendarContract.AUTHORITY, arrayListOf(absent, insert)).getOrNull(1)?.uri
        return saved?.takeIf { it.scheme == "content" && it.authority == CalendarContract.AUTHORITY &&
            it.pathSegments.size == 2 && it.pathSegments.first() == Calendars.CONTENT_URI.lastPathSegment
        }?.lastPathSegment?.toLongOrNull()?.takeIf { it > 0 }
    }
}

/** Read the exact approved operation key before and after one conditional provider transaction. */
internal fun createLocalCalendar(identity: LocalCalendarIdentity, read: () -> List<LocalCalendarRecord>, insert: () -> Long?): Long {
    fun unconfirmed(): Nothing = throw CalendarWriteProblem(
        "Android did not confirm the new calendar. Check Calendar before trying again.", outcomeUnknown = true,
    )
    val before = try {
        read()
    } catch (_: Exception) {
        throw CalendarWriteProblem("Android could not read the calendar list.")
    }
    if (before.isNotEmpty()) return before.singleOrNull()?.takeIf { it.confirms(identity) }?.id ?: unconfirmed()
    // A failed or interrupted provider reply can follow a committed write. Reconcile by exact key.
    val insertedId = try { insert() } catch (_: Exception) { null }
    val readBack = try { read().singleOrNull() } catch (_: Exception) { null }
    if (readBack == null || !readBack.confirms(identity) || (insertedId != null && insertedId != readBack.id)) unconfirmed()
    return readBack.id
}

internal fun includesCreatedCalendar(calendars: JsonElement?, saved: CalendarCollectionSaveResult, title: String): Boolean {
    val account = saved.accountId.removePrefix(LOCAL_CALENDAR_ACCOUNT_PREFIX)
    if (account == saved.accountId || account.isEmpty()) return false
    val rows = calendars as? JsonArray ?: return false
    val exact = rows.filterIsInstance<JsonObject>().singleOrNull { it["id"] == JsonPrimitive(saved.calendarId) } ?: return false
    return exact["account_type"] == JsonPrimitive(CalendarContract.ACCOUNT_TYPE_LOCAL) &&
        exact["account_name"] == JsonPrimitive(account) && exact["owner"] == JsonPrimitive(account) &&
        exact["name"] == JsonPrimitive(title) &&
        exact["access"] == JsonPrimitive(Calendars.CAL_ACCESS_OWNER) && exact["visible"] == JsonPrimitive(true)
}
