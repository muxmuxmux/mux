package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow

/** A route identifier and profile scope. Typed selections use the existing page-ask contract. */
class MuxPageContext internal constructor(
    val pageId: String,
    val profileId: String,
    internal val selection: MuxAIPageContext?,
    internal val mapCapture: MuxAIMapCapture? = null,
    private val visibleMessages: (() -> List<Long>)? = null,
) {
    internal fun reference() = selection ?: MuxAIPageContext(MuxAIPage.Generic, pageId = pageId)

    internal fun submittedReference() = visibleMessages?.let { reference().withVisibleMessageIds(it) } ?: reference()
}

object FloatingMuxAIPage {
    private val visible = MutableStateFlow<MuxPageContext?>(null)
    val current = visible.asStateFlow()
    private val activeProfile = MutableStateFlow<String?>(null)
    internal val profile = activeProfile.asStateFlow()
    private val profiles = MutableStateFlow<ProfileState?>(null)
    internal val profileState = profiles.asStateFlow()
    private val foregroundState = MutableStateFlow(false)
    internal val foreground = foregroundState.asStateFlow()
    private var page: MuxPageContext? = null

    internal fun currentChatForSystemAssistant(): MuxPageContext? =
        visible.value?.takeIf { snapshot ->
            !IncognitoState.on && snapshot.selection?.page in setOf(
                MuxAIPage.Chat, MuxAIPage.Email, MuxAIPage.GroupChat, MuxAIPage.PersonChat,
            )
        }

    internal fun stillShowsSystemAssistantPage(snapshot: MuxPageContext): Boolean =
        page === snapshot && activeProfile.value == snapshot.profileId && !IncognitoState.on

    fun setMuxForeground(value: Boolean) {
        foregroundState.value = value
        visible.value = page.takeIf { value }
    }

    internal fun publish(value: MuxPageContext?, profileId: String?, profileState: ProfileState? = null) {
        page = value
        profiles.value = profileState
        activeProfile.value = profileId
        visible.value = value.takeIf { foregroundState.value }
    }
}

internal data class MuxPageSelection(val context: MuxAIPageContext, val visibleMessages: (() -> List<Long>)?)

internal class MuxPageRoute {
    val selections = mutableStateMapOf<Any, MuxPageSelection>()
    val mapCaptures = mutableStateListOf<MuxAIMapCapture>()
    val nestedPages = mutableStateMapOf<Any, String>()
    fun selection(): MuxPageSelection? = selections.values.maxByOrNull {
        val context = it.context
        if (context.itemId != null || context.eventId != null || context.calendarOccurrence != null || context.placeId != null) 2 else 1
    }
}

internal val LocalMuxPageRoute = compositionLocalOf<MuxPageRoute?> { null }

@Composable
internal fun ReportMuxPageSelection(preview: MuxAIPagePreview?, visibleMessages: (() -> List<Long>)? = null) {
    val route = LocalMuxPageRoute.current ?: return
    val token = remember(route) { Any() }
    val active = LocalScreenActive.current && !IncognitoState.on
    val context = preview?.context?.takeIf { active }
    val currentMessages = rememberUpdatedState(visibleMessages)
    // Keep the active page identity stable while its timeline or viewport changes.
    val capture = remember(route, token) { { currentMessages.value?.invoke().orEmpty() } }
    SideEffect {
        if (context == null) route.selections.remove(token)
        else route.selections[token] = MuxPageSelection(context, capture.takeIf { visibleMessages != null })
    }
    DisposableEffect(route, token) { onDispose { route.selections.remove(token) } }
}

@Composable
internal fun ReportMuxPageId(pageId: String) {
    val route = LocalMuxPageRoute.current ?: return
    val token = remember(route) { Any() }
    val active = LocalScreenActive.current
    SideEffect {
        if (active) route.nestedPages[token] = pageId else route.nestedPages.remove(token)
    }
    DisposableEffect(route, token) { onDispose { route.nestedPages.remove(token) } }
}

internal fun Screen.muxPageId(): String = when (this) {
    Screen.Hub -> "inbox"
    is Screen.HubChannel -> "hub-channel"
    is Screen.FollowUpDetail -> "follow-up-detail"
    Screen.MuxAIActivity, is Screen.FollowUpReview -> "channel"
    is Screen.Channel -> "channel"
    Screen.Accounts -> "accounts"
    is Screen.EmailExportImport -> "email-export-import"
    Screen.EmailReader -> "channel" // Use the existing generic route when no eligible email is selected.
    Screen.MuxAccount -> "mux-account"
    Screen.MuxImport -> "mux-import"
    is Screen.ImportedArchive -> "imported-archive"
    is Screen.Login -> "login"
    Screen.TelegramSetup -> "telegram-setup"
    is Screen.TelegramAddSetup -> "telegram-add-setup"
    is Screen.Person -> "person"
    is Screen.Profile -> "profile"
    is Screen.DialContactProfile -> "dial-contact-profile"
    is Screen.ComparePeople -> "compare-people"
    is Screen.Activity -> "activity"
    is Screen.VoiceClone -> "voice-clone"
    is SearchAudienceReview -> "new-conversation"
    is Screen.CalendarDate -> "calendar-date"
    is Screen.CalendarEventDetails -> "calendar-event-details"
    is Screen.CalendarEventForm -> "calendar-event-form"
    is Screen.Group -> "group"
    is Screen.GroupProfile -> "group-profile"
    is Screen.LocalSendVerification -> "local-send-verification"
    is Screen.ThreadProfile -> "thread-profile"
    is Screen.EditGroup -> "edit-group"
    is Screen.EditPerson -> "edit-person"
    is Screen.Merge -> "merge"
    Screen.Suggestions -> "suggestions"
    Screen.Logs -> "logs"
    Screen.LiveShares -> "live-shares"
    Screen.Diagnostics -> "diagnostics"
    Screen.McpServer -> "mcp-server"
    Screen.McpActivityLog -> "mcp-activity-log"
    is Screen.McpClient -> "mcp-client"
    Screen.MuxAssistantProfile -> "mux-assistant-profile"
    is Screen.AccountSettings -> "account-settings"
    Screen.Labels -> "labels"
    Screen.Broadcasts -> "broadcasts"
    is Screen.Broadcast -> "broadcast"
    is Screen.Blast -> "blast"
    is Screen.EditBlast -> "edit-blast"
    Screen.VoiceSettings -> "voice-settings"
    Screen.TalkSettings -> "talk-settings"
    Screen.People -> "people"
    Screen.PeopleDirectory -> "people-directory"
    Screen.GraphSettings -> "graph-settings"
    Screen.Browser -> "browser"
    is Screen.GraphMap -> "graph-map"
    is Screen.GraphNetwork -> "graph-network"
    is Screen.GPhotosTimeline -> "gphotos-timeline"
    Screen.Profiles -> "profiles"
    is Screen.ProfileEdit -> "profile-edit"
    Screen.RetiredBuildChecks, Screen.RetiredNewConversation, Screen.RetiredNewBroadcast -> "hub"
    is Screen.Changelog -> "changelog"
    Screen.Settings -> "settings"
    is Screen.SettingsPage -> "settings-${section.key}"
    Screen.Licences -> "licences"
    is Screen.LicenceText -> "licence-text"
    is Screen.Connect -> "connect"
}
