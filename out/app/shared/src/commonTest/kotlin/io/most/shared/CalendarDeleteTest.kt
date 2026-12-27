package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertSame
import kotlin.test.assertNull
import kotlinx.coroutines.runBlocking

class CalendarDeleteTest {
    private val calendar = WorkspaceCalendar("3", "androidcalendar:LOCAL/example", "example",
        shown = true, writable = true, accountType = "LOCAL")
    private val option = CalendarDeleteOption(CalendarOccurrence("7", "3", 1000, 2000, false, "Example"),
        calendar, CalendarDeleteScope.ThisEvent, "provider-revision", false)

    @Test fun selectionCancellationAndDuplicateConfirmationCannotReachTheWrite() {
        val selection = CalendarDeleteSelection()
        val series = option.copy(scope = CalendarDeleteScope.EntireSeries)
        selection.choose(series)
        assertNull(selection.confirm(option))
        selection.dismiss()
        assertNull(selection.confirm(series))
        selection.choose(series)
        assertEquals(series, selection.confirm(series))
        assertNull(selection.confirm(series))
    }

    @Test fun confirmationKeepsTheExactScopeTargetAndRevision() = runBlocking {
        val writes = mutableListOf<CalendarDeleteOption>()
        confirmCalendarDelete(option, { true }, { calendar }, { writes.add(it) })
        assertEquals(listOf(option), writes)
    }

    @Test fun deniedPermissionOrStaleProfileCalendarNeverWrites() = runBlocking {
        var writes = 0
        assertFailsWith<CalendarWriteProblem> {
            confirmCalendarDelete(option, { false }, { error("permission must be checked first") }, { writes++ })
        }
        for (current in listOf(null, calendar.copy(shown = false), calendar.copy(writable = false),
            calendar.copy(accountId = "other-account"), calendar.copy(id = "elsewhere"))) {
            assertFailsWith<CalendarWriteProblem> {
                confirmCalendarDelete(option, { true }, { current }, { writes++ })
            }
        }
        assertEquals(0, writes)
    }

    @Test fun uncertainProviderResultReachesTheCallerWithoutRetry() = runBlocking {
        val problem = CalendarWriteProblem("Unconfirmed", outcomeUnknown = true)
        var attempts = 0
        val caught = assertFailsWith<CalendarWriteProblem> {
            confirmCalendarDelete(option, { true }, { calendar }, { attempts++; throw problem })
        }
        assertSame(problem, caught)
        assertEquals(1, attempts)
    }
}
