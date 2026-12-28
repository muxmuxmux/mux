package io.most.app

import android.content.Context
import android.graphics.Bitmap
import io.most.shared.AvatarMember
import io.most.shared.MostJson
import io.most.shared.calendarEventAvatarUris
import io.most.shared.request
import io.most.shared.rethrowCancellation
import java.util.concurrent.atomic.AtomicReference
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class CalendarReminderAvatarKey(
    val itemId: Long,
    val profileId: String,
    val revision: String,
    val generation: Long,
)

/**
 * The service prepares artwork on IO. Posting reads only a previously prepared bitmap.
 * An invalidation during preparation prevents that batch from putting old photos back.
 */
internal class CalendarReminderArtwork<T> {
    class Snapshot<T>(val pictures: Map<CalendarReminderAvatarKey, T>)
    private val current = AtomicReference(Snapshot<T>(emptyMap()))

    fun snapshot(): Snapshot<T> = current.get()
    fun invalidate() { current.set(Snapshot(emptyMap())) }

    fun replace(start: Snapshot<T>, pictures: Map<CalendarReminderAvatarKey, T>) {
        current.compareAndSet(start, Snapshot(pictures.toMap()))
    }

    operator fun get(key: CalendarReminderAvatarKey): T? = current.get().pictures[key]
}

internal class CalendarReminderAvatars(private val context: Context) {
    private val artwork = CalendarReminderArtwork<Bitmap>()

    fun invalidate() = artwork.invalidate()

    suspend fun prepare() {
        if (!PhoneCalendar.granted(context)) {
            invalidate()
            return
        }
        val start = artwork.snapshot()
        val candidates = AndroidCore.request<List<CalendarReminderAvatarKey>>("calendar.reminder_avatar_candidates")
        val prepared = buildMap {
            for (key in candidates) {
                val picture = start.pictures[key] ?: try {
                    val members = AndroidCore.request<List<AvatarMember>>("calendar.event_avatars", buildJsonObject {
                        put("item_id", key.itemId)
                        put("profile_id", key.profileId)
                    })
                    calendarEventAvatarUris("", members)
                        .firstNotNullOfOrNull { Notifications.prepareCalendarReminderPicture(context, it) }
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    null
                }
                if (picture != null) put(key, picture)
            }
        }
        artwork.replace(start, prepared)
    }

    fun ready(event: JsonObject): Bitmap? {
        val value = event["avatar_key"] ?: return null
        val key = runCatching { MostJson.decodeFromJsonElement(CalendarReminderAvatarKey.serializer(), value) }
            .getOrNull() ?: return null
        return artwork[key]
    }
}
