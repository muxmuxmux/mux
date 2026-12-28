package io.most.app

import android.provider.CalendarContract
import android.provider.CalendarContract.Calendars
import io.most.shared.CalendarCollectionDraft
import io.most.shared.CalendarCollectionSaveResult
import io.most.shared.CalendarWriteProblem
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class CalendarCollectionAndroidTest {
    private val draft = CalendarCollectionDraft(operationId = "operation-1", title = " Garden ", profileId = "profile-1")
    private val identity = LocalCalendarIdentity.from(draft)
    private val created = LocalCalendarRecord(
        42, identity.accountName, CalendarContract.ACCOUNT_TYPE_LOCAL, identity.providerName,
        "Garden", identity.accountName, Calendars.CAL_ACCESS_OWNER, true,
    )

    @Test
    fun stableIdentitySeparatesProfilesAndOperations() {
        assertEquals("Garden", identity.title)
        assertEquals(identity, LocalCalendarIdentity.from(draft))
        assertEquals("androidcalendar:LOCAL/mux-50135a426adc9d099a1a73d202e668afc2c43cf4adb651a15c7f210e68a8de07", identity.accountId)
        assertEquals("mux-calendar-187f0349dd12b6dc73d76d86f421cd454facccc36ef9a2ba6956b37abbb31102", identity.providerName)
        assertNotEquals(identity.accountId, LocalCalendarIdentity.from(draft.copy(profileId = "profile-2")).accountId)
        assertNotEquals(identity.providerName, LocalCalendarIdentity.from(draft.copy(operationId = "operation-2")).providerName)
        for (title in listOf(" ", "line\nfeed", "🗓".repeat(121))) {
            assertThrows(CalendarWriteProblem::class.java) { LocalCalendarIdentity.from(draft.copy(title = title)) }
        }
        assertThrows(CalendarWriteProblem::class.java) { LocalCalendarIdentity.from(draft.copy(profileId = "everything")) }
        assertEquals("🗓".repeat(120), LocalCalendarIdentity.from(draft.copy(title = "🗓".repeat(120))).title)
    }

    @Test
    fun lostProviderReplyReconcilesAndReplayDoesNotInsert() {
        var rows = emptyList<LocalCalendarRecord>()
        var attempts = 0
        val insert: () -> Long? = {
            attempts++
            rows = listOf(created)
            error("simulated lost provider reply")
        }
        assertEquals(42L, createLocalCalendar(identity, { rows }, insert))
        assertEquals(42L, createLocalCalendar(identity, { rows }, insert))
        assertEquals(1, attempts)
    }

    @Test
    fun ambiguousOrReboundProviderRowsNeverTriggerAnotherWrite() {
        for (rows in listOf(listOf(created, created.copy(id = 43)), listOf(created.copy(owner = "other")),
            listOf(created.copy(accountName = "other")),
            listOf(created.copy(accountType = "remote")), listOf(created.copy(title = "Different")),
            listOf(created.copy(visible = false)), listOf(created.copy(access = Calendars.CAL_ACCESS_READ)))) {
            val e = assertThrows(CalendarWriteProblem::class.java) {
                createLocalCalendar(identity, { rows }) { throw AssertionError("unexpected insert") }
            }
            assertTrue(e.outcomeUnknown)
        }
    }

    @Test
    fun missingInitialReadOrMismatchedInsertIdDoesNotReportSuccess() {
        val unreadable = assertThrows(CalendarWriteProblem::class.java) {
            createLocalCalendar(identity, { error("unreadable") }) { throw AssertionError("unexpected insert") }
        }
        assertFalse(unreadable.outcomeUnknown)
        var reads = 0
        val mismatched = assertThrows(CalendarWriteProblem::class.java) {
            createLocalCalendar(identity, { if (++reads == 1) emptyList() else listOf(created) }) { 43L }
        }
        assertTrue(mismatched.outcomeUnknown)
        val missing = assertThrows(CalendarWriteProblem::class.java) {
            createLocalCalendar(identity, { emptyList() }) { 42L }
        }
        assertTrue(missing.outcomeUnknown)
    }

    @Test
    fun exactCalendarMustBePresentInTheNormalSyncPayload() {
        val saved = CalendarCollectionSaveResult(calendarId = "42", accountId = identity.accountId)
        val exact = buildJsonObject {
            put("id", "42")
            put("name", "Garden")
            put("account_name", identity.accountName)
            put("account_type", CalendarContract.ACCOUNT_TYPE_LOCAL)
            put("owner", identity.accountName)
            put("access", Calendars.CAL_ACCESS_OWNER)
            put("visible", true)
        }
        assertTrue(includesCreatedCalendar(JsonArray(listOf(exact)), saved, "Garden"))
        assertFalse(includesCreatedCalendar(JsonArray(listOf(exact)), saved, "Renamed"))
        assertFalse(includesCreatedCalendar(JsonArray(listOf(exact)), saved.copy(accountId = "androidcalendar:remote/${identity.accountName}"), "Garden"))
        assertFalse(includesCreatedCalendar(JsonArray(listOf(exact)), saved.copy(calendarId = "43"), "Garden"))
        assertFalse(includesCreatedCalendar(JsonArray(listOf(exact, exact)), saved, "Garden"))
    }
}
