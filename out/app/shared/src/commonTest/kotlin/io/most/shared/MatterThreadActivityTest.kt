package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class MatterThreadActivityTest {
    @Test
    fun onlyTheExactOriginalCreationAppearsAsAStatusEntry() {
        val fields = FollowUpCreation("First notes", "First summary", "First next step")
        val stored = FollowUpThreadEntry(1, 1, 4, "update", text = "Created Matter", status = "matter_created", creation = fields)
        assertEquals(MatterThreadActivity("Matter created", creation = fields), stored.matterActivity())
        assertEquals(MatterThreadActivity("Matter created"), stored.copy(status = "", text = "Created follow-up").matterActivity())
        assertEquals(MatterThreadActivity("Matter created"), stored.copy(creation = null).matterActivity())
        assertNull(stored.copy(revision = 2).matterActivity())
        assertNull(stored.copy(kind = "assistant").matterActivity())
        assertNull(stored.copy(text = "", creation = null).matterActivity())
    }

    @Test
    fun requestsAndOutcomesUsePlainLanguageAndKeepToolIdentityInDetails() {
        val requested = FollowUpThreadEntry(1, 1, 1, "tool",
            text = "mux.update_matter", reason = "Record the delivery estimate")
        assertEquals(MatterThreadActivity("Update this Matter", "Requested",
            reason = "Record the delivery estimate", tool = "mux.update_matter"), requested.matterActivity())
        val outcome = requested.copy(kind = "outcome", text = "mux.update_matter: completed", reason = "", status = "completed")
        assertEquals(MatterThreadActivity("Update this Matter", "Completed", tool = "mux.update_matter"), outcome.matterActivity())
        assertEquals("Failed", outcome.copy(status = "failed").matterActivity()?.status)
        assertEquals("Outcome unconfirmed", outcome.copy(status = "unknown").matterActivity()?.status)
        assertNull(outcome.copy(text = "", reason = "", result = "").matterActivity())
        val row = FollowUp(1, 1, "Fixture", "open", unread = true, latestEntry = outcome)
        assertEquals("Update this Matter", row.rowPreview())
        val saved = outcome.copy(kind = "update", text = "Updated Matter", status = "")
        assertEquals(MatterThreadActivity("Matter updated"), saved.matterActivity())
        assertNull(saved.copy(kind = "assistant").matterActivity())
    }

    @Test
    fun historicalRequestsOnlyUseTheExactLaterRecordedOutcome() {
        val pending = FollowUpThreadEntry(1, 2, 2, "outcome",
            text = "Approval requested", status = "pending", approvalId = "review-a")
        val ended = pending.copy(sequence = 3, text = "mux.update_matter: declined", status = "declined")
        val oldRequest = MatterThreadActivity("Review requested", "No decision recorded in this entry")
        assertEquals(oldRequest, pending.matterActivity())
        assertEquals(oldRequest, pending.matterActivity(ended.copy(approvalId = "review-b")))
        assertEquals(oldRequest, pending.matterActivity(ended.copy(sequence = 1)))
        assertEquals("Update this Matter", pending.matterActivity(ended)?.title)
        assertEquals("Review requested · Declined", pending.matterActivity(ended)?.status)
        assertNull(pending.copy(text = "", approvalId = "").matterActivity())
    }

    @Test
    fun blockedActionShowsNextStepAndLegacyApprovalDoesNotBlockTheComposer() {
        val instruction = "This action needs approval. Open Mux AI or use the relevant editor to review it."
        val refused = FollowUpThreadEntry(1, 2, 2, "outcome", text = instruction, status = "review_outside_matter")
        assertEquals(MatterThreadActivity("Action not run", reason = instruction), refused.matterActivity())
        assertNull(refused.copy(text = "").matterActivity())

        val legacy = FollowUpTurnStage("global", 17, "turn-a", "approval", "Waiting for your approval")
        assertTrue(legacy.acceptsNewMessage)
        assertEquals("", legacy.progressLabel)
        val working = legacy.copy(state = "working", label = "Working…")
        assertFalse(working.acceptsNewMessage)
        assertEquals("Working…", working.progressLabel)
    }

    @Test
    fun resolutionHistorySeparatesAuthoritativeCompletionFromDismissalAndMessages() {
        val resolved = FollowUpThreadEntry(2, 3, 5, "update", text = "Updated follow-up", status = "matter_resolved")
        val legacy = resolved.copy(text = "Marked done", status = "")
        val dismissed = resolved.copy(text = "Dismissed", status = "")
        val reopened = resolved.copy(text = "Reopened", status = "")
        assertEquals(MatterThreadActivity("Matter resolved", resolved = true), resolved.matterActivity())
        assertFalse(legacy.isMatterResolution())
        assertFalse(legacy.copy(kind = "user").isMatterResolution())
        assertFalse(legacy.copy(kind = "assistant").isMatterResolution())
        assertFalse(dismissed.isMatterResolution())
        assertEquals("Matter dismissed", dismissed.matterActivity()?.title)
        assertFalse(reopened.isMatterResolution())
        assertEquals("Matter reopened", reopened.matterActivity()?.title)
        assertNull(resolved.copy(text = "").matterActivity())
    }
}
