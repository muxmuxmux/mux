package io.most.app

import android.content.Context
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import kotlinx.serialization.json.put

internal object BackupHistory {
    const val Coverage = "Settled message and email summaries, retained deleted-message text, and verified local message attachments."
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    enum class Screen { Choose, Export, Open, Viewer }

    data class Item(
        val title: String,
        val summary: String,
        val kind: String,
        val network: String,
        val timestamp: Long,
        val retained: Boolean,
        val attachment: String?,
        val unavailable: Boolean,
    )

    data class Counts(val items: Int, val attachments: Int, val unavailable: Int)

    var screen by mutableStateOf<Screen?>(null)
        private set
    var busy by mutableStateOf(false)
        private set
    var message by mutableStateOf("")
        private set
    var code by mutableStateOf("")
    var query by mutableStateOf("")
    var offset by mutableStateOf(0)
        private set
    var total by mutableStateOf(0)
        private set
    var rows by mutableStateOf<List<Item>>(emptyList())
        private set
    var counts by mutableStateOf<Counts?>(null)
        private set
    var attachmentToSave by mutableStateOf<String?>(null)
    private var token: String? = null
    private var currentQuery = ""

    fun show() {
        if (screen == null) screen = Screen.Choose
    }

    fun openPrompt() {
        resetPrompt()
        screen = Screen.Open
    }

    fun exportPrompt(context: Context) {
        resetPrompt()
        screen = Screen.Export
        run("Generating recovery code…") {
            code = withContext(Dispatchers.IO) { PortableBackup.call(context, "code").jsonPrimitive.content }
            message = "Save this code separately. You will need it to open the archive."
        }
    }

    private fun resetPrompt() {
        message = ""
        code = ""
    }

    fun clearAbandoned(context: Context) {
        scope.launch(Dispatchers.IO) { runCatching { PortableBackup.call(context, "history.cleanup") } }
    }

    fun pickerFailed() {
        message = "Android could not open a document picker."
    }

    fun write(context: Context, uri: Uri?) {
        val secret = code
        if (uri == null || screen != Screen.Export || secret.isBlank()) return
        run("Writing an encrypted history document…", "History could not be verified. The selected file may be incomplete.") {
            val receipt = withContext(Dispatchers.IO) {
                checkNotNull(context.contentResolver.openFileDescriptor(uri, "w")).use { fd ->
                    PortableBackup.call(context, "history.write") {
                        put("fd", fd.fd)
                        put("code", secret)
                    }.jsonObject
                }
            }
            verify(context, uri, receipt)
            message = "Encrypted history saved and verified."
        }
    }

    fun read(context: Context, uri: Uri?) {
        val secret = code
        if (uri == null || screen != Screen.Open || secret.isBlank()) return
        run("Authenticating and checking the history document…", "Could not open history. Check the file, recovery code, and available space.") {
            val response = withContext(Dispatchers.IO) {
                checkNotNull(context.contentResolver.openFileDescriptor(uri, "r")).use { fd ->
                    PortableBackup.call(context, "history.open") {
                        put("fd", fd.fd)
                        put("code", secret)
                        put("space", (context.filesDir.usableSpace - 16L * 1024 * 1024).coerceAtLeast(0L))
                    }.jsonObject
                }
            }
            val newToken = response.getValue("token").jsonPrimitive.content
            token = newToken
            code = ""
            try {
                val stats = response.getValue("stats").jsonObject
                counts = Counts(stats.getValue("items").jsonPrimitive.int, stats.getValue("attachments").jsonPrimitive.int,
                    stats.getValue("unavailable_attachments").jsonPrimitive.int)
                updatePage(response.getValue("page").jsonObject, 0)
                query = ""
                currentQuery = ""
                screen = Screen.Viewer
                message = ""
            } catch (error: Exception) {
                withContext(Dispatchers.IO) { PortableBackup.call(context, "history.close") { put("token", newToken) } }
                token = null
                throw error
            }
        }
    }

    fun search(context: Context) = page(context, query.trim(), 0)

    fun move(context: Context, direction: Int) =
        page(context, currentQuery, (offset + direction * 30).coerceAtLeast(0))

    private fun page(context: Context, search: String, start: Int) {
        val active = token ?: return
        run("Loading history…") {
            val response = withContext(Dispatchers.IO) {
                PortableBackup.call(context, "history.page") {
                    put("token", active)
                    put("query", search)
                    put("offset", start)
                }.jsonObject
            }
            updatePage(response, start)
            currentQuery = search
            message = ""
        }
    }

    private fun updatePage(response: JsonObject, start: Int) {
        rows = response.getValue("items").jsonArray.map {
            val item = it.jsonObject
            Item(
                title = item.getValue("title").jsonPrimitive.content,
                summary = item.getValue("summary").jsonPrimitive.content,
                kind = item.getValue("kind").jsonPrimitive.content,
                network = item.getValue("network").jsonPrimitive.content,
                timestamp = item.getValue("timestamp").jsonPrimitive.long,
                retained = item.getValue("retained").jsonPrimitive.boolean,
                attachment = item["attachment"]?.jsonPrimitive?.content,
                unavailable = item["attachment_unavailable"]?.jsonPrimitive?.boolean ?: false,
            )
        }
        offset = start
        total = response.getValue("total").jsonPrimitive.int
    }

    fun saveAttachment(context: Context, uri: Uri?) {
        val digest = attachmentToSave ?: return
        attachmentToSave = null
        val active = token ?: return
        if (uri == null) return
        run("Saving a copy of the attachment…", "The attachment copy could not be verified. The selected file may be incomplete.") {
            val receipt = withContext(Dispatchers.IO) {
                checkNotNull(context.contentResolver.openFileDescriptor(uri, "w")).use { fd ->
                    PortableBackup.call(context, "history.attachment") {
                        put("token", active)
                        put("digest", digest)
                        put("fd", fd.fd)
                    }.jsonObject
                }
            }
            verify(context, uri, receipt)
            message = "Attachment copy saved and verified."
        }
    }

    private suspend fun verify(context: Context, uri: Uri, receipt: JsonObject) {
        message = "Reopening and verifying the saved file…"
        withContext(Dispatchers.IO) {
            checkNotNull(context.contentResolver.openFileDescriptor(uri, "r")).use { fd ->
                PortableBackup.call(context, "verify") {
                    put("fd", fd.fd)
                    put("digest", receipt.getValue("digest"))
                    put("bytes", receipt.getValue("bytes"))
                }
            }
        }
    }

    fun close(context: Context) {
        if (busy) return
        val active = token
        if (active == null) {
            dismiss()
        } else {
            run("Closing private history…") {
                withContext(Dispatchers.IO) { PortableBackup.call(context, "history.close") { put("token", active) } }
                dismiss()
            }
        }
    }

    private fun dismiss() {
        token = null
        counts = null
        attachmentToSave = null
        rows = emptyList()
        resetPrompt()
        screen = null
    }

    private fun run(progress: String, failure: String = "The history action could not be completed.", action: suspend () -> Unit) {
        if (busy) return
        busy = true
        message = progress
        scope.launch {
            try {
                action()
            } catch (_: Exception) {
                message = failure
            } finally {
                busy = false
            }
        }
    }
}
