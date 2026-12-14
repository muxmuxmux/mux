package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class AnalyzerActivityTest {
    @Test
    fun chatInputPreviewExpandsExactEvidenceAndCollapses() = runTest {
        val token = "mux-local://v1/fixture__token." + "A".repeat(43)
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("analyzer.activity", method)
                assertEquals("""{"profile_id":"work","preview_sources":true}""", params.toString())
                return Json.parseToJsonElement("""{"entries":[{"id":1,"ts":3,"phase":"model_started","reason":"","audited_input":true,
                    "evidence":[{"item_id":2,"conversation_id":4,"title":"Fixture conversation",
                    "network":"signal","link":"$token","preview":"The fictional source excerpt"}]}]}""")
            }
        })
        val activity = api.analyzerActivity("work", previewSources = true).entries.single()
        val evidence = activity.evidence
        assertTrue(activity.auditedInput)
        assertEquals("Input sources · 1 source", analyzerChatInput(evidence, true, expanded = false)?.label)
        assertEquals("Related sources · 1 source", analyzerChatInput(evidence, false, expanded = false)?.label)
        assertEquals("Fixture conversation", analyzerChatInput(evidence, true, expanded = false)?.caption)
        assertEquals(emptyList(), analyzerChatInput(evidence, true, expanded = false)?.expanded)
        assertEquals(evidence, analyzerChatInput(evidence, true, expanded = true)?.expanded)
        assertEquals("The fictional source excerpt", evidence.single().preview)
        assertEquals(null, analyzerChatInput(emptyList(), false, expanded = true))
    }

    @Test
    fun conversationRemovalClearsDisplayedSourceAndRejectsOlderRead() {
        val snapshot = AnalyzerActivity(entries = listOf(AnalyzerActivityEntry(
            1, 3, "model_started", "", evidence = listOf(FollowUpEvidence(4, 2, preview = "Private fictional preview")),
            auditedInput = true,
        )))
        for (event in listOf(
            """{"type":"conversation.removed","conversation_id":4}""",
            """{"type":"conversation.deleted","conversation_id":4}""",
            """{"type":"conversation.changed","conversation":{"id":4,"request":true}}""",
            """{"type":"analyzer.changed","profile_id":"work","access_changed":true}""",
        )) {
            val state = AnalyzerChatState().apply { activity = snapshot }
            val startedBeforeRemoval = state.accessEpoch
            state.onEvent(Json.decodeFromString<JsonObject>(event), "work")
            assertEquals(null, state.activity)
            assertTrue(state.reload.tryReceive().isSuccess)
            state.acceptRead(startedBeforeRemoval, snapshot)
            assertEquals(null, state.activity)
            val refreshed = AnalyzerActivity()
            state.acceptRead(state.accessEpoch, refreshed)
            assertEquals(refreshed, state.activity)
        }
    }

    @Test
    fun promptRequestsOnlyTheExactProfileAndActivity() = runTest {
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                assertEquals("analyzer.prompt", method)
                assertEquals("""{"profile_id":"fixture-profile","activity_id":8}""", params.toString())
                return Json.parseToJsonElement("""{"available":true,"template":"fixture instruction",
                    "summary_ids":[12,13],"omitted_summary_count":2,"followup_id":4,
                    "summaries":[{"id":12,"title":"Title at dispatch","summary":"Preview at dispatch"},
                    {"id":99,"title":"Unlisted fixture","summary":"Must not appear"}],"evidence":[]}""")
            }
        })
        val prompt = api.analyzerPrompt("fixture-profile", 8)
        assertEquals("fixture instruction", prompt.template)
        assertEquals(listOf(
            AnalyzerPromptSummary(12, "Title at dispatch", "Preview at dispatch"),
            AnalyzerPromptSummary(13),
        ), prompt.sentSummaries())
        assertEquals(listOf(AnalyzerPromptSummary(12)), AnalyzerPrompt(summaryIds = listOf(12)).sentSummaries())
        assertEquals(4L, prompt.followUpId)
        assertEquals(2, prompt.omittedSummaryCount)
    }

    @Test
    fun exactProfileScopeAndReviewRevisionAreSentAndPendingExplainsHost() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                return Json.parseToJsonElement(when (method) {
                    "analyzer.activity" -> """{"waiting":{"reason":"debouncing","pending":2,"next_eligible_ts":50},"entries":[
                        {"id":8,"ts":25,"phase":"rejected","reason":"invalid_output","model_invoked":true,"evidence":[]}]}"""
                    "analyzer.resolve" -> """{"clarification":"Please use accept or dismiss."}"""
                    else -> error(method)
                })
            }
        })
        val activity = api.analyzerActivity("work")
        assertEquals("Waiting for the next batch window", activity.waiting?.label)
        assertEquals(50L, activity.waiting?.nextEligible)
        assertEquals("The result failed validation", activity.entries.single().detail)
        assertTrue(activity.entries.single().modelInvoked)
        val review = AnalyzerReview(42, "opaque-token", "review", "Fixture", "", 25, FollowUpEvidence(12, 42))
        assertEquals("Please use accept or dismiss.", api.resolveAnalyzerReview("work", review, " accept ").clarification)
        assertEquals(listOf("analyzer.activity", "analyzer.resolve"), calls.map { it.first })
        assertEquals("""{"profile_id":"work"}""", calls.first().second.toString())
        assertEquals("""{"profile_id":"work","item_id":42,"review_revision":"opaque-token","text":"accept"}""",
            calls.last().second.toString())
    }
}
