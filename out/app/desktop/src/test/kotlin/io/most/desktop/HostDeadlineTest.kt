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
