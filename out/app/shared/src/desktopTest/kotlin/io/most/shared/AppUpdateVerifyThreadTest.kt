package io.most.shared

import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.runBlocking
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.Executors
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

/** apps.md "Direct Android updates": the downloaded APK is hashed and read off the thread that taps. */
class AppUpdateVerifyThreadTest {
    private val cert = "a".repeat(64)
    private val apkSha = "1234abcd".repeat(8)
    private val feed = """
        {"version": "9.8.7", "androidVersionCode": 2030010100, "androidPackage": "io.most.app", "androidVariant": "release",
         "androidSigningCertSha256": "$cert", "assets": {"mux-android-arm64.apk": "$apkSha"}}
    """.trimIndent()

    private inner class Fakes : AppUpdateHost, AppUpdateNetwork, AppUpdateFiles, AppUpdatePrefs {
        /** The threads that hashed or read the downloaded file. */
        val fileReads = CopyOnWriteArrayList<java.lang.Thread>()
        @Volatile var file = false
        @Volatile var installs = 0
        override val direct = true
        override val debuggable = false
        override val sdkInt = 34
        override fun installed() = InstalledApp("io.most.app", 2030010000, cert)
        override fun now() = 1_000_000_000L
        override suspend fun install(automatic: Boolean): Boolean { installs++; return true }
        override fun mayInstallPackages() = true
        override fun notifyUpdated(version: String, pageUrl: String) {}
        override suspend fun fetchText(url: String) = if (url == AppUpdatePolicy.FEED_URL) feed else """{"body": "Notes for Alice"}"""
        override suspend fun download(url: String) { file = true }
        override fun metered() = false
        override fun exists() = file
        override fun sha256(): String { fileReads += java.lang.Thread.currentThread(); return apkSha }
        override fun inspect(): ApkArchive {
            fileReads += java.lang.Thread.currentThread()
            return ApkArchive("io.most.app", 2030010100, debuggable = false, signers = listOf(cert), lineage = listOf(cert))
        }
        override fun delete() { file = false }
        override var autoCheck = true
        override var lastCheckMs: Long? = null
        override var lastManifest: String? = null
        override var dismissedCode: Long? = null
        override var autoInstall = true
        override var autoInstalling: String? = null
        override var confirmCode: Long? = null
    }

    @Test
    fun checkAndInstallTapsNeverReadTheDownloadOnTheirOwnThread() {
        val executor = Executors.newSingleThreadExecutor()
        try {
            val ui = executor.asCoroutineDispatcher()
            val f = Fakes()
            val updater = AppUpdater(f, f, f, f)
            val uiThread = runBlocking(ui) {
                updater.check()
                updater.check()
                updater.install()
                java.lang.Thread.currentThread()
            }
            assertEquals(AppUpdateState.Status.Installing, updater.state.value.status)
            assertEquals(1, f.installs)
            assertTrue(f.fileReads.size >= 6, "each check and the install tap verified the file")
            assertTrue(f.fileReads.none { it === uiThread }, "the file was read on the tapping thread")
        } finally {
            executor.shutdownNow()
        }
    }
}
