package io.most.app.steam

import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.io.IOException

class SteamMultiSendAttemptTest {
    private val attempt = SteamMultiSendAttempt("synthetic-claim", "synthetic-request", 17L, "Fixture text")
    private val ack = SteamFriendMessage(17L, 1_700_000_001L, 2L, attempt.text, true)

    @Test fun exactClaimSendsOnceAndCompletesOnlyItsProviderAcknowledgement() = runTest {
        var writes = 0
        val outcomes = mutableListOf<SteamMultiSendOutcome>()
        dispatchSteamMultiSend(attempt, eligible = { it == attempt.peer }, send = { peer, text, request ->
            writes++
            assertEquals(attempt.peer, peer)
            assertEquals(attempt.text, text)
            assertEquals(attempt.clientId, request)
            ack
        }, complete = { outcomes += it })
        assertEquals(1, writes)
        assertEquals(listOf(SteamMultiSendOutcome("sent", ack)), outcomes)
    }

    @Test fun revokedRouteNeverDispatchesAndAmbiguousReplyNeverRetries() = runTest {
        val outcomes = mutableListOf<SteamMultiSendOutcome>()
        dispatchSteamMultiSend(attempt, eligible = { false },
            send = { _, _, _ -> error("the stale friend must never receive the draft") }, complete = { outcomes += it })
        var writes = 0
        dispatchSteamMultiSend(attempt, eligible = { true }, send = { _, _, _ ->
            writes++
            throw IOException("synthetic transport loss")
        }, complete = { outcomes += it })
        assertEquals(1, writes)
        assertEquals(listOf("failed", "uncertain"), outcomes.map { it.kind })
        assertNull(outcomes.last().acknowledgement)
    }

    @Test fun missingLocalConfirmationDoesNotRepeatTheSteamRequest() = runTest {
        val outcomes = mutableListOf<SteamMultiSendOutcome>()
        var writes = 0
        dispatchSteamMultiSend(attempt, eligible = { true }, send = { _, _, _ ->
            writes++
            ack
        }, complete = {
            outcomes += it
            if (it.kind == "sent") throw IOException("synthetic local storage failure")
        })
        assertEquals(1, writes)
        assertEquals(listOf("sent", "uncertain"), outcomes.map { it.kind })
    }
}
