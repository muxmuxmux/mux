package io.most.shared

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

/** A received calendar file's event card (views.md "Bubbles"): a file that cannot be read shows no card. */
class PlacesEventFileTest {
    private val event = CalEvent("Lunch with Alice", 1_800_000_000_000, 1_800_003_600_000)

    @Test
    fun aReadableFileGivesItsEvent() = runTest {
        assertEquals(event, calendarFileEvent({ "/lunch.ics" }, { "text of $it" }, { text -> event.takeIf { text == "text of /lunch.ics" } }))
        assertNull(calendarFileEvent({ null }, { error("nothing to read") }))
        assertNull(calendarFileEvent({ "/lunch.ics" }, { null }, { error("nothing to parse") }))
        assertNull(calendarFileEvent({ "/lunch.ics" }, { "not a calendar" }))
    }

    @Test
    fun aFailureGivesNoEvent() = runTest {
        assertNull(calendarFileEvent({ throw CoreError("Core is closed") }, { "" }))
        assertNull(calendarFileEvent({ "/lunch.ics" }, { error("unreadable") }))
        assertNull(calendarFileEvent({ "/lunch.ics" }, { "text" }, { throw NumberFormatException("bad date") }))
        assertFailsWith<CancellationException> { calendarFileEvent({ throw CancellationException("left the chat") }, { "" }) }
    }
}
