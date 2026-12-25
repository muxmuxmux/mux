package io.most.shared

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/**
 * The end of a "Sign in with ChatGPT" attempt (mux-ai.md "ChatGPT sign-in"): Core's answer, or a
 * failure the user can retry from when the wait ends without one. It never stays waiting.
 */
@OptIn(ExperimentalCoroutinesApi::class)
class ChatGPTSignInTest {
    private fun api(wait: suspend () -> JsonElement) = Api(object : CoreClient {
        override val events = MutableSharedFlow<JsonObject>()
        override suspend fun call(method: String, params: JsonObject): JsonElement =
            if (method == "muxai.chatgpt.wait") wait() else JsonObject(emptyMap())
    })

    @Test
    fun coresAnswerIsTheOutcome() = runTest {
        val out = api { buildJsonObject { put("outcome", "signed_in"); put("email", "alice@example.com") } }
            .chatGptAttemptOutcome("chatgpt-1")
        assertEquals(ChatGptOutcome("signed_in", email = "alice@example.com"), out)
    }

    @Test
    fun coresErrorIsAFailureWithItsMessage() = runTest {
        val out = api { throw CoreError("no ChatGPT sign-in is running for this account") }.chatGptAttemptOutcome("chatgpt-1")
        assertEquals(ChatGptOutcome("failed", message = "no ChatGPT sign-in is running for this account"), out)
    }

    @Test
    fun aLostHostIsAFailureWithItsReason() = runTest {
        val out = api { throw IllegalStateException("The Mac sync service disconnected.") }.chatGptAttemptOutcome("chatgpt-1")
        assertEquals(ChatGptOutcome("failed", message = "The Mac sync service disconnected."), out)
    }

    @Test
    fun aWaitPastTheRequestDeadlineIsAFailure() = runTest {
        // The Mac's host client ends a request at its deadline with a timeout, which is a cancellation.
        val out = api { withTimeout(45_000) { awaitCancellation() } }.chatGptAttemptOutcome("chatgpt-1")
        assertEquals(ChatGptOutcome("failed"), out)
    }

    @Test
    fun leavingTheScreenStillCancelsTheWait() = runTest {
        var ended: ChatGptOutcome? = null
        val waiting = launch { ended = api { awaitCancellation() }.chatGptAttemptOutcome("chatgpt-1") }
        runCurrent()
        waiting.cancel()
        runCurrent()
        assertTrue(waiting.isCancelled)
        assertNull(ended, "a cancelled wait reported an outcome")
    }
}
