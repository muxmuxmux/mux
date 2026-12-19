package io.most.app

import io.most.shared.PhoneRoleState
import io.most.shared.SimInfo
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class PhoneRoleRefreshTest {
    @Test
    fun pendingResumeReadsCanCoalesceBeforeAnythingBlocks() = runTest {
        val result = PhoneRoleSnapshot(PhoneRoleState.NotHeld, emptyList())
        val received = mutableListOf<PhoneRoleSnapshot>()
        var reads = 0
        val refresh = PhoneRoleRefresh(this, read = {
            reads++
            result
        }, publish = { received.add(it) })
        refresh.refresh()
        refresh.refresh()
        assertEquals(0, reads)
        runCurrent()
        assertEquals(1, reads)
        assertEquals(listOf(result), received)
    }

    @Test
    fun aPermissionResultWinsEvenIfAnOldBinderReadFinishesAfterIt() = runTest {
        val old = PhoneRoleSnapshot(PhoneRoleState.Held, listOf(SimInfo("old", "Fixture SIM")))
        val latest = PhoneRoleSnapshot(PhoneRoleState.NotHeld, emptyList())
        val releaseOld = CompletableDeferred<Unit>()
        val received = mutableListOf<PhoneRoleSnapshot>()
        var reads = 0
        val refresh = PhoneRoleRefresh(this, read = {
            reads++
            if (reads == 1) withContext(NonCancellable) {
                releaseOld.await()
                old
            } else latest
        }, publish = { received.add(it) })
        refresh.refresh()
        runCurrent()
        assertEquals(1, reads)
        refresh.refresh()
        runCurrent()
        assertEquals(listOf(latest), received)
        releaseOld.complete(Unit)
        runCurrent()
        assertEquals(listOf(latest), received)
    }

    @Test
    fun closingTheScreenStopsAnInFlightRoleAndSimUpdate() = runTest {
        val release = CompletableDeferred<Unit>()
        val received = mutableListOf<PhoneRoleSnapshot>()
        val refresh = PhoneRoleRefresh(this, read = {
            withContext(NonCancellable) {
                release.await()
                PhoneRoleSnapshot(PhoneRoleState.Held, listOf(SimInfo("late", "Fixture SIM")))
            }
        }, publish = { received.add(it) })
        refresh.refresh()
        runCurrent()
        refresh.cancel()
        release.complete(Unit)
        runCurrent()
        assertTrue(received.isEmpty())
    }
}
