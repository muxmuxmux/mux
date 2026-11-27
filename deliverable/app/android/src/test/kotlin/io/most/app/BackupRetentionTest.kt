package io.most.app

import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test

class BackupRetentionTest {
    private val copies = (1..5).map { VerifiedBackup("synthetic-$it", "digest-$it", 10) }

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
