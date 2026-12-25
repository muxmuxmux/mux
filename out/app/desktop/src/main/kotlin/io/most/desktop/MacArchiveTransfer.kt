package io.most.desktop

import io.most.shared.ArchiveFingerprint
import io.most.shared.ArchiveInput
import io.most.shared.exportAfterChoosing
import io.most.shared.ArchiveTransferFiles
import io.most.shared.ArchiveTransferHost
import java.awt.FileDialog
import java.awt.Frame
import java.io.File
import java.nio.file.Files
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject

internal class MacArchiveTransfer(private val client: HostClient, private val window: Frame) : ArchiveTransferHost {
    override fun protectKey(on: Boolean) = MacWindowSharing.requireSecure(on)

    override suspend fun copyExportKey(key: String): Boolean =
        client.call("desktop.phone.run", buildJsonObject {
            put("tool", "phone.clipboard.copy_text")
            putJsonObject("args") { put("text", key) }
        }).jsonObject["result"]?.jsonObject?.get("copied")?.jsonPrimitive?.booleanOrNull == true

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

    override suspend fun export(): Boolean = exportAfterChoosing(
        client,
        choose = {
            FileDialog(window, "Save Mux archive", FileDialog.SAVE).let { dialog ->
                try {
                    dialog.file = "mux-data.mux"
                    dialog.isVisible = true
                    val folder = dialog.directory
                    val name = dialog.file
                    if (folder != null && name != null) MacExportDestination.of(File(folder, name).toPath()) else null
                } finally {
                    dialog.dispose()
                }
            }
        },
        scratch = { Files.createTempDirectory("mux-archive-export-").toFile() },
    ) { destination, draft, receipt, verify ->
        destination.save(draft, ArchiveFingerprint(receipt.sha256, receipt.bytes), verify)
    }
}

/**
 * Where the user chose to save an export. [previous] is the file they agreed to replace: the save
 * panel asks only about the exact name chosen, so a file that mux's own ".mux" ending leads to, or
 * one that appears later, is never replaced.
 */
internal class MacExportDestination private constructor(
    private val folder: MacArchiveScheduleFolder, private val name: String, private val previous: Any?,
) {
    suspend fun save(draft: File, fingerprint: ArchiveFingerprint, verify: suspend (java.io.InputStream) -> Unit) {
        val check: suspend (io.most.shared.ArchiveFolderEntry) -> Unit = { verify(folder.open(it)) }
        // A chosen file that is gone by now leaves nothing to replace.
        if (previous != null && folder.existing(name) != null) folder.replace(name, draft, fingerprint, previous, check)
        else folder.publish(name, draft, fingerprint, check)
    }

    companion object {
        fun of(chosen: java.nio.file.Path): MacExportDestination {
            val folder = MacArchiveScheduleFolder(chosen.parent.toRealPath())
            val name = chosen.fileName.toString()
            return if (name.endsWith(".mux", ignoreCase = true)) MacExportDestination(folder, name, folder.existing(name))
            else MacExportDestination(folder, "$name.mux", null)
        }
    }
}
