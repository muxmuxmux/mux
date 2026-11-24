package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import kotlinx.coroutines.launch

/**
 * The phone's own notification permission for most, and the full-screen permission calls need, each
 * with its state and a way to Android's page for it (views.md "Notification settings").
 */
@Composable
expect fun NotificationPermissionRows()

/**
 * Settings → Notifications (views.md "Notification settings"): everything that decides what notifies,
 * on one page. Switches act here; a row whose setting lives on another page names that page.
 */
@Composable
fun NotificationsPage(api: Api, nav: SettingsNav) {
    val scope = rememberCoroutineScope()
    val profiles = LocalProfiles.current
    val accounts = LocalAccounts.current
    var requestsNotify by remember { mutableStateOf<Boolean?>(null) }
    var graph by remember { mutableStateOf<GraphStatus?>(null) }
    var replies by remember { mutableStateOf<ReplySettings?>(null) }
    var reminders by remember { mutableStateOf<Boolean?>(null) }
    var missedCalls by remember { mutableStateOf<Boolean?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val calendar = accounts.firstOrNull { it.kind == "calendar" }
    val callLog = accounts.firstOrNull { it.network == "androidcalllog" }
    LaunchedEffect(api, calendar?.id, callLog?.id) {
        requestsNotify = runCatching { api.requests().notify }.getOrNull()
        graph = runCatching { api.graphStatus() }.getOrNull()
        replies = runCatching { api.replySettings() }.getOrNull()
        if (calendar != null) reminders = runCatching { api.calendarSettings().reminders }.getOrNull()
        if (callLog != null) missedCalls = runCatching { api.callHistoryNotifyMissed() }.getOrNull()
    }
    fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message ?: "That did not work" }
        }
    }
    error?.let { SettingsRow(it) }

    SettingsHeader("This phone")
    NotificationPermissionRows()

    // Quiet hours apply to every profile (views.md "Profile notifications").
    SettingsHeader(settingsItem("quiet-hours").label)
    if (profiles != null) QuietHoursSection(profiles.quiet) { q -> act { api.setQuietHours(q); profiles.load() } }

    // Each profile's own notifications are in its editor; the row says what they are now.
    if (profiles != null) {
        SettingsHeader(settingsItem("profile-notifications").label)
        for (p in listOf(profiles.global) + profiles.custom) {
            SettingsRow(p.name, notificationSummary(p), onClick = { nav.open(Screen.ProfileEdit(p.id)) })
        }
    }

    // Each account: its switch here, its sound and importance in its settings.
    val notifying = accounts.filter { it.kind != "calendar" && it.kind != "files" }
    if (notifying.isNotEmpty()) {
        SettingsHeader(settingsItem("account-notifications").label)
        for (acc in notifying.sortedWith(compareBy({ networkLabel(it.network) }, { accountDisplayName(it) }))) {
            SettingsSwitchRow(accountDisplayName(acc),
                networkLabel(acc.network) + if (acc.prefs.muted) " · Muted: messages still arrive, silently" else " · Tap for sound and importance",
                !acc.prefs.muted, onClick = { nav.open(Screen.AccountSettings(acc.id)) }) { on ->
                act { api.setAccountMuted(acc.id, !on) }
            }
        }
    }

    SettingsHeader("What else notifies")
    SettingsSwitchRow(settingsItem("requests").label, "Message requests, friend requests and invitations",
        requestsNotify ?: true, enabled = requestsNotify != null) { on ->
        requestsNotify = on
        act { api.setRequestsNotify(on) }
    }
    SettingsLinkRow("codes", nav, "Their own notification with Copy, and what is never a code")
    val g = graph
    val graphOn = g?.state == "on"
    SettingsSwitchRow(settingsItem("birthdays").label,
        if (graphOn) "At 9:00, one notification per birthday of the day" else "Needs Graph to be on",
        g?.notifyBirthdays == true, enabled = graphOn) { on -> act { graph = api.graphNotify(on) } }
    SettingsSwitchRow(settingsItem("in-town").label,
        if (graphOn) "At 9:00 when a calendar event brings someone who lives elsewhere to your city" else "Needs Graph to be on",
        g?.notifyInTown == true, enabled = graphOn) { on -> act { graph = api.graphNotify(on, "in_town") } }
    // Settings kept on their own feature's page: the row shows the value and names the page.
    calendar?.let { acc ->
        SettingsRow(settingsItem("event-reminders").label, "Set in the ${accountDisplayName(acc)} calendar's settings",
            value = reminders?.let { if (it) "On" else "Off" }, onClick = { nav.open(Screen.AccountSettings(acc.id)) },
            trailingIcon = SettingsGlyphs.Shortcut)
    }
    callLog?.let { acc ->
        SettingsRow(settingsItem("missed-calls").label, "Set in the call history's settings",
            value = missedCalls?.let { if (it) "On" else "Off" }, onClick = { nav.open(Screen.AccountSettings(acc.id)) },
            trailingIcon = SettingsGlyphs.Shortcut)
    }
    SettingsLinkRow("replies-in-notifications", nav, value = replies?.let { if (it.system || (it.learned && it.notifications)) "On" else "Off" })
}
