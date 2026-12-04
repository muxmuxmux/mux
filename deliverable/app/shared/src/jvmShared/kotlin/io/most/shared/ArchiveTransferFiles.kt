package io.most.shared

import java.io.File
import java.io.InputStream
import java.io.OutputStream
import java.security.MessageDigest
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
