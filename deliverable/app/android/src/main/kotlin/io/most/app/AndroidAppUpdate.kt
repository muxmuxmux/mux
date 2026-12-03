package io.most.app

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.ApplicationInfo
import android.content.pm.PackageInstaller
import android.content.pm.PackageManager
import android.content.pm.Signature
import android.net.ConnectivityManager
import android.net.Uri
import android.provider.Settings
import android.util.Log
import io.most.shared.ApkArchive
import io.most.shared.AppUpdateFiles
import io.most.shared.AppUpdateHost
import io.most.shared.AppUpdateNetwork
import io.most.shared.AppUpdatePrefs
import io.most.shared.AppUpdater
import io.most.shared.AppUpdates
import io.most.shared.InstalledApp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

/**
 * The direct edition's updater on Android (apps.md "Direct Android updates"). The checks themselves
 * are io.most.shared.AppUpdatePolicy; this file is only the Android side of its small interfaces.
 */
object AndroidAppUpdate {
    private const val TAG = "most"

    /** Registers the updater in the direct edition only; Play and F-Droid get none and show nothing. */
    fun install(context: Context) {
        if (!BuildConfig.DIRECT_EDITION) return
        val app = context.applicationContext
        val updater = AppUpdater(Host(app), Network(app), Files(app), Prefs(app))
        AppUpdates.updater.value = updater
        CoroutineScope(Dispatchers.IO).launch {
            try { updater.restore() } catch (e: Exception) { Log.w(TAG, "Update state could not be restored: ${e.javaClass.simpleName}") }
        }
    }

    /**
     * The foreground service's shared periodic tick; the updater throttles itself to every 6 hours.
     * A download runs beside the tick, so it never holds up the other periodic syncs.
     */
    fun periodic(scope: CoroutineScope) {
        val updater = AppUpdates.updater.value ?: return
        scope.launch(Dispatchers.IO) {
            try { updater.periodic() } catch (e: kotlinx.coroutines.CancellationException) { throw e } catch (e: Exception) {
                Log.w(TAG, "Update check failed: ${e.javaClass.simpleName}")
            }
        }
    }

    private fun sha256(bytes: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }

    private fun certs(signatures: Array<Signature>?): List<String> = signatures.orEmpty().map { sha256(it.toByteArray()) }

    private fun apkFile(context: Context) = File(context.cacheDir, "updates/mux-update.apk")

    private class Host(private val context: Context) : AppUpdateHost {
        override val direct = BuildConfig.DIRECT_EDITION
        override val debuggable = context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0

        override fun installed(): InstalledApp {
            val info = context.packageManager.getPackageInfo(context.packageName, PackageManager.GET_SIGNING_CERTIFICATES)
            val signing = info.signingInfo
            val cert = if (signing == null || signing.hasMultipleSigners()) null else certs(signing.apkContentsSigners).singleOrNull()
            return InstalledApp(context.packageName, info.longVersionCode, cert)
        }

        override fun now() = System.currentTimeMillis()

        override suspend fun install(): Boolean = withContext(Dispatchers.IO) {
            val pm = context.packageManager
            if (!pm.canRequestPackageInstalls()) {
                // Android's "Install unknown apps" for mux; the user comes back and taps Install again.
                AppUpdates.updater.value?.needsInstallPermission()
                context.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:${context.packageName}"))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                return@withContext false
            }
            val file = apkFile(context)
            val installer = pm.packageInstaller
            val params = PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL).apply {
                setAppPackageName(context.packageName)
                setSize(file.length())
            }
            val id = installer.createSession(params)
            try {
                installer.openSession(id).use { session ->
                    session.openWrite("mux.apk", 0, file.length()).use { out ->
                        file.inputStream().use { it.copyTo(out) }
                        session.fsync(out)
                    }
                    val callback = PendingIntent.getBroadcast(
                        context, id, Intent(context, AppUpdateInstallReceiver::class.java),
                        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE,
                    )
                    session.commit(callback.intentSender)
                }
                true
            } catch (e: Exception) {
                runCatching { installer.abandonSession(id) }
                Log.w(TAG, "Update install could not start: ${e.javaClass.simpleName}")
                false
            }
        }
    }

    private class Network(private val context: Context) : AppUpdateNetwork {
        private fun open(url: String): HttpURLConnection = (URL(url).openConnection() as HttpURLConnection).apply {
            connectTimeout = 20_000
            readTimeout = 60_000
            instanceFollowRedirects = true
            setRequestProperty("User-Agent", "mux-android-updater")
        }

        override suspend fun fetchText(url: String): String = withContext(Dispatchers.IO) {
            val c = open(url)
            try {
                if (c.responseCode !in 200..299) error("HTTP ${c.responseCode}")
                c.inputStream.use { it.readBytes().decodeToString() }
            } finally { c.disconnect() }
        }

        override suspend fun download(url: String) = withContext(Dispatchers.IO) {
            val target = apkFile(context)
            target.parentFile?.mkdirs()
            val part = File(target.path + ".part")
            val c = open(url)
            try {
                if (c.responseCode !in 200..299) error("HTTP ${c.responseCode}")
                c.inputStream.use { input -> part.outputStream().use { input.copyTo(it) } }
            } catch (e: Exception) {
                part.delete()
                throw e
            } finally { c.disconnect() }
            target.delete()
            if (!part.renameTo(target)) { part.delete(); error("The download could not be saved") }
        }

        override fun metered(): Boolean =
            context.getSystemService(ConnectivityManager::class.java)?.isActiveNetworkMetered ?: true
    }

    private class Files(private val context: Context) : AppUpdateFiles {
        override fun exists() = apkFile(context).isFile

        override fun sha256(): String {
            val md = MessageDigest.getInstance("SHA-256")
            apkFile(context).inputStream().use { input ->
                val buf = ByteArray(1 shl 16)
                while (true) { val n = input.read(buf); if (n < 0) break; md.update(buf, 0, n) }
            }
            return md.digest().joinToString("") { "%02x".format(it) }
        }

        override fun inspect(): ApkArchive? {
            val info = context.packageManager.getPackageArchiveInfo(apkFile(context).path, PackageManager.GET_SIGNING_CERTIFICATES)
                ?: return null
            val signing = info.signingInfo ?: return null
            val multiple = signing.hasMultipleSigners()
            return ApkArchive(
                packageName = info.packageName,
                versionCode = info.longVersionCode,
                debuggable = (info.applicationInfo?.flags ?: 0) and ApplicationInfo.FLAG_DEBUGGABLE != 0,
                signers = certs(signing.apkContentsSigners),
                lineage = if (multiple) emptyList() else certs(signing.signingCertificateHistory),
            )
        }

        override fun delete() {
            val f = apkFile(context)
            f.delete()
            File(f.path + ".part").delete()
        }
    }

    private class Prefs(context: Context) : AppUpdatePrefs {
        private val p = context.getSharedPreferences("app_update", Context.MODE_PRIVATE)
        override var autoCheck: Boolean
            get() = p.getBoolean("auto_check", true)
            set(v) { p.edit().putBoolean("auto_check", v).apply() }
        override var lastCheckMs: Long?
            get() = p.getLong("last_check", -1L).takeIf { it >= 0 }
            set(v) { p.edit().apply { if (v == null) remove("last_check") else putLong("last_check", v) }.apply() }
        override var lastManifest: String?
            get() = p.getString("last_manifest", null)
            set(v) { p.edit().putString("last_manifest", v).apply() }
        override var dismissedCode: Long?
            get() = p.getLong("dismissed_code", -1L).takeIf { it >= 0 }
            set(v) { p.edit().apply { if (v == null) remove("dismissed_code") else putLong("dismissed_code", v) }.apply() }
    }
}

/** Android's installer reports back: it asks the user, or the install finished or failed. */
class AppUpdateInstallReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val updater = AppUpdates.updater.value
        when (val status = intent.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE)) {
            PackageInstaller.STATUS_PENDING_USER_ACTION -> {
                @Suppress("DEPRECATION")
                val confirm = intent.getParcelableExtra<Intent>(Intent.EXTRA_INTENT) ?: return
                context.startActivity(confirm.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            PackageInstaller.STATUS_SUCCESS -> updater?.onInstallResult(true, null)
            else -> {
                val message = if (status == PackageInstaller.STATUS_FAILURE_ABORTED) "cancelled"
                    else intent.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE)
                updater?.onInstallResult(false, message)
                    ?: File(context.cacheDir, "updates/mux-update.apk").delete()
            }
        }
    }
}
