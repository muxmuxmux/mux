package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class EmailReportTest {
    @Test
    fun choicesFollowVerifiedCapabilitiesAndExplainTheirScope() {
        val mutedThreadOnly = emailReportChoices(EmailReportOptions(mute = true))
        assertEquals(listOf("mute"), mutedThreadOnly.map { it.id })
        assertEquals("Mute this thread in most", mutedThreadOnly.single().title)

        val gmail = EmailReportOptions(
            mute = true, archive = true, spam = true,
            unsubscribe = UnsubSender(address = "bob@example.com", method = "mailto", account = "alice@example.com"),
        )
        val choices = emailReportChoices(gmail)
        assertEquals(listOf("unsubscribe", "mute", "archive", "spam"), choices.map { it.id })
        assertTrue(choices.first().description.contains("sends an email from alice@example.com"))
        assertEquals(listOf("archive"), emailReportChoices(EmailReportOptions(archive = true)).map { it.id })
    }

    @Test
    fun verifiedSpamIncludesArchiveWhilePreservingTheEarlierManualChoice() {
        val usable = setOf("archive", "spam", "mute")
        val both = emailReportSelection(setOf("archive", "spam", "mute"), usable, spamIncludesArchive = true)
        assertTrue(both.isChecked("archive"))
        assertTrue(both.isIncluded("archive"))
        assertEquals(setOf("spam", "mute"), both.actions)
        assertEquals("done", both.archiveOutcome(EmailReportOutcome("spam", "done"))?.status)
        assertEquals("uncertain", both.archiveOutcome(EmailReportOutcome("spam", "uncertain"))?.status)
        assertNull(both.archiveOutcome(EmailReportOutcome("spam", "failed")))

        val wasChecked = emailReportSelection(setOf("archive", "mute"), usable, spamIncludesArchive = true)
        assertTrue(wasChecked.isChecked("archive"))
        assertFalse(wasChecked.isIncluded("archive"))
        val wasUnchecked = emailReportSelection(setOf("mute"), usable, spamIncludesArchive = true)
        assertFalse(wasUnchecked.isChecked("archive"))

        val independent = emailReportSelection(setOf("archive", "spam"), usable, spamIncludesArchive = false)
        assertFalse(independent.isIncluded("archive"))
        assertEquals(setOf("archive", "spam"), independent.actions)
    }

    @Test
    fun onlyExplicitlySelectedActionsAreAppliedToTheExactEmail() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = Api(object : CoreClient {
            override val events: SharedFlow<JsonObject> = MutableSharedFlow()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                return MostJson.parseToJsonElement(when (method) {
                    "email.report.options" -> """{"mute":true,"archive":true,"spam":true,"spam_includes_archive":true}"""
                    "email.report.apply" -> """{"results":[{"action":"mute","status":"done"},{"action":"spam","status":"uncertain"}]}"""
                    else -> error(method)
                })
            }
        })
        val target = EmailReportTarget(7, 8, "gmail:alice@example.com")
        val options = api.emailReportOptions(target)
        assertEquals(listOf("email.report.options"), calls.map { it.first })
        val selection = emailReportSelection(linkedSetOf("mute", "archive", "spam"), setOf("mute", "archive", "spam"), options.spamIncludesArchive)
        assertTrue(selection.isIncluded("archive"))
        val results = api.applyEmailReport(target, selection.actions, "")
        val payload = calls.last().second
        assertEquals(JsonPrimitive(7), payload["item_id"])
        assertEquals(JsonPrimitive(8), payload["conversation_id"])
        assertEquals(JsonPrimitive("gmail:alice@example.com"), payload["account_id"])
        assertEquals(JsonPrimitive(true), payload["confirmed"])
        assertEquals(JsonArray(listOf(JsonPrimitive("mute"), JsonPrimitive("spam"))), payload["actions"])
        assertFalse(results.any { it.retryable })
        assertTrue(EmailReportOutcome("archive", "failed").retryable)
    }
}
