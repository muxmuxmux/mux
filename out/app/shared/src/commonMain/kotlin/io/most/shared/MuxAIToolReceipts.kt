package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable

internal val LocalOpenMuxAIToolSource = staticCompositionLocalOf<((String, MuxAILinkDestination, String) -> Unit)?> { null }

@Serializable
data class MuxAICalendarEventReceipt(
    val profileId: String,
    val accountId: String,
    val calendarId: String,
    val eventId: String,
    val calendar: String,
    val title: String,
    val start: Long,
    val end: Long,
    val zone: String,
    val allDay: Boolean = false,
) {
    internal fun occurrence(): CalendarOccurrence = CalendarOccurrence(
        eventId, calendarId, start, end, allDay, title = title, zone = zone,
        providerStart = if (allDay) calendarDay(start, zone) * CalendarDayMs else start,
        providerEnd = if (allDay) calendarDay(end, zone) * CalendarDayMs else end,
    )
}

@Composable
internal fun MuxAICalendarReceiptCard(
    api: Api, receipt: MuxAICalendarEventReceipt, beforeOpen: () -> Unit = {}, showHeading: Boolean = true,
) {
    val profile = LocalProfiles.current?.takeIf { it.loaded }?.active ?: return
    if (profile != receipt.profileId) return
    val open = LocalCalendarOpenEvent.current
    val active = LocalScreenActive.current
    val access by CalendarHook.access.collectAsState()
    val calendarChange by CalendarHook.changed.collectAsState()
    val verified by produceState<CalendarEventReference.Occurrence?>(null, api, receipt, profile, active, access, calendarChange) {
        value = null
        if (active && access == CalendarAccess.On) {
            value = try { api.confirmCalendarReceipt(receipt, profile) }
            catch (e: Exception) { e.rethrowCancellation(); null }
        }
    }
    val reference = verified?.takeIf { active && access == CalendarAccess.On }
    Column(Modifier.padding(horizontal = 8.dp, vertical = 3.dp)) {
        if (showHeading) Text("Event created", style = MaterialTheme.typography.labelSmall)
        CalendarCompactEvent(api, reference?.event ?: receipt.occurrence(), emptyList(), receipt.zone, receipt.calendar,
            MaterialTheme.colorScheme.primary, onOpen = if (reference != null && open != null) ({ beforeOpen(); open(reference) }) else null,
            meetingAction = null, meetingLabel = "")
        if (reference == null) Text("Event details aren’t available yet.", style = MaterialTheme.typography.bodySmall)
    }
}
