package io.most.app

internal data class BackupDocumentId(val authority: String, val tree: String, val document: String)

internal enum class BackupDocumentPresence { Present, ConfirmedMissing, Unknown }

internal fun isNewBackupDestination(
    candidate: BackupDocumentId,
    folder: BackupDocumentId,
    existing: Set<BackupDocumentId>,
    tracked: Set<BackupDocumentId>,
    requestedName: String,
    actualName: String?,
): Boolean = candidate.authority == folder.authority && candidate.tree == folder.tree &&
    candidate.document != folder.document && candidate !in existing && candidate !in tracked &&
    requestedName == actualName

internal fun reconcileMissingCopies(
    tracked: List<VerifiedBackup>,
    completeListing: Set<BackupDocumentId>?,
    identity: (VerifiedBackup) -> BackupDocumentId?,
    presence: (VerifiedBackup) -> BackupDocumentPresence,
): List<VerifiedBackup> {
    if (completeListing == null) return tracked
    return tracked.filterNot { copy ->
        val id = identity(copy)
        id != null && id !in completeListing && presence(copy) == BackupDocumentPresence.ConfirmedMissing
    }
}
