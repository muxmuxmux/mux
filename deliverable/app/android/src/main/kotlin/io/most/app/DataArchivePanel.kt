package io.most.app

import android.content.Context
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.put

internal object DataArchivePanel {
    enum class Screen { Export, Import }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var input: File? = null
    private var verified: DataArchive.Receipt? = null
    private var cleanup: Job? = null
    var screen by mutableStateOf<Screen?>(null)
        private set
    var busy by mutableStateOf(false)
        private set
    var encrypted by mutableStateOf(true)
    var code by mutableStateOf("")
    var showCode by mutableStateOf(false)
    var message by mutableStateOf("")
    var needsCode by mutableStateOf(false)
        private set
    var hasInput by mutableStateOf(false)
        private set
    var written by mutableStateOf(false)
        private set
    var coverage by mutableStateOf<List<DataArchive.Coverage>?>(null)
        private set
    var selection by mutableStateOf(DataArchive.Selection(emptySet(), emptySet()))
    var prepared by mutableStateOf<DataArchive.Prepared?>(null)
        private set
    var restored by mutableStateOf(false)
        private set

    private fun directory(context: Context) = context.cacheDir.resolve("portable-data").apply {
        check(isDirectory || mkdirs())
    }

    fun initialize(context: Context) {
        if (cleanup != null) return
        cleanup = scope.launch(Dispatchers.IO) {
            context.cacheDir.resolve("portable-data").listFiles()?.forEach { it.delete() }
            runCatching { PortableBackup.call(context, "unified.cleanup") }
        }
    }

    fun open(value: Screen) {
        if (screen != null || busy) return
        screen = value
    }

    fun close() {
        if (busy || prepared != null) return
        clearInput()
        screen = null
        encrypted = true
        showCode = false
        written = false
        message = ""
    }

    private fun clearInput() {
        input?.delete()
        input = null
        verified = null
        coverage = null
        selection = DataArchive.Selection(emptySet(), emptySet())
        hasInput = false
        needsCode = false
        code = ""
    }

    fun write(context: Context, uri: Uri?) {
        if (uri == null || screen != Screen.Export || written) return
        val protect = encrypted
        run("Writing and verifying archive…", "Could not verify the export. The selected file may be incomplete.") {
            val receipt = withContext(Dispatchers.IO) {
                val draft = File.createTempFile("export-", ".tmp", directory(context))
                try {
                    val archive = DataArchive.writeVerified(context, draft, protect)
                    checkNotNull(context.contentResolver.openOutputStream(uri, "w")).use { output ->
                        draft.inputStream().use { it.copyTo(output) }
                    }
                    checkNotNull(context.contentResolver.openInputStream(uri)).use {
                        check(DataArchive.matches(it, archive.fingerprint))
                    }
                    DataArchive.rememberSize(context, archive.fingerprint.bytes, protect)
                    archive
                } finally {
                    draft.delete()
                }
            }
            code = receipt.recoveryCode.orEmpty()
            written = true
            message = "Archive saved and verified."
        }
    }

    fun read(context: Context, uri: Uri?) {
        if (uri == null || screen != Screen.Import) return
        run("Reading archive…", "Could not read this data archive. Check the file or use an older backup option below.") {
            clearInput()
            val (file, protection) = withContext(Dispatchers.IO) {
                val draft = File.createTempFile("import-", ".tmp", directory(context))
                try {
                    val protection = checkNotNull(context.contentResolver.openInputStream(uri)).buffered().use { source ->
                        source.mark(64)
                        val envelope = checkNotNull(DataArchive.protection(source))
                        source.reset()
                        draft.outputStream().use { output ->
                            val buffer = ByteArray(64 * 1024)
                            var bytes = 0L
                            while (true) {
                                val count = source.read(buffer)
                                if (count < 0) break
                                bytes += count
                                check(bytes <= DataArchive.MaxInputBytes)
                                output.write(buffer, 0, count)
                            }
                            check(bytes > 0)
                        }
                        envelope
                    }
                    draft to protection
                } catch (error: Exception) {
                    draft.delete()
                    throw error
                }
            }
            input = file
            hasInput = true
            needsCode = protection == DataArchive.Protection.Encrypted
            message = ""
            if (!needsCode) {
                try {
                    preview(context)
                } catch (_: Exception) {
                    message = "Could not verify this archive. Choose a valid data archive."
                }
            }
        }
    }

    fun checkCode(context: Context) =
        run("Verifying archive…", "Could not verify this archive. Check the file and recovery code.") {
            preview(context)
        }

    private suspend fun preview(context: Context) {
        val file = checkNotNull(input)
        val secret = code
        val receipt = withContext(Dispatchers.IO) { DataArchive.verify(context, file, secret) }
        verified = receipt
        coverage = receipt.coverage
        selection = DataArchive.Selection(
            receipt.coverage.map { it.category }.toSet(),
            receipt.coverage.map { it.network }.filterNot { it == "local" }.toSet(),
        )
        message = ""
    }

    fun prepareRestore(context: Context) {
        if (prepared != null || AndroidCore.hasStore(context) || restored) return
        val file = input ?: return
        val receipt = verified ?: return
        val chosen = selection
        val secret = code
        if (coverage?.any(chosen::includes) != true) return
        run("Preparing selected data…", "Could not prepare this selection. Check available space and try again.") {
            prepared = withContext(Dispatchers.IO) {
                check(!AndroidCore.hasStore(context))
                DataArchive.prepare(context, file, secret, chosen, receipt)
            }
            message = ""
        }
    }

    fun cancelRestore(context: Context) {
        val staged = prepared ?: return
        run("Discarding prepared data…", "Could not discard the prepared data. Try again.") {
            withContext(Dispatchers.IO) {
                PortableBackup.call(context, "unified.discard") { put("token", staged.token) }
            }
            prepared = null
            message = ""
        }
    }

    fun restore(context: Context) {
        val staged = prepared?.takeIf { it.selectedRows > 0 } ?: return
        run("Restoring selected data…", "Could not restore this selection. Check space and try again.") {
            withContext(Dispatchers.IO) {
                PortableBackup.call(context, "unified.activate") { put("token", staged.token) }
            }
            prepared = null
            clearInput()
            screen = null
            restored = true
            message = ""
        }
    }

    fun acknowledge() {
        restored = false
    }

    private fun run(progress: String, failure: String, action: suspend () -> Unit) {
        if (busy) return
        busy = true
        message = progress
        scope.launch {
            try {
                cleanup?.join()
                action()
            } catch (_: Exception) {
                message = failure
            } finally {
                busy = false
            }
        }
    }
}
