package io.most.desktop

import io.most.shared.ArchiveInput
import io.most.shared.ArchiveTransferFiles
import io.most.shared.ArchiveTransferHost
import java.awt.FileDialog
import java.awt.Frame
import java.io.File
import java.nio.file.Files
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

internal class MacArchiveTransfer(private val client: HostClient, private val window: Frame) : ArchiveTransferHost {
    override fun protectKey(on: Boolean) = MacWindowSharing.requireSecure(on)

    override suspend fun chooseImport(): ArchiveInput? {
        val selected = chooseMacPath(window, "Choose Mux archive") ?: return null
        return withContext(Dispatchers.IO) {
            val staged = Files.createTempFile("mux-archive-import-", ".tmp").toFile()
            var complete = false
            try {
                Files.newInputStream(selected).use { source ->
                    staged.outputStream().use { output -> ArchiveTransferFiles.copy(source, output) }
                }
                complete = true
                ArchiveTransferFiles.input(staged)
            } finally {
                if (!complete) staged.delete()
            }
        }
    }

    override suspend fun export(): Boolean {
        val directory = Files.createTempDirectory("mux-archive-export-").toFile()
        val staged = directory.resolve("archive.mux")
        try {
            val receipt = withContext(Dispatchers.IO) { ArchiveTransferFiles.create(client, staged) }
            val destination = FileDialog(window, "Save Mux archive", FileDialog.SAVE).let { dialog ->
                try {
                    dialog.file = "mux-data.mux"
                    dialog.isVisible = true
                    val folder = dialog.directory
                    val name = dialog.file
                    if (folder != null && name != null) File(folder, name).toPath() else null
                } finally {
                    dialog.dispose()
                }
            } ?: return false
            withContext(Dispatchers.IO) {
                val pending = Files.createTempFile(destination.parent, ".mux-pending-", ".tmp")
                try {
                    staged.inputStream().use { source ->
                        Files.newOutputStream(pending).use { output -> check(ArchiveTransferFiles.copy(source, output) == receipt) }
                    }
                    // A link publishes verified bytes atomically and refuses an occupied name.
                    Files.createLink(destination, pending)
                    val reopened = Files.createTempFile("mux-archive-read-back-", ".tmp").toFile()
                    try {
                        Files.newInputStream(destination).use { source ->
                            reopened.outputStream().use { output -> check(ArchiveTransferFiles.copy(source, output) == receipt) }
                        }
                        ArchiveTransferFiles.verify(client, reopened, receipt)
                    } finally {
                        reopened.delete()
                    }
                } finally {
                    Files.deleteIfExists(pending)
                }
            }
            return true
        } finally {
            staged.delete()
            directory.delete()
        }
    }
}
