package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class CalendarEventPageTest {
    @Test
    fun editorNavigationRestoresOnlyExactEventTargetAndProfile() {
        val occurrence = CalendarOccurrence("25", "5", 1_800_000_000_000, 1_800_003_600_000, false, "Workshop",
            uid = "example-event")
        val target = CalendarEventTarget("5", "example-account", "25", occurrence.uid,
            occurrence.providerStart, occurrence.providerEnd, CalendarEditScope.Exception, "revision")
        val route = Screen.CalendarEventForm("work", 20_000, "America/Toronto", target).also {
            it.initialSettings = CalendarWorkspace(listOf(WorkspaceCalendar("5", "example-account", "alice@example.com", "Work")))
        }
        val restored = BackStack.restore(BackStack(Screen.Hub, route).save())!!.top.screen as Screen.CalendarEventForm
        assertEquals(route, restored)
        assertNull(restored.initialSettings)
        assertTrue(restored.target!!.matches(occurrence))
        assertFalse(restored.target!!.matches(occurrence.copy(providerStart = occurrence.providerStart + 1000)))
        assertFalse(restored.target!!.matches(occurrence.copy(uid = "unrelated")))
    }
}
