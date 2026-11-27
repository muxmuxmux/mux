package io.most.app

import android.app.job.JobInfo
import android.app.job.JobScheduler
import android.content.ComponentName
import android.content.Context
import android.content.Intent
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
            val info = JobInfo.Builder(JobId, ComponentName(context, ScheduledBackupJob::class.java))
                .setPeriodic(TimeUnit.DAYS.toMillis(1))
                .setPersisted(true)
                .build()
            try {
                check(scheduler(context).schedule(info) == JobScheduler.RESULT_SUCCESS)
            } catch (error: Exception) {
                save(context, null)
                throw error
            }
        }
    }

    suspend fun disable(context: Context) = withContext(Dispatchers.IO) {
        control.withLock {
            save(context, null)
            scheduler(context).cancel(JobId)
        }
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

    suspend fun run(context: Context) = withContext(Dispatchers.IO) {
        jobMutex.withLock {
            val saved = get(context) ?: return@withLock
            if (saved.needsAttention) return@withLock
            if (saved.pendingWrite) {
                control.withLock {
                    val current = get(context)
                    if (current?.id == saved.id) {
                        save(context, current.copy(needsAttention = true, pendingWrite = false,
                            status = "The last write was interrupted. Check the destination before enabling again."))
                    }
                }
                return@withLock
            }
            perform(context, saved)
        }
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
            check(saved.copies.size < MaxLedger)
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
            val created = control.withLock {
                task.ensureActive()
                val current = checkNotNull(get(context))
                check(current.id == saved.id)
                save(context, current.copy(pendingWrite = true, status = "Writing and verifying backup…"))
                wroteDocument = true
                val name = "most-google-photos-" + Instant.now().toString().replace(':', '-') + "-" +
                    UUID.randomUUID().toString().take(8) + ".age"
                val uri = checkNotNull(DocumentsContract.createDocument(context.contentResolver, folder, PortableBackup.Mime, name))
                checkChild(context, tree, folder, uri)
                uri
            }
            val copy = VerifiedBackup(created.toString(), digest, bytes)
            checkNotNull(context.contentResolver.openOutputStream(created, "w")).use { output ->
                file.inputStream().use { input ->
                    val buffer = ByteArray(64 * 1024)
                    while (true) {
                        task.ensureActive()
                        val n = input.read(buffer)
                        if (n < 0) break
                        output.write(buffer, 0, n)
                    }
                }
            }
            task.ensureActive()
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
                            wroteDocument -> "The backup could not be verified. Check the destination before enabling again."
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
                check(flags(context, uri) and Document.FLAG_SUPPORTS_DELETE != 0)
                check(DocumentsContract.deleteDocument(context.contentResolver, uri))
                save(context, current.copy(copies = current.copies - item))
            }.isSuccess
        }
}
