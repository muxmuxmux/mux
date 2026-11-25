package io.most.app

import android.Manifest
import android.content.ContentUris
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.provider.DocumentsContract
import android.provider.MediaStore
import android.util.Log
import androidx.core.content.ContextCompat
import io.most.shared.GPhotosAccess
import io.most.shared.GPhotosHook
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Google Photos Takeout exports (google-photos.md). The core downloads and reads the parts; this
 * side opens the in-app browser ([TakeoutBrowserActivity]), watches one granted folder, opens
 * picked files in place (by descriptor, never copied), tells the core whether the network is
 * metered, and lists the phone's photos for matching when the user allowed it. File names, URLs,
 * cookies and people's names are never logged.
 */
object GooglePhotos {
    private const val TAG = "most"
    const val PERIOD_MS = 15 * 60_000L
    private const val PREF_TREE = "gphotos_tree"
    private const val STORAGE_AUTHORITY = "com.android.externalstorage.documents"
    private val NAME = Regex("(?i)^takeout-.*\\.(zip|tgz|tar\\.gz)$")
    private val PARTIAL = Regex("(?i)\\.(crdownload|part|tmp)$")

    private val worker = Executors.newSingleThreadExecutor()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val main = Handler(Looper.getMainLooper())
    private val queued = AtomicBoolean(false)
    private val started = AtomicBoolean(false)
    private var observer: ContentObserver? = null
    private val pending = Runnable { scanNow() }
    /** The size of each file at the last look, so a file still being written waits. */
    private val lastSizes = HashMap<String, Long>()
    @Volatile private var app: Context? = null

    private fun prefs(c: Context) = c.getSharedPreferences("most", Context.MODE_PRIVATE)

    /** Where the folder picker opens: Download/. */
    fun initialUri(): Uri = DocumentsContract.buildDocumentUri(STORAGE_AUTHORITY, "primary:Download")

    private fun tree(c: Context): Uri? {
        val uri = prefs(c).getString(PREF_TREE, null)?.let(Uri::parse) ?: return null
        return uri.takeIf { u -> c.contentResolver.persistedUriPermissions.any { it.uri == u && it.isReadPermission } }
    }

    fun mediaPermission(): String =
        if (Build.VERSION.SDK_INT >= 33) Manifest.permission.READ_MEDIA_IMAGES else Manifest.permission.READ_EXTERNAL_STORAGE

    private fun mediaGranted(c: Context) =
        ContextCompat.checkSelfPermission(c, mediaPermission()) == PackageManager.PERMISSION_GRANTED

    /** Publishes the state, follows the network and looks at the folder. Called at start and on resume. */
    fun start(context: Context) {
        val c = context.applicationContext
        app = c
        if (io.most.shared.AndroidContent.context == null) io.most.shared.AndroidContent.context = c
        GPhotosHook.access.value = GPhotosAccess.Available
        val t = tree(c)
        GPhotosHook.folder.value = t?.let { folderLabel(it) }.orEmpty()
        GPhotosHook.mediaAccess.value = mediaGranted(c)
        if (started.compareAndSet(false, true)) {
            watchNetwork(c)
            scope.launch {
                AndroidCore.events.collect { e ->
                    if ((e["type"] as? JsonPrimitive)?.content != "gphotos.changed") return@collect
                    (e["delete_uri"] as? JsonPrimitive)?.content?.let { deleteDocument(c, it) }
                }
            }
        }
        if (t != null && observer == null) {
            observer = object : ContentObserver(main) {
                override fun onChange(selfChange: Boolean) = schedule(10_000)
            }.also { c.contentResolver.registerContentObserver(MediaStore.Files.getContentUri("external"), true, it) }
        }
        if (t != null) scanNow()
    }

    fun periodic(context: Context) {
        app = context.applicationContext
        if (tree(context) != null) scanNow()
    }

    private fun schedule(delayMs: Long) {
        main.removeCallbacks(pending)
        main.postDelayed(pending, delayMs)
    }

    /** The core's Wi-Fi only rule needs to know when the network is metered. */
    private fun watchNetwork(c: Context) {
        val cm = c.getSystemService(ConnectivityManager::class.java) ?: return
        fun report(caps: NetworkCapabilities?) {
            val metered = caps == null || !caps.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED)
            worker.execute {
                runCatching {
                    AndroidCore.ensureStarted(c)
                    AndroidCore.callBlocking("gphotos.network", buildJsonObject { put("metered", metered) })
                }
            }
        }
        report(cm.getNetworkCapabilities(cm.activeNetwork))
        runCatching {
            cm.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) = report(caps)
                override fun onLost(network: Network) = report(null)
            })
        }
    }

    /** The folder picker's answer. Read access to list and open; write access only to delete a part when asked. */
    fun onFolderPicked(context: Context, uri: Uri?) {
        val c = context.applicationContext
        if (uri == null) return
        try {
            c.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
        } catch (e: SecurityException) {
            try {
                c.contentResolver.takePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION)
            } catch (e2: SecurityException) {
                GPhotosHook.note.value = "Android did not let most keep access to that folder. Pick a folder inside Download."
                return
            }
        }
        val old = prefs(c).getString(PREF_TREE, null)?.let(Uri::parse)
        if (old != null && old != uri) releaseGrant(c, old)
        prefs(c).edit().putString(PREF_TREE, uri.toString()).apply()
        GPhotosHook.note.value = ""
        start(c)
    }

    fun stopFolder(context: Context) {
        val c = context.applicationContext
        prefs(c).getString(PREF_TREE, null)?.let(Uri::parse)?.let { releaseGrant(c, it) }
        prefs(c).edit().remove(PREF_TREE).apply()
        observer?.let { c.contentResolver.unregisterContentObserver(it) }
        observer = null
        GPhotosHook.folder.value = ""
    }

    private fun releaseGrant(c: Context, uri: Uri) {
        runCatching {
            c.contentResolver.releasePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_GRANT_WRITE_URI_PERMISSION)
        }
        runCatching { c.contentResolver.releasePersistableUriPermission(uri, Intent.FLAG_GRANT_READ_URI_PERMISSION) }
    }

    /** Import now, and every look at the folder. */
    fun scanNow() {
        val c = app ?: return
        if (!queued.compareAndSet(false, true)) return
        worker.execute {
            queued.set(false)
            try {
                val t = tree(c) ?: return@execute
                val files = list(c, t)
                AndroidCore.ensureStarted(c)
                val res = AndroidCore.callBlocking("gphotos.folder", buildJsonObject { put("files", JsonArray(files.map { it.second })) }) as? JsonObject
                val read = (res?.get("read") as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.content }.orEmpty()
                for (uri in read) {
                    val name = files.firstOrNull { it.first == uri }?.second?.get("name")?.let { (it as JsonPrimitive).content } ?: continue
                    importDocument(c, Uri.parse(uri), name, "folder")
                }
            } catch (e: Exception) {
                Log.w(TAG, "Google Photos folder scan failed: ${e.javaClass.simpleName}")
            }
        }
    }

    /** The folder's takeout parts, skipping files whose size changed since the last look. */
    private fun list(c: Context, tree: Uri): List<Pair<String, JsonObject>> {
        val cols = arrayOf(
            DocumentsContract.Document.COLUMN_DOCUMENT_ID, DocumentsContract.Document.COLUMN_DISPLAY_NAME,
            DocumentsContract.Document.COLUMN_MIME_TYPE, DocumentsContract.Document.COLUMN_SIZE,
        )
        val out = ArrayList<Pair<String, JsonObject>>()
        val children = DocumentsContract.buildChildDocumentsUriUsingTree(tree, DocumentsContract.getTreeDocumentId(tree))
        c.contentResolver.query(children, cols, null, null, null)?.use { cur ->
            while (cur.moveToNext()) {
                val id = cur.getString(0) ?: continue
                val name = cur.getString(1).orEmpty()
                if (cur.getString(2) == DocumentsContract.Document.MIME_TYPE_DIR || !NAME.matches(name) || PARTIAL.containsMatchIn(name)) continue
                val size = if (cur.isNull(3)) 0 else cur.getLong(3)
                val uri = DocumentsContract.buildDocumentUriUsingTree(tree, id).toString()
                val before = lastSizes.put(uri, size)
                if (before == null || before != size) continue // seen for the first time, or still growing
                out += uri to buildJsonObject { put("uri", uri); put("name", name); put("size", size) }
            }
        }
        if (lastSizes.isNotEmpty() && out.isEmpty()) schedule(60_000)
        return out
    }

    /**
     * Hands a document to the core through its descriptor: the core takes its own duplicate of the
     * descriptor before the call returns, so this one is closed right after. Nothing is copied. The
     * path /proc/self/fd/<n> is not used: reopening it goes back to the file's path in shared
     * storage, which MediaProvider refuses to an app that holds only a document grant.
     */
    private fun importDocument(c: Context, uri: Uri, name: String, origin: String) {
        var pfd: ParcelFileDescriptor? = null
        try {
            pfd = c.contentResolver.openFileDescriptor(uri, "r")
            if (pfd == null) {
                GPhotosHook.note.value = "The file couldn't be read: Android gave most nothing to read."
                return
            }
            AndroidCore.ensureStarted(c)
            AndroidCore.callBlocking("gphotos.import", buildJsonObject {
                put("fd", pfd.fd)
                put("name", name)
                put("origin", origin)
                if (origin == "folder") put("uri", uri.toString())
            })
            GPhotosHook.note.value = ""
        } catch (e: SecurityException) {
            Log.w(TAG, "Google Photos import: no access to the document")
            GPhotosHook.note.value = if (origin == "folder") "Android didn't give most access to this folder — pick it again."
            else "Android didn't give most access to this file — pick it again."
        } catch (e: java.io.FileNotFoundException) {
            Log.w(TAG, "Google Photos import: the document is gone")
            GPhotosHook.note.value = "The file couldn't be read: it is no longer there."
        } catch (e: io.most.shared.CoreError) {
            // The core's reason names no file and no person.
            Log.w(TAG, "Google Photos import failed to open: ${e.message}")
            GPhotosHook.note.value = e.message?.takeIf { it.isNotBlank() } ?: "The file couldn't be read."
        } catch (e: Exception) {
            Log.w(TAG, "Google Photos import failed to open: ${e.javaClass.simpleName}")
            GPhotosHook.note.value = e.message?.takeIf { it.isNotBlank() } ?: "The file couldn't be read."
        } finally {
            runCatching { pfd?.close() }
        }
    }

    /** The file picker's answer: one archive part, read in place. */
    fun onFilePicked(context: Context, uri: Uri?) {
        val c = context.applicationContext
        if (uri == null) return
        worker.execute {
            var name = "takeout-picked"
            runCatching {
                c.contentResolver.query(uri, arrayOf(android.provider.OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
                    if (it.moveToFirst()) name = it.getString(0) ?: name
                }
            }
            importDocument(c, uri, name, "file")
        }
    }

    /** Delete after reading: only parts of the watched folder, only when the user turned it on. */
    private fun deleteDocument(c: Context, uri: String) {
        worker.execute {
            val ok = runCatching { DocumentsContract.deleteDocument(c.contentResolver, Uri.parse(uri)) }.getOrDefault(false)
            if (!ok) Log.w(TAG, "Couldn't delete a read Google Photos part")
        }
    }

    /** Match photos on this phone (google-photos.md): only with the photo permission. */
    fun matchPhotos(context: Context) {
        val c = context.applicationContext
        if (!mediaGranted(c)) return
        GPhotosHook.mediaAccess.value = true
        worker.execute {
            try {
                val images = ArrayList<JsonObject>()
                val cols = arrayOf(MediaStore.Images.Media._ID, MediaStore.Images.Media.DISPLAY_NAME,
                    MediaStore.Images.Media.SIZE, MediaStore.Images.Media.DATE_TAKEN)
                c.contentResolver.query(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, cols, null, null, null)?.use { cur ->
                    while (cur.moveToNext()) {
                        val id = cur.getLong(0)
                        images += buildJsonObject {
                            put("id", id.toString())
                            put("uri", ContentUris.withAppendedId(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, id).toString())
                            put("name", cur.getString(1).orEmpty())
                            put("size", if (cur.isNull(2)) 0 else cur.getLong(2))
                            put("taken", if (cur.isNull(3)) 0 else cur.getLong(3))
                        }
                    }
                }
                AndroidCore.ensureStarted(c)
                AndroidCore.callBlocking("gphotos.match_local", buildJsonObject { put("images", JsonArray(images)) })
            } catch (e: Exception) {
                Log.w(TAG, "Matching the phone's photos failed: ${e.javaClass.simpleName}")
            }
        }
    }

    /** Matches again at most once a day, at start, when the user allowed photos. */
    fun matchDaily(context: Context) {
        val c = context.applicationContext
        if (!mediaGranted(c)) return
        val last = prefs(c).getLong("gphotos_matched", 0)
        if (System.currentTimeMillis() - last < 24 * 3600_000L) return
        prefs(c).edit().putLong("gphotos_matched", System.currentTimeMillis()).apply()
        matchPhotos(c)
    }

    private fun folderLabel(tree: Uri): String =
        runCatching { DocumentsContract.getTreeDocumentId(tree).substringAfter(':') }.getOrDefault("").ifBlank { "Internal storage" }

    /** Opens the in-app browser on an export's part links. */
    fun openExport(context: Context, links: List<String>, exportId: String) {
        val i = Intent(context, TakeoutBrowserActivity::class.java)
            .putStringArrayListExtra(TakeoutBrowserActivity.EXTRA_LINKS, ArrayList(links))
            .putExtra(TakeoutBrowserActivity.EXTRA_EXPORT, exportId)
        if (context !is android.app.Activity) i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        context.startActivity(i)
    }
}
