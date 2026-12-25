package io.most.desktop

import io.most.shared.rethrowCancellation
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import java.io.IOException
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertIs
import kotlin.test.assertTrue

class HostDeadlineTest {
    @Test
    fun theWindowWaitsPastTheLimitsCoreSets() {
        // The ChatGPT sign-in waits 10 minutes, opening a chat 90 seconds, a request's answer 60.
        assertTrue(requireNotNull(hostDeadlineMillis("muxai.chatgpt.wait")) > 10 * 60_000)
        for (method in listOf("chat.start", "chat.start_address", "chat.direct_open", "chat.create_group", "person.connect")) {
            assertTrue(requireNotNull(hostDeadlineMillis(method)) > 90_000, method)
        }
        // A scanned code's lookup may take 45 seconds before its chat opens.
        assertTrue(requireNotNull(hostDeadlineMillis("connect.message")) > 45_000 + 90_000)
        for (method in listOf("requests.accept", "requests.decline")) {
            assertTrue(requireNotNull(hostDeadlineMillis(method)) > 60_000, method)
        }
        for (method in listOf("connect.open", "search.network", "person.linkedin_open")) {
            assertTrue(requireNotNull(hostDeadlineMillis(method)) > 45_000, method)
        }
        // Matching after an import alone may take 3 minutes.
        for (method in listOf("directory.import", "directory.import_ready_archive")) {
            assertTrue(requireNotNull(hostDeadlineMillis(method)) > 3 * 60_000, method)
        }
        assertEquals(30 * 60_000L, hostDeadlineMillis("login.wait"))
        assertEquals(45_000L, hostDeadlineMillis("conversations.list"))
        assertEquals(null, hostDeadlineMillis("archive.current.export"))
    }

    @Test
    fun answerWithinTheDeadlineIsReturned(): Unit = runBlocking {
        assertEquals("ready", withinHostDeadline(60_000) { "ready" })
    }

    @Test
    fun missedDeadlineFailsTheCallWithoutCancellingTheCaller(): Unit = runBlocking {
        val failure = assertFailsWith<IOException> { withinHostDeadline<String>(20) { awaitCancellation() } }
        assertIs<HostDeadlineError>(failure)

        // A polling loop that lets cancellation through keeps polling after a silent host.
        var polls = 0
        val loop = launch {
            repeat(3) {
                try {
                    withinHostDeadline<String>(20) { awaitCancellation() }
                } catch (e: Exception) {
                    e.rethrowCancellation()
                }
                polls++
            }
        }
        loop.join()
        assertEquals(3, polls)
        assertTrue(!loop.isCancelled)
    }

    @Test
    fun cancellingTheCallerStaysACancellation(): Unit = runBlocking {
        val started = CompletableDeferred<Unit>()
        var seen: Throwable? = null
        val call = launch(start = CoroutineStart.UNDISPATCHED) {
            try {
                withinHostDeadline<String>(60_000) {
                    started.complete(Unit)
                    awaitCancellation()
                }
            } catch (e: Throwable) {
                seen = e
                throw e
            }
        }
        started.await()
        call.cancelAndJoin()
        assertIs<CancellationException>(seen)
    }
}
