package io.most.app

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

class PhoneLocationFixTest {
    @Test
    fun providerReturningNoFixBeforeDeadlineIsUnavailable() = runTest {
        val result = awaitPhoneLocationFix<String>(1_000) { null }
        assertSame(PhoneLocationFix.Unavailable, result)
    }

    @Test
    fun waitingPastDeadlineIsTimedOut() = runTest {
        val result = awaitPhoneLocationFix<String>(1_000) {
            delay(1_100)
            null
        }
        assertSame(PhoneLocationFix.TimedOut, result)
    }

    @Test
    fun providerFixIsReturnedUnchanged() = runTest {
        val result = awaitPhoneLocationFix(1_000) { "synthetic fix" }
        assertEquals(PhoneLocationFix.Available("synthetic fix"), result)
    }

    @Test
    fun cancellationPropagatesWithoutANewOutcome() = runTest {
        val cancellation = CancellationException("canceled")
        val result = runCatching {
            awaitPhoneLocationFix<String>(1_000) { throw cancellation }
        }
        assertTrue(result.isFailure)
        assertNull(result.getOrNull())
        val failure = result.exceptionOrNull()
        assertTrue(failure is CancellationException)
        assertEquals(cancellation.message, failure?.message)
        // Coroutine stack recovery can copy the exception, retaining the original as its cause.
        assertSame(cancellation, generateSequence(failure) { it.cause }.last())
    }
}
