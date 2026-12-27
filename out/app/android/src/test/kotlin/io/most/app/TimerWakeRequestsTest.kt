package io.most.app

import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TimerWakeRequestsTest {
    @Test
    fun onePendingJobCanObserveEveryNewWake() {
        val requests = TimerWakeRequests()
        requests.request()
        assertTrue(requests.needsRegistration(hasPendingJob = false))
        requests.registered()
        val observed = requests.generation
        requests.request()
        requests.request()
        assertFalse(requests.needsRegistration(hasPendingJob = true))
        assertTrue(requests.changedSince(observed))
        assertFalse(requests.changedSince(requests.generation))
    }

    @Test
    fun aWakeAfterLocalCompletionRegistersEvenIfAndroidStillShowsTheFinishedJob() {
        val requests = TimerWakeRequests()
        requests.registered()
        requests.finished()
        requests.request()
        assertTrue(requests.needsRegistration(hasPendingJob = true))
        requests.registered()
        assertFalse(requests.needsRegistration(hasPendingJob = true))
    }

    @Test
    fun aColdPassRequestsOneBackedOffRetryAndAFreshWakeCanReplaceIt() = runTest {
        val requests = TimerWakeRequests()
        requests.registered()
        var calls = 0
        assertFalse(requests.drain {
            calls++
            false
        })
        assertEquals(1, calls)
        // On completion or a system stop, a distinct alarm can take over the pending retry.
        requests.finished()
        requests.request()
        assertTrue(requests.needsRegistration(hasPendingJob = true))
        requests.registered()
        assertTrue(requests.drain {
            calls++
            true
        })
        assertEquals(2, calls)
    }

    @Test
    fun aFreshWakeAfterProcessDeathCanReplaceThePersistedRetry() {
        val requests = TimerWakeRequests()
        requests.request()
        assertTrue(requests.needsRegistration(hasPendingJob = true))
        requests.registered()
        assertFalse(requests.needsRegistration(hasPendingJob = true))
    }

    @Test
    fun aFreshWakeDuringAColdPassGetsOneMoreAttemptBeforeFinishing() = runTest {
        val requests = TimerWakeRequests()
        requests.registered()
        var calls = 0
        assertTrue(requests.drain {
            calls++
            if (calls == 1) {
                requests.request()
                false
            } else true
        })
        assertEquals(2, calls)
    }
}
