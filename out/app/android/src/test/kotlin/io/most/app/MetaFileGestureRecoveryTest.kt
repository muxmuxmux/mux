package io.most.app

import kotlinx.coroutines.runBlocking
import org.junit.Assert.*
import org.junit.Test

class MetaFileGestureRecoveryTest {
    @Test fun missedAssistedClickOffersOnlyOneSameFileTrustedRetry() {
        val recovery = MetaFileGestureRecovery()
        recovery.started(100)
        assertFalse(recovery.offerIfDue(2_099))
        assertFalse(recovery.permitsSelectedRetry(1, 1))
        assertTrue(recovery.offerIfDue(2_100))
        assertTrue(recovery.permitsSelectedRetry(1, 1))
        assertFalse(recovery.permitsSelectedRetry(1, 2))
        assertFalse(recovery.permitsSelectedRetry(null, 1))
        recovery.trustedRetry()
        assertFalse(recovery.permitsSelectedRetry(1, 1))
        assertFalse(recovery.offerIfDue(200_000))
    }

    @Test fun nextFileGetsIndependentRecoveryOnlyAfterPriorReceipt() {
        val recovery = MetaFileGestureRecovery()
        recovery.started(0)
        assertTrue(recovery.offerIfDue(2_000))
        recovery.clear()
        assertFalse(recovery.permitsSelectedRetry(2, 2))
        recovery.started(3_000)
        assertFalse(recovery.offerIfDue(4_999))
        assertTrue(recovery.offerIfDue(5_000))
        assertTrue(recovery.permitsSelectedRetry(2, 2))
        assertFalse(recovery.permitsSelectedRetry(2, 1))
    }

    @Test fun expiredTrustedRetryCanTapOnlyTheSameMissingFileAfterReceiptCheck() = runBlocking {
        val recovery = MetaFileGestureRecovery()
        recovery.started(0)
        assertTrue(recovery.offerIfDue(20_000))
        recovery.trustedRetry()
        assertFalse(recovery.offerIfDue(300_000))
        assertFalse(recovery.permitsTap(6, 6, 6))

        var inspections = 0
        val receipts = setOf(1, 2, 3, 4, 5)
        val checked = reconcileTimedOutMetaPart(6, (1..7).toList(), isBound = { true }) {
            inspections++
            receipts
        }
        assertEquals(1, inspections)
        assertEquals(6, checked?.nextIndex)
        recovery.clear()
        assertTrue(recovery.permitsTap(null, checked?.nextIndex, 6))
        assertFalse(recovery.permitsTap(null, checked?.nextIndex, 7))
        assertFalse(recovery.permitsTap(null, checked?.nextIndex, 5))
    }

    @Test fun aCommittedPartAdvancesGuidanceWithoutReplayingIt() = runBlocking {
        var inspections = 0
        val files = (1..7).toList()
        assertEquals(MetaTimedOutPart(7), reconcileTimedOutMetaPart(6, files, isBound = { true }) {
            inspections++
            (1..6).toSet()
        })
        assertEquals(MetaTimedOutPart(null), reconcileTimedOutMetaPart(7, files, isBound = { true }) {
            inspections++
            files.toSet()
        })
        assertEquals(2, inspections)
    }

    @Test fun missingOrChangedBindingNeverAuthorizesRetirement() = runBlocking {
        var inspections = 0
        val files = (1..7).toList()
        assertNull(reconcileTimedOutMetaPart(6, files, isBound = { false }) {
            inspections++
            emptySet()
        })
        assertEquals(0, inspections)

        var bound = true
        assertNull(reconcileTimedOutMetaPart(6, files, isBound = { bound }) {
            inspections++
            bound = false
            setOf(6)
        })
        assertEquals(1, inspections)
        val failed = runCatching {
            reconcileTimedOutMetaPart(6, files, isBound = { true }) { error("Receipt check failed") }
        }
        assertTrue(failed.isFailure)
    }

    @Test fun anOldReceiptCannotAdvanceADeliberateReimport() = runBlocking {
        val attempt = MetaArchiveAttemptProgress(reimport = true)
        val oldReceipts = (1..7).toSet()
        attempt.refresh(oldReceipts)
        (1..5).forEach { assertTrue(attempt.confirmImported(it)) }
        assertEquals(MetaTimedOutPart(6), reconcileTimedOutMetaPart(6, (1..7).toList(), isBound = { true }) {
            attempt.refresh(oldReceipts)
            attempt.completed
        })
        assertEquals((1..5).toSet(), attempt.completed)
    }

    @Test fun guidanceKeepsExactFileAndReceiptCountAfterTimeout() {
        assertEquals("0 of 7 files imported. The provider hasn’t delivered file 1.",
            metaFileGestureGuidance(1, 7, 0))
        assertEquals("2 of 7 files imported. The provider hasn’t delivered file 3.",
            metaFileGestureGuidance(3, 7, 2))
    }
}
