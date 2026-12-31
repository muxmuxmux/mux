package io.most.shared

import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put
import kotlin.io.encoding.Base64
import kotlin.io.encoding.ExperimentalEncodingApi

@Serializable
internal enum class MuxAIPage {
    @SerialName("generic") Generic,
    @SerialName("chat") Chat,
    @SerialName("email") Email,
    @SerialName("person_chat") PersonChat,
    @SerialName("person_profile") PersonProfile,
    @SerialName("group_chat") GroupChat,
    @SerialName("group_profile") GroupProfile,
    @SerialName("calendar") Calendar,
    @SerialName("map") Map,
}

@Serializable
internal data class MuxAIPageContext(
    val page: MuxAIPage,
    val conversationId: Long? = null,
    val personId: Long? = null,
    val groupId: Long? = null,
    val conversationIds: List<Long>? = null,
    val itemId: Long? = null,
    val eventId: Long? = null,
    val calendarOccurrence: MuxAICalendarOccurrence? = null,
    val date: String? = null,
    val placeId: String? = null,
    val latitude: Double? = null,
    val longitude: Double? = null,
    val placeLabel: String? = null,
    val viewport: MuxAIMapViewport? = null,
    @SerialName("page_id") val pageId: String? = null,
    val recentMessageIds: List<Long>? = null,
)

@Serializable
internal data class MuxAICalendarOccurrence(val accountId: String, val calendarId: String, val eventId: String, val start: Long)

private const val MuxAIRecentMessageLimit = 8

internal fun MuxAIPageContext.withVisibleMessageIds(read: () -> List<Long>): MuxAIPageContext {
    if (page !in setOf(MuxAIPage.Chat, MuxAIPage.PersonChat, MuxAIPage.GroupChat)) return this
    val ids = read().asSequence().filter { it > 0 }.distinct().take(MuxAIRecentMessageLimit).toList()
    return if (ids.isEmpty()) this else copy(recentMessageIds = ids)
}

internal fun MuxAIPageContext.visibleMessageIds(
    visibleRows: Set<Any>, items: Sequence<Item>, key: (Item) -> Any,
): List<Long> {
    if (visibleRows.isEmpty()) return emptyList()
    val routes = conversationId?.let(::setOf) ?: conversationIds.orEmpty().toSet()
    return items.filter {
        it.id > 0 && it.kind == "message" && !it.redacted && !it.archiveReadOnly &&
            it.conversationId in routes && key(it) in visibleRows
    }.map { it.id }.distinct().take(MuxAIRecentMessageLimit).toList()
}

internal fun LazyListState.visibleMuxMessageRows(): Set<Any> =
    layoutInfo.visibleItemsInfo.filter { it.size > 0 }.mapTo(mutableSetOf()) { it.key }

internal data class MuxAIPagePreview(val context: MuxAIPageContext, val label: String)

@Serializable
internal data class MuxAIPageTurn(val conversationId: Long, val turnId: String, val itemId: String)

@OptIn(ExperimentalEncodingApi::class)
internal suspend fun Api.askMuxAIFromPage(
    profileId: String, context: MuxAIPageContext, text: String, image: MuxAIMapImage? = null,
): MuxAIPageTurn = client.request("muxai.ask_from_page", buildJsonObject {
    put("profile_id", profileId)
    put("text", text)
    put("context", MostJson.encodeToJsonElement(context))
    if (image != null) put("map_png", Base64.encode(image.png))
})

private val MuxAIExcludedContextNetworks = setOf(MuxAINetwork, PhoneNetwork, ArrivalsNetwork, TrackingNetwork)

internal fun muxAIChannelPage(conversation: Conversation?, features: ChatFeatures): MuxAIPagePreview? {
    val channel = conversation ?: return null
    if (features.incognito || channel.archiveReadOnly || channel.network == MuxAINetwork) return null
    val page = when (channel.kind) {
        "email_thread" -> MuxAIPage.Email
        "dm", "group" -> MuxAIPage.Chat
        else -> return null
    }
    if (channel.network in MuxAIExcludedContextNetworks) return null
    return MuxAIPagePreview(MuxAIPageContext(page, conversationId = channel.id),
        channel.title.ifBlank { if (page == MuxAIPage.Email) "Email thread" else "Conversation" })
}

internal fun muxAIPersonPage(person: PersonDetail?, page: MuxAIPage, privateChat: Boolean = false): MuxAIPagePreview? {
    if (person == null || person.id <= 0 || privateChat || isMuxAssistantPerson(person)) return null
    return MuxAIPagePreview(MuxAIPageContext(page, personId = person.id), person.displayName.ifBlank { "Contact" })
}

internal fun muxAIPersonChatPage(
    person: PersonDetail?, privateChat: Boolean, visible: List<PersonChannel>,
): MuxAIPagePreview? {
    val preview = muxAIPersonPage(person, MuxAIPage.PersonChat, privateChat) ?: return null
    val ids = visible.asSequence()
        .filter { it.id > 0 && it.kind == "dm" && !it.archiveReadOnly && it.network !in MuxAIExcludedContextNetworks }
        .map { it.id }.distinct().take(24).toList()
    return preview.copy(context = preview.context.copy(conversationIds = ids.takeIf { it.isNotEmpty() }))
}

internal fun muxAIGroupPage(
    group: GroupDetail?, page: MuxAIPage, networks: List<String> = emptyList(), accountIds: List<String> = emptyList(),
): MuxAIPagePreview? {
    if (group == null || group.id <= 0) return null
    val ids = group.conversations.asSequence()
        .filter { it.id > 0 && !it.archiveReadOnly && it.network !in MuxAIExcludedContextNetworks &&
            (networks.isEmpty() || it.network in networks) && (accountIds.isEmpty() || it.accountId in accountIds) }
        .map { it.id }.distinct().take(24).toList()
    if (ids.isEmpty()) return null
    return MuxAIPagePreview(MuxAIPageContext(page, groupId = group.id, conversationIds = ids),
        group.title.ifBlank { "Group" })
}

internal fun muxAICalendarPage(
    day: Long, label: String, eventId: Long? = null, occurrence: CalendarEventReference.Occurrence? = null,
): MuxAIPagePreview {
    val parts = calendarDateParts(day)
    val date = "${parts.year.toString().padStart(4, '0')}-${parts.month.toString().padStart(2, '0')}-${parts.day.toString().padStart(2, '0')}"
    val item = eventId?.takeIf { it > 0 }
    val native = occurrence?.takeIf {
        item == null && it.accountId.isNotBlank() && it.event.calendarId.isNotBlank() && it.event.eventId.isNotBlank()
    }?.let { MuxAICalendarOccurrence(it.accountId, it.event.calendarId, it.event.eventId, it.event.start) }
    return MuxAIPagePreview(MuxAIPageContext(MuxAIPage.Calendar, date = date, eventId = item, calendarOccurrence = native),
        label.ifBlank { date })
}

internal fun muxAIMapPage(
    personId: Long? = null, personLabel: String = "", placeId: String? = null,
    location: MapsTarget? = null, locationLabel: String = "", protectedLocation: Boolean = false,
): MuxAIPagePreview {
    if (protectedLocation) return MuxAIPagePreview(MuxAIPageContext(MuxAIPage.Map), "Map")
    val id = personId?.takeIf { it > 0 }
    val point = location?.mapPoint()?.takeIf { it.lat in -90.0..90.0 && it.lon in -180.0..180.0 }
    val place = locationLabel.ifBlank { location?.label.orEmpty() }.trim().take(160)
    val context = MuxAIPageContext(MuxAIPage.Map, personId = id,
        placeId = placeId?.takeIf { id != null && it.isNotBlank() },
        latitude = point?.lat, longitude = point?.lon, placeLabel = place.ifBlank { null })
    return MuxAIPagePreview(context, listOf(personLabel.takeIf { id != null }.orEmpty(), place)
        .filter(String::isNotBlank).distinct().joinToString(" · ").ifBlank { "Map" })
}

@Composable
internal fun rememberMuxAIPagePrivate(api: Api, conversationId: Long?): Boolean {
    if (conversationId == null) return false
    return key(api, conversationId, IncognitoState.revision) {
        val isPrivate by produceState(true) {
            value = try { api.features(conversationId).let { !it.known || it.incognito } }
            catch (e: Exception) { e.rethrowCancellation(); true }
        }
        isPrivate
    }
}

internal fun muxAIPageTurnItems(items: List<Item>, userId: String): List<Item> {
    val start = items.indexOfFirst { it.muxAI()?.id == userId }
    if (start < 0) return emptyList()
    return items.drop(start + 1).takeWhile { it.muxAI()?.kind != "user" }
}
