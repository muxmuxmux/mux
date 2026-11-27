package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class BackupDestinationPolicyTest {
    private val folder = BackupDocumentId("synthetic", "opaque-root", "opaque-root")
    private val fresh = folder.copy(document = "fresh-id")
    private val older = folder.copy(document = "existing-id")
    private val name = "backup-random.age"

    @Test
    fun rejectsTrackedOrPreviouslyListedIdEvenWhenProviderReturnsRequestedName() {
        assertFalse(isNewBackupDestination(older, folder, emptySet(), setOf(older), name, name))
        assertFalse(isNewBackupDestination(older, folder, setOf(older), emptySet(), name, name))
        assertTrue(isNewBackupDestination(fresh, folder, setOf(older), setOf(older), name, name))
    }

    @Test
    fun unknownMetadataAndOtherDocumentNamespacesCannotAuthorizeWrites() {
        for (candidate in listOf(folder, fresh.copy(authority = "other"), fresh.copy(tree = "other"))) {
            assertFalse(isNewBackupDestination(candidate, folder, emptySet(), emptySet(), name, name))
        }
        assertFalse(isNewBackupDestination(fresh, folder, emptySet(), emptySet(), name, null))
        assertFalse(isNewBackupDestination(fresh, folder, emptySet(), emptySet(), name, "older-backup.age"))
    }

    @Test
    fun incompleteListingOrAmbiguousAbsenceCannotForgetVerifiedCopies() {
        val copies = (1..3).map { VerifiedBackup("document-$it", "digest-$it", 100) }
        fun identity(copy: VerifiedBackup) = folder.copy(document = copy.document)
        val incomplete = reconcileMissingCopies(copies, null, ::identity) { error("Must not inspect partial results") }
        assertEquals(copies, incomplete)
        val remaining = reconcileMissingCopies(copies, setOf(identity(copies[0])), ::identity) {
            if (it == copies[1]) BackupDocumentPresence.ConfirmedMissing else BackupDocumentPresence.Unknown
        }
        assertEquals(listOf(copies[0], copies[2]), remaining)
    }

    @Test
    fun confirmedMissingCopiesFreeLedgerEntriesWithoutDeletingAnything() {
        val copies = (1..20).map { VerifiedBackup("document-$it", "digest-$it", 100) }
        fun identity(copy: VerifiedBackup) = folder.copy(document = copy.document)
        val remaining = reconcileMissingCopies(copies, setOf(identity(copies.last())), ::identity) {
            BackupDocumentPresence.ConfirmedMissing
        }
        assertEquals(listOf(copies.last()), remaining)
    }
}
