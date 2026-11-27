package io.most.shared

import android.content.Context
import android.system.ErrnoException
import android.system.Os
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import java.nio.file.Path

internal enum class StorageCategory(val label: String, val detail: String = "") {
    Database("Messages and app databases", "SQLite files, including journals"),
    Graph("Graph", "SQLite files shared by Graph sources"),
    Media("Retained media and blobs", "Attachments, photos, and avatars in the app store"),
    Tiles("Map tiles"),
    Previews("Link-preview text"),
    LinkImages("Link-preview images"),
    Thumbnails("Notification thumbnails"),
    Models("On-device models"),
    Logs("Logs"),
    Staging("Picked and staged files"),
    Cache("Other temporary files"),
    Other("Other private app files"),
}

internal data class StorageUsage(val category: StorageCategory, val count: Int, val bytes: Long)
internal data class StorageInventory(val usage: List<StorageUsage>, val complete: Boolean)

internal class AndroidStorage private constructor(context: Context) {
    private val cacheDir = context.cacheDir.toPath().toAbsolutePath().normalize()
    private val dataDir = context.dataDir.toPath().toAbsolutePath().normalize()
    private val coreDir = context.filesDir.toPath().toAbsolutePath().normalize().resolve("most")
    private val prefs = context.getSharedPreferences("storage", Context.MODE_PRIVATE)

    val tiles = cache("tiles", Regex("[0-9]+/[0-9]+/[0-9]+\\.png"))
    val previews = cache("linkpreviews", Regex("og-[0-9a-f]{1,8}"))
    val linkImages = cache("linkimages", Regex("[0-9a-f]{1,8}-[0-9]+"))

    private fun cache(name: String, pattern: Regex) = ManagedFileCache(
        cacheDir.resolve(name),
        owns = { pattern.matches(it.toString()) },
        load = { CachePolicy(prefs.getBoolean("$name.store", true), prefs.getInt("$name.limit", 0)) },
        save = { prefs.edit().putBoolean("$name.store", it.store).putInt("$name.limit", it.limitMiB).commit() },
    )

    suspend fun inventory(): StorageInventory = withContext(Dispatchers.IO) {
        val counts = IntArray(StorageCategory.entries.size)
        val sizes = LongArray(StorageCategory.entries.size)
        val seen = HashSet<Any>()
        var statComplete = true
        val complete = walkStorage(dataDir, { ensureActive() }) {
            val key = try {
                // Android's BasicFileAttributes may omit fileKey. Check hard links explicitly.
                val stat = Os.lstat(it.path.toString())
                if (stat.st_nlink > 1) stat.st_dev to stat.st_ino else null
            } catch (error: ErrnoException) {
                if (error.errno != android.system.OsConstants.ENOENT) statComplete = false
                return@walkStorage
            }
            if (key != null && !seen.add(key)) return@walkStorage
            val category = category(it.path).ordinal
            counts[category]++
            sizes[category] += it.size
        }
        StorageInventory(StorageCategory.entries.map { StorageUsage(it, counts[it.ordinal], sizes[it.ordinal]) }, complete && statComplete)
    }

    private fun category(path: Path): StorageCategory {
        if (path.startsWith(coreDir) && path != coreDir) {
            val top = coreDir.relativize(path).getName(0).toString()
            return when {
                top in graphFiles -> StorageCategory.Graph
                top in mainDbFiles -> StorageCategory.Database
                top == "blobs" -> StorageCategory.Media
                top == "models" -> StorageCategory.Models
                top == "logs" -> StorageCategory.Logs
                top == "cache" -> StorageCategory.Cache
                else -> StorageCategory.Other
            }
        }
        if (path.startsWith(cacheDir) && path != cacheDir) {
            return when (cacheDir.relativize(path).getName(0).toString()) {
                "tiles" -> if (tiles.isOwned(path)) StorageCategory.Tiles else StorageCategory.Cache
                "linkpreviews" -> if (previews.isOwned(path)) StorageCategory.Previews else StorageCategory.Cache
                "linkimages" -> if (linkImages.isOwned(path)) StorageCategory.LinkImages else StorageCategory.Cache
                "notif" -> StorageCategory.Thumbnails
                "picked" -> StorageCategory.Staging
                else -> StorageCategory.Cache
            }
        }
        return when (dataDir.relativize(path).getName(0).toString()) {
            "databases" -> StorageCategory.Database
            "code_cache" -> StorageCategory.Cache
            else -> if (path.startsWith(coreDir.resolveSibling("speech")) || path.startsWith(coreDir.resolveSibling("opus"))) {
                StorageCategory.Models
            } else StorageCategory.Other
        }
    }

    companion object {
        private val graphFiles = sqliteFiles("graph.db")
        private val mainDbFiles = sqliteFiles("most.db")
        private fun sqliteFiles(name: String) = setOf(name, "$name-wal", "$name-shm", "$name-journal")

        @Volatile private var instance: AndroidStorage? = null
        fun get(context: Context): AndroidStorage = instance ?: synchronized(this) {
            instance ?: AndroidStorage(context.applicationContext).also { instance = it }
        }
    }
}
