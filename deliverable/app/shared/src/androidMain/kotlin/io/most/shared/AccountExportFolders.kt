package io.most.shared

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.DocumentsContract
import android.provider.DocumentsContract.Document
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Each folder is an explicit opt-in for one account. Only direct children are considered. */
object AccountExportFolders {
    const val PeriodMs = 15 * 60_000L
    private const val MaxChildren = 2000
    private const val DownloadGraceMs = 60_000L
    private val lock = Mutex()
    internal val changed = MutableStateFlow(0)
    private val statuses = mutableMapOf<String, CheckStatus>()

    internal enum class CheckStatus(val message: String, val isError: Boolean = false) {
        NoNewExport("No new export found."),
        Imported("New export imported."),
        Unreadable("The newest file couldn't be read. Save a fresh export or choose a file manually.", isError = true),
        Retry("Couldn't check the folder. Try again.", isError = true),
        CheckAccess("Couldn't check the folder. Check access or choose it again.", isError = true),
    }

    @Serializable
    private data class Watch(val folder: String, val network: String, val skipped: String = "")

    private data class Archive(val id: String, val modified: Long, val size: Long) {
        val signature: String get() = "$modified:$size:$id"
    }

    private fun prefs(context: Context) = context.getSharedPreferences("account_export_folders", Context.MODE_PRIVATE)
    private fun watch(value: String?): Watch? = value?.let { runCatching { MostJson.decodeFromString(Watch.serializer(), it) }.getOrNull() }

    internal suspend fun state(context: Context, accountId: String): Pair<Boolean, CheckStatus?> = lock.withLock {
        (watch(prefs(context).getString(accountId, null)) != null) to statuses[accountId]
    }

    internal suspend fun choose(context: Context, accountId: String, network: String, tree: Uri) = withContext(Dispatchers.IO) {
        lock.withLock {
            val prefs = prefs(context)
            fun folderId(uri: Uri) = uri.authority to DocumentsContract.getTreeDocumentId(uri)
            val identity = folderId(tree)
            check(prefs.all.none { (id, raw) ->
                id != accountId && watch(raw as? String)?.let { folderId(Uri.parse(it.folder)) == identity } == true
            }) { "Choose a separate folder for this account." }
            context.contentResolver.takePersistableUriPermission(tree, Intent.FLAG_GRANT_READ_URI_PERMISSION)
            val prior = watch(prefs.getString(accountId, null))
            if (prior?.folder != tree.toString()) {
                check(prefs.edit().putString(accountId, MostJson.encodeToString(Watch.serializer(), Watch(tree.toString(), network))).commit())
            }
            statuses.remove(accountId)
            changed.value++
        }
    }

    internal suspend fun stop(context: Context, accountId: String) = withContext(Dispatchers.IO) {
        lock.withLock {
            // SAF grants may also be used by a picker or another folder-backed feature.
            check(prefs(context).edit().remove(accountId).commit())
            statuses.remove(accountId)
            changed.value++
        }
    }

    internal suspend fun importFile(client: CoreClient, accountId: String, fd: Int): FileImportStatus = lock.withLock {
        client.request("directory.import", buildJsonObject {
            put("account_id", accountId)
            put("fd", fd)
        })
    }

    suspend fun scan(context: Context, client: CoreClient, onlyAccount: String? = null, manual: Boolean = false) = withContext(Dispatchers.IO) {
        lock.withLock {
            val prefs = prefs(context)
            val watches = prefs.all.mapNotNull { (accountId, raw) ->
                if (onlyAccount != null && onlyAccount != accountId) null
                else watch(raw as? String)?.let { accountId to it }
            }
            if (watches.isEmpty()) return@withLock
            val accounts = try {
                client.request<List<Account>>("accounts.list").associateBy { it.id }
            } catch (e: Exception) {
                e.rethrowCancellation()
                if (manual && onlyAccount != null) {
                    statuses[onlyAccount] = CheckStatus.Retry
                    changed.value++
                }
                return@withLock
            }
            for ((accountId, watch) in watches) {
                if (accounts[accountId]?.network != watch.network) {
                    prefs.edit().remove(accountId).commit()
                    statuses.remove(accountId)
                    continue
                }
                try {
                    val params = buildJsonObject { put("account_id", accountId) }
                    val lastImport = client.request<FileImportStatus>("directory.import_status", params).at
                    val tree = Uri.parse(watch.folder)
                    val latest = newest(context, tree, watch.network, lastImport)
                    if (latest == null) {
                        if (manual) statuses[accountId] = CheckStatus.NoNewExport
                        else if (statuses[accountId]?.isError == true) statuses.remove(accountId)
                    } else if (!manual && latest.signature == watch.skipped) {
                        statuses[accountId] = CheckStatus.Unreadable
                    } else {
                        val child = DocumentsContract.buildDocumentUriUsingTree(tree, latest.id)
                        val fd = checkNotNull(context.contentResolver.openFileDescriptor(child, "r"))
                        fd.use {
                            try {
                                client.call("directory.import", buildJsonObject {
                                    put("account_id", accountId)
                                    put("fd", it.fd)
                                })
                                statuses[accountId] = CheckStatus.Imported
                            } catch (e: CoreError) {
                                if (e.message?.startsWith("Couldn't read this export.") != true) throw e
                                val next = watch.copy(skipped = latest.signature)
                                check(prefs.edit().putString(accountId, MostJson.encodeToString(Watch.serializer(), next)).commit())
                                statuses[accountId] = CheckStatus.Unreadable
                            }
                        }
                    }
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    statuses[accountId] = CheckStatus.CheckAccess
                }
            }
            changed.value++
        }
    }

    private fun newest(context: Context, tree: Uri, network: String, after: Long): Archive? {
        val children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree))
        val columns = arrayOf(Document.COLUMN_DOCUMENT_ID, Document.COLUMN_DISPLAY_NAME, Document.COLUMN_SIZE, Document.COLUMN_LAST_MODIFIED)
        val resolver = context.contentResolver
        val now = System.currentTimeMillis()
        return checkNotNull(resolver.query(children, columns, null, null, null)).use { rows ->
            check(!rows.extras.getBoolean(DocumentsContract.EXTRA_LOADING) && !rows.extras.containsKey(DocumentsContract.EXTRA_ERROR))
            var newest: Archive? = null
            var scanned = 0
            while (rows.moveToNext()) {
                check(++scanned <= MaxChildren)
                val id = rows.getString(0) ?: continue
                val name = rows.getString(1)?.lowercase() ?: continue
                if (!name.endsWith(".zip") && when (network) {
                        "linkedin" -> name != "connections.csv"
                        "messenger" -> name != "friends.json" && name != "your_friends.json"
                        else -> true
                    }) continue
                val size = rows.getLong(2)
                val modified = rows.getLong(3)
                if (size <= 0 || modified <= after || modified > now - DownloadGraceMs) continue
                val prior = newest
                if (prior == null || modified > prior.modified || modified == prior.modified && id > prior.id) {
                    newest = Archive(id, modified, size)
                }
            }
            newest
        }
    }
}

@Composable
internal actual fun exportFolderConfigured(accountId: String): Boolean? {
    val context = LocalContext.current.applicationContext
    val changes by AccountExportFolders.changed.collectAsState()
    val configured by androidx.compose.runtime.produceState<Boolean?>(null, accountId, changes) {
        value = withContext(Dispatchers.IO) { AccountExportFolders.state(context, accountId).first }
    }
    return configured
}

@Composable
internal actual fun ExportFolderControls(api: Api, accountId: String, network: String, enabled: Boolean): suspend () -> Unit {
    val context = LocalContext.current.applicationContext
    val scope = rememberCoroutineScope()
    val changes by AccountExportFolders.changed.collectAsState()
    val state by androidx.compose.runtime.produceState<Pair<Boolean, AccountExportFolders.CheckStatus?>>(false to null, accountId, changes) {
        value = AccountExportFolders.state(context, accountId)
    }
    var error by remember(accountId) { mutableStateOf("") }
    var checking by remember(accountId) { mutableStateOf(false) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { tree ->
        if (tree != null) scope.launch {
            try {
                error = ""
                AccountExportFolders.choose(context, accountId, network, tree)
                AccountExportFolders.scan(context, api.client, accountId)
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = if (e.message == "Choose a separate folder for this account.") e.message.orEmpty()
                    else "Couldn't keep access to this folder."
            }
        }
    }
    Text("For automatic imports, save completed exports for this account in a dedicated folder.")
    TextButton(onClick = { picker.launch(null) }, enabled = enabled && !checking) {
        Text(if (state.first) "Change watched folder" else "Choose export folder")
    }
    if (state.first) {
        TextButton(enabled = enabled && !checking, onClick = {
            error = ""
            checking = true
            scope.launch {
                try {
                    AccountExportFolders.scan(context, api.client, accountId, manual = true)
                } finally {
                    checking = false
                }
            }
        }) {
            Text(if (checking) "Checking…" else "Check folder")
        }
        if (!checking && error.isBlank()) {
            state.second?.let { status ->
                Text(status.message, color = if (status.isError) MaterialTheme.colorScheme.error
                    else MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        TextButton(enabled = enabled && !checking, onClick = {
            scope.launch {
                try { AccountExportFolders.stop(context, accountId) } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = "Couldn't stop watching the folder."
                }
            }
        }) { Text("Stop watching") }
    }
    if (error.isNotBlank() && !checking) Text(error, color = MaterialTheme.colorScheme.error)
    return { AccountExportFolders.stop(context, accountId) }
}

internal actual suspend fun importDirectoryFile(api: Api, accountId: String, fd: Int): FileImportStatus =
    AccountExportFolders.importFile(api.client, accountId, fd)
