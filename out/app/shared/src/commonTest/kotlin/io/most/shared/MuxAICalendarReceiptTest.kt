package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class MuxAICalendarReceiptTest {
    @Test
    fun exactEventOccurrenceIsRequiredBeforeOpening() = runTest {
        val receipt = MuxAICalendarEventReceipt(GlobalProfileId, "fixture-account", "7", "42",
            "Work", "Planning", 1_800_000L, 3_600_000L, "UTC")
        val expected = receipt.occurrence()
        val oldAccess = CalendarHook.access.value
        val oldOccurrences = CalendarHook.occurrences
        var workspace = WorkspaceCalendar(receipt.calendarId, accountId = receipt.accountId, shown = true)
        var occurrences = emptyList<CalendarOccurrence>()
        var reads = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("calendar.workspace", method)
                assertEquals(JsonPrimitive(GlobalProfileId), params["profile_id"])
                return MostJson.encodeToJsonElement(CalendarWorkspace(listOf(workspace)))
            }
        })
        try {
            CalendarHook.access.value = CalendarAccess.On
            CalendarHook.occurrences = { ids, _, _, zone ->
                assertEquals(setOf("7"), ids)
                assertEquals("UTC", zone)
                reads++
                occurrences
            }
            assertNull(api.confirmCalendarReceipt(receipt, "other-profile"))
            workspace = workspace.copy(accountId = "other-account")
            assertNull(api.confirmCalendarReceipt(receipt, GlobalProfileId))
            assertEquals(0, reads)
            workspace = workspace.copy(accountId = receipt.accountId)
            assertNull(api.confirmCalendarReceipt(receipt, GlobalProfileId))
            occurrences = listOf(expected.copy(eventId = "43"), expected.copy(providerStart = expected.start + 1),
                expected.copy(providerEnd = expected.end + 1), expected.copy(cancelled = true))
            assertNull(api.confirmCalendarReceipt(receipt, GlobalProfileId))
            occurrences = listOf(expected, expected)
            assertNull(api.confirmCalendarReceipt(receipt, GlobalProfileId))
            occurrences = listOf(expected)
            assertEquals(CalendarEventReference.Occurrence(expected, receipt.accountId, "UTC"),
                api.confirmCalendarReceipt(receipt, GlobalProfileId))
        } finally {
            CalendarHook.access.value = oldAccess
            CalendarHook.occurrences = oldOccurrences
        }
    }
}
