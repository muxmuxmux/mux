package io.most.app

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Assert.assertNull
import org.junit.Test

class BackupRetentionTest {
    private val copies = (1..5).map { VerifiedBackup("synthetic-$it", "digest-$it", 10) }

    @Test
    fun initialAndDailyTriggersShareOneFirstAttempt() {
        val finished = 10_000L
        assertTrue(acceptBackupTrigger(true, true, 0, finished))
        assertTrue(acceptBackupTrigger(false, true, 0, finished))
        assertFalse(acceptBackupTrigger(true, false, finished, finished + 1))
        assertFalse(acceptBackupTrigger(false, false, finished, finished - 1))
        assertFalse(acceptBackupTrigger(false, false, finished, finished + 1000))
        assertTrue(acceptBackupTrigger(false, false, finished, finished + 86_400_000))
        assertTrue(acceptBackupTrigger(false, false, 0, finished))
        assertFalse(acceptBackupTrigger(true, false, 0, finished))
    }

    @Test
    fun estimatesRetainedSpaceFromTheChosenCount() {
        assertEquals(2, DefaultBackupRetention)
        assertEquals(200L, estimatedBackupRetentionBytes(DefaultBackupRetention, 100))
        assertEquals(700L, estimatedBackupRetentionBytes(7, 100))
        assertNull(estimatedBackupRetentionBytes(2, null))
        assertNull(estimatedBackupRetentionBytes(2, 0))
        assertNull(estimatedBackupRetentionBytes(2, Long.MAX_VALUE))
        assertNull(estimatedBackupRetentionBytes(0, 100))
    }

    @Test
    fun keepsTheNewestConfiguredCountInWriteOrder() = runBlocking {
        for (count in listOf(1, 3)) {
            val deleted = mutableListOf<VerifiedBackup>()
            val kept = pruneVerifiedBackups(copies, count, verify = { true }, delete = { deleted.add(it) })
            assertEquals(copies.takeLast(count), kept)
            assertEquals(copies.dropLast(count), deleted)
        }
    }

    @Test
    fun failureToVerifyTheLatestCopyPreventsAllDeletion() = runBlocking {
        val deleted = mutableListOf<VerifiedBackup>()
        val kept = pruneVerifiedBackups(copies, 1, verify = { it != copies.last() }, delete = { deleted.add(it) })
        assertEquals(copies, kept)
        assertEquals(emptyList<VerifiedBackup>(), deleted)
    }

    @Test
    fun mismatchedAndUnremovableDocumentsStayTracked() = runBlocking {
        val attempted = mutableListOf<VerifiedBackup>()
        val kept = pruneVerifiedBackups(copies, 1,
            verify = { it != copies[0] },
            delete = {
                attempted.add(it)
                it != copies[1]
            })
        assertEquals(listOf(copies[1], copies[2], copies[3]), attempted)
        assertEquals(listOf(copies[0], copies[1], copies.last()), kept)
    }
}
