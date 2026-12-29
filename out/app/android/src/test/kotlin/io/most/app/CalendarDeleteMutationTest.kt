package io.most.app

import io.most.shared.CalendarEditScope
import org.junit.Assert.assertEquals
import org.junit.Test

class CalendarDeleteMutationTest {
    @Test fun modifiedExceptionUsesCancellationAndNeverRemovesItsRowOrSeries() {
        val scopes = listOf(CalendarEditScope.Exception)
        assertEquals(listOf(CalendarDeleteMutation.CancelException),
            calendarDeleteMutations(scopes, true, false, true, true))
        assertEquals(emptyList<CalendarDeleteMutation>(),
            calendarDeleteMutations(scopes, true, false, false, true))
    }

    @Test fun recurrenceScopesDependOnSyncLinkAndCascadeEvidence() {
        val scopes = listOf(CalendarEditScope.Occurrence, CalendarEditScope.Future, CalendarEditScope.Series)
        assertEquals(listOf(CalendarDeleteMutation.CancelOccurrence, CalendarDeleteMutation.RemoveSeries),
            calendarDeleteMutations(scopes, true, true, false, true))
        assertEquals(listOf(CalendarDeleteMutation.RemoveSeries),
            calendarDeleteMutations(scopes, true, false, false, true))
        assertEquals(listOf(CalendarDeleteMutation.CancelOccurrence),
            calendarDeleteMutations(scopes, true, true, false, false))
        assertEquals(emptyList<CalendarDeleteMutation>(),
            calendarDeleteMutations(scopes, false, true, false, true))
    }
}
