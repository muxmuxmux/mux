package io.most.app

import io.most.shared.CalendarDeleteScope
import io.most.shared.CalendarEditScope

internal enum class CalendarDeleteMutation(val scope: CalendarDeleteScope) {
    RemoveEvent(CalendarDeleteScope.ThisEvent),
    CancelOccurrence(CalendarDeleteScope.ThisEvent),
    CancelException(CalendarDeleteScope.ThisEvent),
    RemoveSeries(CalendarDeleteScope.EntireSeries),
}

internal fun calendarDeleteMutations(
    editScopes: List<CalendarEditScope>,
    organizer: Boolean,
    syncedSeries: Boolean,
    syncedExceptionLink: Boolean,
    canRemoveRelatedExceptions: Boolean,
): List<CalendarDeleteMutation> = buildList {
    // Permission to edit another organizer's event does not establish permission to cancel it.
    if (!organizer) return@buildList
    when {
        CalendarEditScope.Single in editScopes -> add(CalendarDeleteMutation.RemoveEvent)
        CalendarEditScope.Occurrence in editScopes && syncedSeries -> add(CalendarDeleteMutation.CancelOccurrence)
        CalendarEditScope.Exception in editScopes && syncedExceptionLink -> add(CalendarDeleteMutation.CancelException)
    }
    if (CalendarEditScope.Series in editScopes && canRemoveRelatedExceptions) add(CalendarDeleteMutation.RemoveSeries)
}
