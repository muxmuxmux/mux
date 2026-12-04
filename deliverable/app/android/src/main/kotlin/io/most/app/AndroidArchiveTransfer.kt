package io.most.app

import android.net.Uri
import androidx.activity.ComponentActivity
import androidx.activity.result.contract.ActivityResultContracts
import io.most.shared.ArchiveExportReceipt
import io.most.shared.ArchiveInput
import io.most.shared.ArchiveTransferFiles
import io.most.shared.ArchiveTransferHook
import io.most.shared.ArchiveTransferHost
import io.most.shared.CoreClient
import java.io.File
import java.io.InputStream
import java.io.OutputStream
import java.nio.file.Files
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** SAF permissions stay with this picker session. Schedules use their own persisted folder grant. */
internal class AndroidArchiveTransfer(private val activity: ComponentActivity) : ArchiveTransferHost {
    private var importResult: CompletableDeferred<Uri?>? = null
    private var exportResult: CompletableDeferred<Uri?>? = null
    private val importer = activity.registerForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        importResult?.complete(uri)
    }
    private val exporter = activity.registerForActivityResult(ActivityResultContracts.CreateDocument("application/octet-stream")) { uri ->
        exportResult?.complete(uri)
    }

    fun bind() { ArchiveTransferHook.host = this }

    fun unbind() {
        if (ArchiveTransferHook.host === this) ArchiveTransferHook.host = null
        importResult?.cancel()
        exportResult?.cancel()
    }

    override fun protectKey(on: Boolean) = ScreenShareGuard.requireSecure(activity, on)

    override suspend fun chooseImport(): ArchiveInput? {
        val result = CompletableDeferred<Uri?>()
        importResult = result
        val uri = try {
            importer.launch(arrayOf("*/*"))
            result.await()
        } finally {
            importResult = null
        } ?: return null
        return withContext(Dispatchers.IO) {
            stagePickedArchive(privateFile()) {
                checkNotNull(activity.contentResolver.openInputStream(uri))
            }
        }
    }

    override suspend fun export(): Boolean {
        val directory = Files.createTempDirectory(activity.cacheDir.toPath(), "mux-export-").toFile()
        val staged = directory.resolve("archive.mux")
        try {
            val receipt = withContext(Dispatchers.IO) { ArchiveTransferFiles.create(AndroidCore, staged) }
            val result = CompletableDeferred<Uri?>()
            exportResult = result
            val uri = try {
                exporter.launch("mux-data.mux")
                result.await()
            } finally {
                exportResult = null
            } ?: return false
            withContext(Dispatchers.IO) {
                val resolver = activity.contentResolver
                publishPickedArchive(AndroidCore, staged, privateFile(), receipt,
                    openOutput = { checkNotNull(resolver.openOutputStream(uri, "w")) },
                    reopen = { checkNotNull(resolver.openInputStream(uri)) })
            }
            return true
        } finally {
            staged.delete()
            directory.delete()
        }
    }

    private fun privateFile(): File = File.createTempFile("archive-", ".tmp", activity.cacheDir)

}

internal fun stagePickedArchive(file: File, open: () -> InputStream): ArchiveInput {
    var complete = false
    try {
        open().use { input -> file.outputStream().use { ArchiveTransferFiles.copy(input, it) } }
        complete = true
        return ArchiveTransferFiles.input(file)
    } finally {
        if (!complete) file.delete()
    }
}

internal suspend fun publishPickedArchive(
    client: CoreClient,
    staged: File,
    back: File,
    receipt: ArchiveExportReceipt,
    openOutput: () -> OutputStream,
    reopen: () -> InputStream,
) {
    try {
        openOutput().use { output ->
            staged.inputStream().use { source -> check(ArchiveTransferFiles.copy(source, output) == receipt) }
        }
        reopen().use { input -> back.outputStream().use { check(ArchiveTransferFiles.copy(input, it) == receipt) } }
        ArchiveTransferFiles.verify(client, back, receipt)
    } finally {
        back.delete()
    }
}
