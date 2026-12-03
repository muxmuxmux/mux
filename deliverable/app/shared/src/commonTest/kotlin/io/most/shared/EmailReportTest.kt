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
        assertEquals("Mute this thread in mux", mutedThreadOnly.single().title)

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
        val results = api.applyEmailReport(target, selection.actions, "").results
        val payload = calls.last().second
        assertEquals(JsonPrimitive(7), payload["item_id"])
        assertEquals(JsonPrimitive(8), payload["conversation_id"])
        assertEquals(JsonPrimitive("gmail:alice@example.com"), payload["account_id"])
        assertEquals(JsonPrimitive(true), payload["confirmed"])
        assertEquals(JsonArray(listOf(JsonPrimitive("mute"), JsonPrimitive("spam"))), payload["actions"])
        assertFalse(results.any { it.retryable })
        assertTrue(EmailReportOutcome("archive", "failed").retryable)
    }

    @Test
    fun choicesNameTheThreadTheyCover() {
        val single = emailReportChoices(EmailReportOptions(archive = true, spam = true, threadSize = 1))
        assertEquals("Archive this email", single.first { it.id == "archive" }.title)
        val thread = emailReportChoices(EmailReportOptions(archive = true, spam = true, threadSize = 4))
        assertEquals("Archive this thread (4 emails)", thread.first { it.id == "archive" }.title)
        assertEquals("This thread (4 emails) moves to Gmail Spam.", thread.first { it.id == "spam" }.description)
    }

    @Test
    fun pop3AndImapOfferOnlyALocalHideAndSayWhy() {
        val pop3 = emailReportChoices(EmailReportOptions(mute = true, hide = true, provider = "pop3", threadSize = 2))
        assertEquals(listOf("mute", "hide"), pop3.map { it.id })
        val hide = pop3.last()
        assertEquals("Hide this thread (2 emails) in mux", hide.title)
        assertTrue(hide.description.contains("POP3 has no server folders"))
        val imap = emailReportChoices(EmailReportOptions(hide = true, provider = "imap")).single()
        assertTrue(imap.description.contains("never moves mail on the server"))
    }

    @Test
    fun alreadyHandledStatesReadAsStatesNotErrors() {
        assertEquals(
            listOf("Already reported as spam", "Unsubscribed"),
            emailReportAlreadyLabels(listOf("spam", "unsubscribed")),
        )
        assertEquals(listOf("Already in Trash"), emailReportAlreadyLabels(listOf("trash")))
        assertEquals(listOf("Already archived"), emailReportAlreadyLabels(listOf("archived")))
        assertEquals(listOf("This email is no longer in this mailbox"), emailReportAlreadyLabels(listOf("removed", "future")))
        // An email in Spam offers only what still applies.
        assertTrue(emailReportChoices(EmailReportOptions(already = listOf("spam"))).isEmpty())
    }

    @Test
    fun aRealFailureSaysWhatFailed() {
        assertEquals("Couldn’t check the available actions: the selected email belongs to another account.",
            emailReportLoadError("the selected email belongs to another account"))
        assertEquals("Couldn’t check the available actions.", emailReportLoadError(null))
        assertEquals("Couldn’t check the available actions.", emailReportLoadError("  "))
    }

    @Test
    fun successDismissesAndAFailureKeepsEachResult() {
        val done = mapOf(
            "spam" to EmailReportOutcome("spam", "done"),
            "archive" to EmailReportOutcome("archive", "done", "Included in the move to Spam"),
            "unsubscribe" to EmailReportOutcome("unsubscribe", "done"),
        )
        assertEquals(EmailReportNext.Dismiss("Reported as spam · Unsubscribed", leaveScreen = true), emailReportNext(done, leftInbox = true))
        assertEquals(EmailReportNext.Dismiss("Muted", leaveScreen = false),
            emailReportNext(mapOf("mute" to EmailReportOutcome("mute", "done")), leftInbox = false))
        assertEquals(EmailReportNext.Dismiss("Archived", leaveScreen = false),
            emailReportNext(mapOf("archive" to EmailReportOutcome("archive", "done")), leftInbox = false))
        assertEquals("Hidden in mux", emailReportConfirmation(setOf("hide")))

        val partial = done + ("unsubscribe" to EmailReportOutcome("unsubscribe", "failed", "the unsubscribe option changed; reopen Report"))
        assertEquals(EmailReportNext.Stay, emailReportNext(partial, leftInbox = true))
        assertEquals(EmailReportNext.Stay, emailReportNext(mapOf("spam" to EmailReportOutcome("spam", "uncertain")), leftInbox = false))
        assertEquals(EmailReportNext.Stay, emailReportNext(emptyMap(), leftInbox = false))
    }

    @Test
    fun applyReadsWhetherTheThreadLeftTheInbox() = runTest {
        val api = Api(object : CoreClient {
            override val events: SharedFlow<JsonObject> = MutableSharedFlow()
            override suspend fun call(method: String, params: JsonObject): JsonElement =
                MostJson.parseToJsonElement("""{"results":[{"action":"archive","status":"done"}],"conversation_left_inbox":true}""")
        })
        val run = api.applyEmailReport(EmailReportTarget(1, 2, "gmail:alice@example.com"), setOf("archive"), "")
        assertTrue(run.conversationLeftInbox)
        assertEquals(EmailReportNext.Dismiss("Archived", leaveScreen = true),
            emailReportNext(run.results.associateBy { it.action }, run.conversationLeftInbox))
        val options = MostJson.decodeFromString(EmailReportOptions.serializer(),
            """{"mute":true,"already":["trash"],"provider":"gmail","thread_size":3,"thread_subject":"Offer"}""")
        assertEquals(listOf("trash"), options.already)
        assertEquals(3, options.threadSize)
        assertEquals("Offer", options.threadSubject)
    }
}
