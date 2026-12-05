package io.most.shared

import java.io.File
import java.io.InputStream
import java.io.OutputStream
import java.security.MessageDigest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
data class ArchiveExportReceipt(val sha256: String, val bytes: Long)

object ArchiveTransferFiles {
    private const val MaxBytes = (1024L + 192) * 1024 * 1024

    fun input(file: File): ArchiveInput = object : ArchiveInput {
        override val path = file.absolutePath
        override fun remove() { file.delete() }
    }

    fun copy(source: InputStream, destination: OutputStream): ArchiveExportReceipt {
        val digest = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(64 * 1024)
        var bytes = 0L
        while (true) {
            val count = source.read(buf)
            if (count < 0) break
            bytes += count
            check(bytes <= MaxBytes) { "Archive exceeds the supported size" }
            destination.write(buf, 0, count)
            digest.update(buf, 0, count)
        }
        return ArchiveExportReceipt(digest.digest().joinToString("") { "%02x".format(it) }, bytes)
    }

    suspend fun create(client: CoreClient, file: File): ArchiveExportReceipt {
        check(!file.exists()) { "Archive destination already exists" }
        val receipt = client.request<ArchiveExportReceipt>("archive.current.export", buildJsonObject {
            put("path", file.absolutePath)
        })
        verify(client, file, receipt)
        return receipt
    }

    suspend fun verify(client: CoreClient, file: File, receipt: ArchiveExportReceipt) {
        check(receipt.bytes > 0 && file.length() == receipt.bytes)
        val verified = client.request<ArchiveExportReceipt>("archive.current.verify_export", buildJsonObject {
            put("path", file.absolutePath)
            put("sha256", receipt.sha256)
            put("bytes", receipt.bytes)
        })
        check(verified == receipt)
    }
}

enum class ArchiveExportStage(val label: String) {
    Destination("destination selection"),
    Prepare("archive preparation"),
    Publish("destination write"),
    Readback("saved archive verification"),
    Retention("retention"),
}

fun archiveExportFailure(scheduled: Boolean, stage: ArchiveExportStage, error: Exception): ArchiveExportFailure {
    if (error is CancellationException) throw error
    if (error is ArchiveExportFailure) return error
    val code = when (error) {
        is CoreError -> error.code?.takeIf { it in setOf("archive_unavailable", "archive_corrupt", "archive_empty",
            "archive_unsupported", "archive_incomplete", "archive_key_required", "archive_wrong_key",
            "archive_too_large", "archive_mismatch", "archive_settings_too_large", "archive_integrity",
            "archive_disk_full") } ?: "core_error"
        is SecurityException -> "permission_denied"
        is java.nio.file.FileAlreadyExistsException -> "destination_exists"
        is java.io.IOException -> "io_error"
        is IllegalStateException, is IllegalArgumentException -> "invalid_result"
        else -> "operation_failed"
    }
    val flow = if (scheduled) "scheduled" else "one_off"
    System.err.println("Mux archive export failed flow=$flow stage=${stage.name} code=$code")
    val detail = when (code) {
        "archive_too_large" -> "The archive exceeds the supported size."
        "archive_settings_too_large" -> "The saved settings exceed the archive size limit."
        "archive_integrity", "archive_mismatch" -> "The archive bytes did not pass an integrity check."
        "archive_disk_full" -> "There is insufficient storage to prepare the archive."
        "permission_denied" -> "Mux could not access the destination."
        "destination_exists" -> "A file already uses that name. Choose a new name."
        else -> null
    }
    return ArchiveExportFailure(listOfNotNull("Export failed during ${stage.label} ($code).", detail).joinToString(" "))
}

suspend fun <Destination : Any> exportAfterChoosing(
    client: CoreClient,
    choose: suspend () -> Destination?,
    scratch: () -> File,
    publish: suspend (Destination, File, ArchiveExportReceipt, suspend (InputStream) -> Unit) -> Unit,
): Boolean {
    var stage = ArchiveExportStage.Destination
    try {
        val destination = choose() ?: return false
        return withContext(Dispatchers.IO) {
            stage = ArchiveExportStage.Prepare
            val directory = scratch()
            val draft = directory.resolve("archive.mux")
            val readback = directory.resolve("readback.mux")
            try {
                val receipt = ArchiveTransferFiles.create(client, draft)
                stage = ArchiveExportStage.Publish
                publish(destination, draft, receipt) { source ->
                    stage = ArchiveExportStage.Readback
                    source.use { input ->
                        readback.outputStream().use { check(ArchiveTransferFiles.copy(input, it) == receipt) }
                    }
                    ArchiveTransferFiles.verify(client, readback, receipt)
                    stage = ArchiveExportStage.Publish
                }
                true
            } finally {
                readback.delete()
                draft.delete()
                directory.delete()
            }
        }
    } catch (error: Exception) {
        throw archiveExportFailure(false, stage, error)
    }
}
