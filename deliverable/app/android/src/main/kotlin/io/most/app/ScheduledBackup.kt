package io.most.app

import android.app.job.JobInfo
import android.app.job.JobScheduler
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.database.Cursor
import android.os.PersistableBundle
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.DocumentsContract
import android.provider.DocumentsContract.Document
import io.most.shared.MostJson
import java.io.File
import java.time.Instant
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.put

internal object ScheduledBackup {
    private const val JobId = 117824
    private const val AccessFlags = Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION
    private const val MaxLedger = 20
    private val jobMutex = Mutex()
    private val control = Mutex()
    @Volatile private var writingSchedule: String? = null
    private class UncertainDestination : IllegalStateException()
    private class LedgerFull : IllegalStateException()
    private class DestinationCollision : IllegalStateException()

    @Serializable
    data class Schedule(
        val id: String,
        val tree: String,
        val wrappedCode: String,
        val keep: Int,
        val copies: List<VerifiedBackup> = emptyList(),
        val lastSuccess: Long = 0,
        val status: String = "",
        val needsAttention: Boolean = false,
        val pendingWrite: Boolean = false,
    )

    fun get(context: Context): Schedule? = prefs(context).getString("schedule", null)?.let { encoded ->
        MostJson.decodeFromString<Schedule>(encoded)
    }

    private fun prefs(context: Context) = context.getSharedPreferences("photo_backup_schedule", Context.MODE_PRIVATE)

    private fun save(context: Context, schedule: Schedule?) {
        val editor = prefs(context).edit()
        if (schedule == null) editor.remove("schedule")
        else editor.putString("schedule", MostJson.encodeToString(Schedule.serializer(), schedule))
        check(editor.commit())
    }

    private fun scheduler(context: Context): JobScheduler = context.getSystemService(JobScheduler::class.java)

    suspend fun enable(context: Context, tree: Uri, grantFlags: Int, code: String, keep: Int) = withContext(Dispatchers.IO) {
        control.withLock {
            check(get(context) == null && keep in 1..10 && grantFlags and AccessFlags == AccessFlags)
            context.contentResolver.takePersistableUriPermission(tree, AccessFlags)
            folder(context, tree)
            val schedule = Schedule(UUID.randomUUID().toString(), tree.toString(), SecretKey.wrapBackupRecoveryCode(code), keep)
            save(context, schedule)
            try {
                register(context, schedule.id)
            } catch (error: Exception) {
                save(context, null)
                throw error
            }
        }
    }

    private fun pendingOwnJob(context: Context): JobInfo? {
        val pending = scheduler(context).getPendingJob(JobId)
        check(pending == null || pending.service == ComponentName(context, ScheduledBackupJob::class.java))
        return pending
    }

    private fun register(context: Context, id: String) {
        pendingOwnJob(context)
        val info = JobInfo.Builder(JobId, ComponentName(context, ScheduledBackupJob::class.java))
            .setPeriodic(TimeUnit.DAYS.toMillis(1))
            .setExtras(PersistableBundle().apply { putString("schedule_id", id) })
            .setPersisted(true)
            .build()
        check(scheduler(context).schedule(info) == JobScheduler.RESULT_SUCCESS)
    }

    // The settings commit and Android's job registration are separate writes.
    // Repair either interrupted order at the next normal app launch or refresh.
    suspend fun reconcileJob(context: Context) = withContext(Dispatchers.IO) {
        control.withLock {
            val saved = get(context)
            val pending = pendingOwnJob(context)
            if (saved == null) {
                if (pending != null) scheduler(context).cancel(JobId)
            } else {
                if (saved.pendingWrite && writingSchedule != saved.id) markInterrupted(context, saved)
                if (pending?.extras?.getString("schedule_id") != saved.id) register(context, saved.id)
            }
        }
    }

    suspend fun disable(context: Context) = withContext(Dispatchers.IO) {
        control.withLock {
            writingSchedule = null
            save(context, null)
            if (pendingOwnJob(context) != null) scheduler(context).cancel(JobId)
            // The grant belongs to the whole app and may be shared by another feature.
        }
    }

    data class TrackingReview internal constructor(
        val scheduleId: String,
        val candidates: Set<VerifiedBackup>,
        val resume: Boolean,
    )

    suspend fun reviewTracking(context: Context): TrackingReview = withContext(Dispatchers.IO) {
        check(jobMutex.tryLock())
        try {
            control.withLock {
                val saved = checkNotNull(get(context))
                TrackingReview(saved.id, recoveryCandidates(context, saved), saved.needsAttention || saved.pendingWrite)
            }
        } finally {
            jobMutex.unlock()
        }
    }

    suspend fun recoverTracking(context: Context, review: TrackingReview): Int = withContext(Dispatchers.IO) {
        check(jobMutex.tryLock())
        try {
            control.withLock {
                val saved = checkNotNull(get(context))
                check(saved.id == review.scheduleId)
                val forgotten = recoveryCandidates(context, saved).intersect(review.candidates)
                val resume = review.resume && (saved.needsAttention || saved.pendingWrite)
                if (forgotten.isNotEmpty() || resume) {
                    save(context, saved.copy(
                        copies = saved.copies.filterNot { it in forgotten },
                        needsAttention = saved.needsAttention && !resume,
                        pendingWrite = saved.pendingWrite && !resume,
                        status = "Tracking updated locally. Existing backup files were kept.",
                    ))
                }
                forgotten.size
            }
        } finally {
            jobMutex.unlock()
        }
    }

    private fun recoveryCandidates(context: Context, saved: Schedule): Set<VerifiedBackup> {
        val tree = Uri.parse(saved.tree)
        val folder = folder(context, tree)
        return forgettableBackupCopies(saved.copies, children(context, tree),
            identity = { item -> identity(Uri.parse(item.document), tree) },
            verify = { item -> verify(context, tree, folder, item) })
    }

    suspend fun updateKeep(context: Context, keep: Int) = withContext(Dispatchers.IO) {
        require(keep in 1..10)
        control.withLock {
            val current = checkNotNull(get(context))
            save(context, current.copy(keep = keep))
        }
    }

    suspend fun reveal(context: Context): String = withContext(Dispatchers.IO) {
        SecretKey.unwrapBackupRecoveryCode(checkNotNull(get(context)).wrappedCode)
    }

    suspend fun run(context: Context, registeredId: String?) = withContext(Dispatchers.IO) {
        jobMutex.withLock {
            val saved = get(context) ?: return@withLock
            if (saved.id != registeredId || saved.needsAttention) return@withLock
            if (saved.pendingWrite) {
                control.withLock {
                    val current = get(context)
                    if (current?.id == saved.id) {
                        markInterrupted(context, current)
                    }
                }
                return@withLock
            }
            val accepted = control.withLock {
                val current = get(context)
                if (current?.id != saved.id) false else {
                    writingSchedule = saved.id
                    true
                }
            }
            if (accepted) {
                try {
                    perform(context, saved)
                } finally {
                    writingSchedule = null
                }
            }
        }
    }

    private fun markInterrupted(context: Context, saved: Schedule) {
        save(context, saved.copy(needsAttention = true, pendingWrite = false,
            status = "The last write was interrupted. Check the destination, then review backup tracking."))
    }

    private suspend fun perform(context: Context, saved: Schedule) {
        val task = currentCoroutineContext()
        var wroteDocument = false
        var recorded = false
        var draft: File? = null
        try {
            val tree = Uri.parse(saved.tree)
            val folder = folder(context, tree)
            val code = SecretKey.unwrapBackupRecoveryCode(saved.wrappedCode)
            val initialListing = children(context, tree) ?: throw UncertainDestination()
            val tracked = reconcileMissingCopies(saved.copies, initialListing,
                identity = { item -> identity(Uri.parse(item.document), tree) },
                presence = { item -> documentPresence(context, tree, item) })
            control.withLock {
                task.ensureActive()
                val current = checkNotNull(get(context))
                check(current.id == saved.id)
                if (tracked != current.copies) save(context, current.copy(copies = tracked))
            }
            if (tracked.size >= MaxLedger) throw LedgerFull()
            val file = File.createTempFile("most-scheduled-", ".age", context.cacheDir)
            draft = file
            val receipt = ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_WRITE).use { fd ->
                PortableBackup.call(context, "write") {
                    put("fd", fd.fd)
                    put("code", code)
                }.jsonObject
            }
            val digest = receipt.getValue("digest").jsonPrimitive.content
            val bytes = receipt.getValue("bytes").jsonPrimitive.long
            val (created, descriptor) = control.withLock {
                task.ensureActive()
                val current = checkNotNull(get(context))
                check(current.id == saved.id && writingSchedule == saved.id)
                val beforeCreate = children(context, tree) ?: throw UncertainDestination()
                val known = (current.copies + saved.copies).map { item ->
                    identity(Uri.parse(item.document), tree) ?: throw UncertainDestination()
                }.toSet()
                save(context, current.copy(pendingWrite = true, status = "Writing and verifying backup…"))
                wroteDocument = true
                val name = "most-google-photos-" + Instant.now().toString().replace(':', '-') + "-" +
                    UUID.randomUUID().toString() + ".age"
                val uri = checkNotNull(DocumentsContract.createDocument(context.contentResolver, folder, PortableBackup.Mime, name))
                val candidate = identity(uri, tree) ?: throw DestinationCollision()
                val target = checkNotNull(identity(folder, tree))
                if (!isNewBackupDestination(candidate, target, beforeCreate, known, name, documentName(context, uri, candidate))) {
                    throw DestinationCollision()
                }
                if (children(context, tree)?.contains(candidate) != true) throw DestinationCollision()
                checkChild(context, tree, folder, uri)
                task.ensureActive()
                uri to checkNotNull(context.contentResolver.openOutputStream(uri, "w"))
            }
            val copy = VerifiedBackup(created.toString(), digest, bytes)
            descriptor.use { output ->
                file.inputStream().use { input ->
                    val buffer = ByteArray(64 * 1024)
                    while (true) {
                        task.ensureActive()
                        check(writingSchedule == saved.id)
                        val n = input.read(buffer)
                        if (n < 0) break
                        output.write(buffer, 0, n)
                    }
                }
            }
            task.ensureActive()
            check(writingSchedule == saved.id)
            check(verify(context, tree, folder, copy))
            val copies = control.withLock {
                task.ensureActive()
                val current = checkNotNull(get(context))
                check(current.id == saved.id && current.copies.none { it.document == copy.document })
                val next = current.copy(copies = current.copies + copy, lastSuccess = System.currentTimeMillis(),
                    status = "Latest backup verified.", pendingWrite = false)
                save(context, next)
                recorded = true
                next
            }
            val remaining = pruneVerifiedBackups(copies.copies, copies.keep,
                verify = { item -> task.ensureActive(); verify(context, tree, folder, item) },
                delete = { item ->
                    task.ensureActive()
                    // Disable/reconfiguration is checked again while the same control gate is held.
                    deleteTracked(context, saved.id, tree, folder, item)
                })
            control.withLock {
                val current = get(context)
                if (current?.id == saved.id && remaining.size > copies.keep) {
                    save(context, current.copy(status = "Latest backup verified. Some older copies could not be removed."))
                }
            }
        } catch (failure: Exception) {
            withContext(kotlinx.coroutines.NonCancellable) {
                control.withLock {
                    val current = get(context)
                    if (current?.id == saved.id) {
                        val status = when {
                            recorded -> "Latest backup verified. Older copies were kept."
                            failure is DestinationCollision -> "The provider returned an existing or unconfirmed document. No existing backups were opened for writing. Check the folder, then review backup tracking."
                            failure is LedgerFull -> "The folder still has too many tracked copies. Review backup tracking to free stale entries, or choose another folder."
                            failure is UncertainDestination -> "The provider could not confirm the folder contents. Try again when it is available, or choose another folder."
                            wroteDocument -> "The backup could not be verified. Check the destination, then review backup tracking."
                            else -> "Backup was not written. Check folder access, recovery code and available space."
                        }
                        save(context, current.copy(status = status, needsAttention = wroteDocument && !recorded, pendingWrite = false))
                    }
                }
            }
            if (failure is CancellationException) throw failure
        } finally {
            draft?.delete()
        }
    }

    private fun folder(context: Context, tree: Uri): Uri {
        val resolver = context.contentResolver
        check(DocumentsContract.isTreeUri(tree) && resolver.persistedUriPermissions.any {
            it.uri == tree && it.isReadPermission && it.isWritePermission
        })
        val folder = DocumentsContract.buildDocumentUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree))
        check(flags(context, folder) and Document.FLAG_DIR_SUPPORTS_CREATE != 0)
        return folder
    }

    private fun flags(context: Context, uri: Uri): Int =
        checkNotNull(context.contentResolver.query(uri, arrayOf(Document.COLUMN_FLAGS), null, null, null)).use {
            check(it.moveToFirst())
            it.getInt(0)
        }

    private fun identity(uri: Uri, tree: Uri): BackupDocumentId? = runCatching {
        val authority = checkNotNull(uri.authority)
        val treeId = DocumentsContract.getTreeDocumentId(tree)
        check(uri.authority == tree.authority && DocumentsContract.getTreeDocumentId(uri) == treeId)
        BackupDocumentId(authority, treeId, DocumentsContract.getDocumentId(uri))
    }.getOrNull()

    private fun Cursor.complete(): Boolean =
        !extras.getBoolean(DocumentsContract.EXTRA_LOADING, false) && !extras.containsKey(DocumentsContract.EXTRA_ERROR)

    private fun children(context: Context, tree: Uri): Set<BackupDocumentId>? = runCatching {
        val treeId = DocumentsContract.getTreeDocumentId(tree)
        val authority = checkNotNull(tree.authority)
        val children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, treeId)
        checkNotNull(context.contentResolver.query(children, arrayOf(Document.COLUMN_DOCUMENT_ID), null, null, null)).use { rows ->
            check(rows.complete())
            val ids = mutableSetOf<BackupDocumentId>()
            while (rows.moveToNext()) {
                check(ids.size < 20_000)
                check(ids.add(BackupDocumentId(authority, treeId, checkNotNull(rows.getString(0)))))
            }
            ids
        }
    }.getOrNull()

    private fun documentPresence(context: Context, tree: Uri, item: VerifiedBackup): BackupDocumentPresence = runCatching {
        val uri = Uri.parse(item.document)
        val expected = checkNotNull(identity(uri, tree))
        checkNotNull(context.contentResolver.query(uri, arrayOf(Document.COLUMN_DOCUMENT_ID), null, null, null)).use { rows ->
            check(rows.complete())
            if (!rows.moveToFirst()) BackupDocumentPresence.ConfirmedMissing else {
                check(rows.getString(0) == expected.document && rows.count == 1)
                BackupDocumentPresence.Present
            }
        }
    }.getOrDefault(BackupDocumentPresence.Unknown)

    private fun documentName(context: Context, uri: Uri, expected: BackupDocumentId): String? = runCatching {
        val fields = arrayOf(Document.COLUMN_DOCUMENT_ID, Document.COLUMN_DISPLAY_NAME)
        checkNotNull(context.contentResolver.query(uri, fields, null, null, null)).use { rows ->
            check(rows.complete() && rows.moveToFirst() && rows.count == 1 && rows.getString(0) == expected.document)
            rows.getString(1)
        }
    }.getOrNull()

    private fun checkChild(context: Context, tree: Uri, folder: Uri, uri: Uri) {
        check(uri.authority == tree.authority && DocumentsContract.isDocumentUri(context, uri) &&
            DocumentsContract.getTreeDocumentId(uri) == DocumentsContract.getTreeDocumentId(tree) &&
            DocumentsContract.getDocumentId(uri) != DocumentsContract.getTreeDocumentId(tree) &&
            DocumentsContract.isChildDocument(context.contentResolver, folder, uri))
    }

    private fun verify(context: Context, tree: Uri, folder: Uri, item: VerifiedBackup): Boolean = runCatching {
        val uri = Uri.parse(item.document)
        checkChild(context, tree, folder, uri)
        checkNotNull(context.contentResolver.openFileDescriptor(uri, "r")).use {
            PortableBackup.call(context, "verify") {
                put("fd", it.fd)
                put("bytes", item.bytes)
                put("digest", item.digest)
            }
        }
    }.isSuccess

    private suspend fun deleteTracked(context: Context, id: String, tree: Uri, folder: Uri, item: VerifiedBackup): Boolean =
        control.withLock {
            val current = get(context)
            if (current?.id != id || item !in current.copies.dropLast(current.keep)) return@withLock false
            val uri = Uri.parse(item.document)
            if (!verify(context, tree, folder, current.copies.last()) || !verify(context, tree, folder, item)) return@withLock false
            currentCoroutineContext().ensureActive()
            runCatching {
                checkChild(context, tree, folder, uri)
                val document = checkNotNull(identity(uri, tree))
                check(children(context, tree)?.contains(document) == true)
                check(flags(context, uri) and Document.FLAG_SUPPORTS_DELETE != 0)
                check(DocumentsContract.deleteDocument(context.contentResolver, uri))
                save(context, current.copy(copies = current.copies - item))
            }.isSuccess
        }
}
