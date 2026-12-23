package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal data class MuxAIAppNavigation(val conversation: Long, val profile: String, val turn: String) {
    companion object {
        fun from(event: JsonObject, chat: MuxAIChatState, profile: String): MuxAIAppNavigation? {
            if (event.type() != "muxai.navigation" || event["profile_id"] != JsonPrimitive(profile)) return null
            val conversation = event.long("conversation_id") ?: return null
            val turn = (event["turn_id"] as? JsonPrimitive)?.content.orEmpty()
            if (conversation <= 0 || conversation != chat.conversationId || turn.isEmpty() || chat.lastTurn != turn) return null
            return MuxAIAppNavigation(conversation, profile, turn)
        }
    }
}

@Serializable
internal data class MuxAIAppDestination(
    val kind: String,
    val id: Long = 0,
    val title: String = "",
    val key: String = "",
    val day: Long? = null,
    val event: MuxAIAppCalendarEvent? = null,
) {
    fun screen(calendarAvailable: Boolean = CalendarHook.workspaceAvailable): Screen? = when (kind) {
        "inbox" -> Screen.HubChannel(null)
        "browser" -> Screen.Browser
        "drafts" -> Screen.HubChannel(RailFilter.Drafts.channel)
        "matters" -> Screen.HubChannel(RailFilter.FollowUps.channel)
        "send_later" -> Screen.HubChannel(ScheduledChannel)
        "snoozed" -> Screen.HubChannel(RailFilter.Snoozed.channel)
        "archived" -> Screen.HubChannel(RailFilter.Archived.channel)
        "muted" -> Screen.HubChannel(RailFilter.Muted.channel)
        "mentions" -> Screen.HubChannel(RailFilter.Mentions.channel)
        "requests" -> Screen.HubChannel(RailFilter.Requests.channel)
        "photos" -> Screen.HubChannel(PhotosChannel)
        "calendar" -> if (calendarAvailable) Screen.HubChannel(CalendarChannel) else null
        "calendar_date" -> day?.takeIf { calendarAvailable }?.let { Screen.CalendarDate(it) }
        "map" -> if (id == 0L) Screen.GraphMap() else null
        "graph" -> Screen.GraphNetwork()
        "settings" -> if (key.isEmpty()) Screen.Settings else SettingsSection.byKey(key)?.target?.screen()
        "accounts" -> Screen.Accounts
        "people" -> Screen.PeopleDirectory
        "merge_suggestions" -> Screen.People
        "labels" -> Screen.Labels
        "broadcasts" -> Screen.Broadcasts
        "logs" -> Screen.Logs
        "diagnostics" -> Screen.Diagnostics
        "mcp_activity" -> Screen.McpActivityLog
        "live_shares" -> Screen.LiveShares
        "assistant_profile" -> Screen.MuxAssistantProfile
        "data_archive" -> Screen.MuxAccount
        "voice_settings" -> Screen.VoiceSettings
        "talk_settings" -> Screen.TalkSettings
        "changelog" -> Screen.Changelog(null)
        "licences" -> Screen.Licences
        "account" -> key.takeIf(String::isNotBlank)?.let { Screen.AccountSettings(it) }
        "conversation" -> if (id > 0) Screen.Channel(id, title) else null
        "group_profile" -> if (id > 0) Screen.GroupProfile(id) else null
        "thread_profile" -> if (id > 0) Screen.ThreadProfile(id, title) else null
        "person" -> if (id > 0) Screen.Profile(id) else null
        "person_activity" -> if (id > 0) Screen.Activity(id) else null
        "person_map" -> if (id > 0) Screen.GraphMap(focusPerson = id) else null
        "person_photos" -> if (id > 0) Screen.GPhotosTimeline(id, title) else null
        "matter" -> if (id > 0) Screen.FollowUpDetail(id) else null
        else -> null
    }

    suspend fun verifiedScreen(api: Api, profile: String, scope: String?, current: () -> Boolean = { true }): Screen? {
        if (!current()) return null
        if (kind != "calendar_event") return screen()
        val target = event ?: return null
        return api.confirmMuxAIEventNavigation(id, target, profile, current)?.let { Screen.CalendarEventDetails(scope, it) }
    }
}

@Serializable
internal data class MuxAIAppCalendarEvent(
    @SerialName("account_id") val accountId: String,
    @SerialName("calendar_id") val calendarId: String,
    @SerialName("event_id") val eventId: String,
    @SerialName("conversation_id") val conversationId: Long,
    val timestamp: Long,
    val start: Long,
    val end: Long,
    @SerialName("all_day") val allDay: Boolean = false,
    val uid: String = "",
    val surfaced: Boolean = false,
)

internal fun applyMuxAIAppNavigation(
    request: MuxAIAppNavigation, destination: Screen, stack: BackStack, floating: FloatingMuxAIState,
) {
    if ((stack.top.screen as? Screen.Channel)?.conversationId == request.conversation && !floating.expanded) {
        stack.replace(destination)
        floating.openFromNavigation(request.conversation)
    } else if (floating.expanded && stack.top.screen != destination) {
        stack.push(destination)
    }
}

@Composable
internal fun BindMuxAIAppNavigation(api: Api, profiles: ProfileState, stack: BackStack, chat: MuxAIChatState, floating: FloatingMuxAIState) {
    LaunchedEffect(floating, profiles.active, profiles.switches, IncognitoState.on) {
        if (floating.navigationConversation != null) floating.collapse()
    }
    LaunchedEffect(api, chat, floating, profiles, stack) {
        api.client.events.collect { event ->
            val profile = profiles.active
            chat.receive(event, profile)
            if (!profiles.loaded || IncognitoState.on || !FloatingMuxAIPage.foreground.value) return@collect
            val request = MuxAIAppNavigation.from(event, chat, profile) ?: return@collect
            val top = stack.top
            val expanded = floating.expanded
            if (!expanded && (top.screen as? Screen.Channel)?.conversationId != request.conversation) return@collect
            val switches = profiles.switches
            val privacy = IncognitoState.revision
            fun current(): Boolean = profiles.loaded && profiles.active == profile && profiles.switches == switches &&
                !IncognitoState.on && IncognitoState.revision == privacy && FloatingMuxAIPage.foreground.value &&
                stack.top.id == top.id && floating.expanded == expanded && chat.lastTurn == request.turn
            launch {
                val screen = try {
                    val response = api.client.request<MuxAIAppDestination?>("muxai.take_navigation", buildJsonObject {
                        put("conversation_id", request.conversation)
                        put("profile_id", request.profile)
                        put("turn_id", request.turn)
                    })
                    response?.verifiedScreen(api, profile, profiles.scopeId, ::current)
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    null
                } ?: return@launch
                if (current()) applyMuxAIAppNavigation(request, screen, stack, floating)
            }
        }
    }
}
