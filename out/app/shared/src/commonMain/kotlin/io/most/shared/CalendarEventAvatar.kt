package io.most.shared

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

enum class CalendarEventAvatarKind(val glyph: ImageVector, val backgroundArgb: Long, val foregroundArgb: Long) {
    Calendar(Glyphs.Event, 0xffdce4f4, 0xff35476c),
    Birthday(Glyphs.EventBirthday, 0xffffd8e3, 0xff79244b),
    Anniversary(Glyphs.EventAnniversary, 0xfff4daf5, 0xff69346f),
    Holiday(Glyphs.EventHoliday, 0xfff8e0a9, 0xff624700),
    Travel(Glyphs.Plane, 0xffd6e9ff, 0xff154d79),
}

private val holidayTitle = Regex(
    """^(?:New Year['’]s Day|Christmas Day|Boxing Day|Canada Day|Independence Day|Thanksgiving(?: Day)?|Easter (?:Sunday|Monday)|Good Friday|Labou?r Day|Remembrance Day|Veterans Day|Memorial Day|National Day for Truth and Reconciliation|Jour de l['’]An|Fête du Canada|Lundi de Pâques|Vendredi saint|Fête du Travail|Noël)$""",
    RegexOption.IGNORE_CASE,
)

fun calendarEventAvatarKind(title: String, eventType: String = "", allDay: Boolean = false): CalendarEventAvatarKind =
    when (eventType) {
        "birthday" -> CalendarEventAvatarKind.Birthday
        "anniversary" -> CalendarEventAvatarKind.Anniversary
        "holiday" -> CalendarEventAvatarKind.Holiday
        else -> when (calendarOccasion(title)) {
            EventOccasion.Birthday -> CalendarEventAvatarKind.Birthday
            EventOccasion.Anniversary -> CalendarEventAvatarKind.Anniversary
            EventOccasion.Travel -> CalendarEventAvatarKind.Travel
            null -> if (allDay && holidayTitle.matches(title.trim())) CalendarEventAvatarKind.Holiday
                else CalendarEventAvatarKind.Calendar
        }
    }

private val localCalendarPicture = Regex("""mxc://most\.local/[0-9a-f]{64}""")

/** Try these in order and keep the first locally decodable picture. */
fun calendarEventAvatarUris(pictureUri: String, members: List<AvatarMember>): List<String> =
    (listOf(pictureUri) + members.asSequence().filter { it.personId > 0 }.take(4).map { it.avatar }.toList())
        .filter(localCalendarPicture::matches).distinct()

@Composable
internal fun rememberNativeCalendarAvatarMembers(
    api: Api, event: CalendarOccurrence, calendar: WorkspaceCalendar?, participants: List<EventPerson> = emptyList(),
): List<AvatarMember> {
    val profiles = LocalProfiles.current
    val profile = profiles?.takeIf { it.loaded }?.activeProfile?.id
    val emails = remember(event.organizer, participants) {
        val resources = participants.filter { it.role == "resource" }.map { it.email.trim().lowercase() }.toSet()
        (listOf(event.organizer) + participants.map { it.email }).mapNotNull(::calendarGuestEmail)
            .filterNot { it.lowercase() in resources }.distinctBy { it.lowercase() }.take(8)
    }
    var members by remember(api, profile, event.key, calendar, emails) { mutableStateOf(emptyList<AvatarMember>()) }
    LaunchedEffect(api, profile, event.key, calendar, emails) {
        if (profile == null || calendar == null || !calendar.shown || calendar.subscription ||
            calendar.id != event.calendarId || emails.isEmpty()) return@LaunchedEffect
        members = try {
            api.client.request("calendar.participant_avatars", buildJsonObject {
                put("profile_id", profile)
                put("calendar_id", calendar.id)
                put("account_id", calendar.accountId)
                put("emails", JsonArray(emails.map(::JsonPrimitive)))
            })
        } catch (e: Exception) {
            e.rethrowCancellation()
            emptyList()
        }
    }
    return members
}

@Composable
internal fun CalendarAvatar(
    api: Api, title: String, kind: CalendarEventAvatarKind, pictureUri: String, members: List<AvatarMember>, size: Int,
) {
    if (members.isNotEmpty()) {
        val localMembers = remember(members) { members.map { member ->
            member.copy(avatar = member.avatar.takeIf(localCalendarPicture::matches).orEmpty())
        } }
        MemberAvatarCollage(title, localMembers, api, size, prioritizeMissing = false)
        return
    }
    val uri = pictureUri.takeIf(localCalendarPicture::matches)
    var image by remember(api, uri, size) { mutableStateOf<ImageBitmap?>(null) }
    LaunchedEffect(api, uri, size) {
        image = uri?.let { avatarBitmap(api, it, size * 2) }
    }
    val modifier = Modifier.size(size.dp).clip(CircleShape)
    val current = image
    if (current != null) Image(current, null, modifier, contentScale = ContentScale.Crop)
    else Box(modifier.background(Color(kind.backgroundArgb)), contentAlignment = Alignment.Center) {
        Icon(kind.glyph, null, Modifier.size((size / 2).dp), tint = Color(kind.foregroundArgb))
    }
}
