package io.most.shared

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** apps.md "Direct Android updates" and android-release.md "Update feed", with fictional digests. */
class AppUpdateTest {
    private val certA = "a".repeat(64)
    private val certB = "b".repeat(64)
    private val certOld = "0".repeat(64)
    private val apkSha = "1234abcd".repeat(8)
    private val otherSha = "9".repeat(64)

    /** The shape of the public release-manifest.json, with made-up values and an extra unknown field. */
    private val fixture = """
        {
          "androidPackage": "io.most.app",
          "androidSigningCertSha256": "$certA",
          "androidVariant": "release",
          "androidVersionCode": 2030010100,
          "assets": {
            "mux-android-arm64.apk": "$apkSha",
            "mux-source.zip": "${"c".repeat(64)}"
          },
          "futureField": {"anything": [1, 2]},
          "version": "9.8.7"
        }
    """.trimIndent()

    private val installed = InstalledApp("io.most.app", 2030010000, certA)
    private fun manifest() = assertNotNull(AppUpdatePolicy.parse(fixture))
    private fun offer() = (AppUpdatePolicy.evaluate(manifest(), installed) as FeedVerdict.Available).offer
    private fun apk(
        pkg: String = "io.most.app", code: Long = 2030010100, debuggable: Boolean = false,
        signers: List<String> = listOf(certA), lineage: List<String> = listOf(certA),
    ) = ApkArchive(pkg, code, debuggable, signers, lineage)

    @Test fun parsesTheFixture() {
        val m = manifest()
        assertEquals("9.8.7", m.version)
        assertEquals(2030010100, m.androidVersionCode)
        assertEquals("io.most.app", m.androidPackage)
        assertEquals("release", m.androidVariant)
        assertEquals(certA, m.androidSigningCertSha256)
        assertEquals(apkSha, m.assets[AppUpdatePolicy.APK_ASSET])
        assertNull(AppUpdatePolicy.parse("""{"version": "1.0.0"}"""))
        assertNull(AppUpdatePolicy.parse("not json"))
    }

    @Test fun offerPointsAtTheManifestsTag() {
        val o = offer()
        assertEquals("https://github.com/muxmuxmux/mux/releases/download/v9.8.7/mux-android-arm64.apk", o.apkUrl)
        assertEquals("https://api.github.com/repos/muxmuxmux/mux/releases/tags/v9.8.7", o.notesUrl)
        assertEquals(apkSha, o.apkSha256)
        assertEquals("Fixed a thing", AppUpdatePolicy.parseNotes("""{"tag_name": "v9.8.7", "body": " Fixed a thing\n"}"""))
        assertNull(AppUpdatePolicy.parseNotes("""{"body": ""}"""))
    }

    @Test fun olderOrEqualVersionCodeIsNoUpdate() {
        val m = manifest()
        assertEquals(FeedVerdict.UpToDate, AppUpdatePolicy.evaluate(m, installed.copy(versionCode = m.androidVersionCode)))
        assertEquals(FeedVerdict.UpToDate, AppUpdatePolicy.evaluate(m, installed.copy(versionCode = m.androidVersionCode + 5)))
        assertTrue(AppUpdatePolicy.evaluate(m, installed.copy(versionCode = m.androidVersionCode - 1)) is FeedVerdict.Available)
    }

    @Test fun manifestForAnotherPackageVariantOrCertIsRejected() {
        val m = manifest()
        assertTrue(AppUpdatePolicy.evaluate(m.copy(androidPackage = "app.getmux"), installed) is FeedVerdict.Rejected)
        assertTrue(AppUpdatePolicy.evaluate(m.copy(androidVariant = "debug"), installed) is FeedVerdict.Rejected)
        assertTrue(AppUpdatePolicy.evaluate(m.copy(androidSigningCertSha256 = certB), installed) is FeedVerdict.Rejected)
        assertTrue(AppUpdatePolicy.evaluate(m, installed.copy(signingCertSha256 = null)) is FeedVerdict.Rejected)
        assertTrue(AppUpdatePolicy.evaluate(m.copy(assets = emptyMap()), installed) is FeedVerdict.Rejected)
        // An upper-case or colon-separated certificate is the same certificate.
        val colons = certA.uppercase().chunked(2).joinToString(":")
        assertTrue(AppUpdatePolicy.evaluate(m.copy(androidSigningCertSha256 = colons), installed) is FeedVerdict.Available)
    }

    @Test fun verifiedApkPasses() {
        assertNull(AppUpdatePolicy.verifyApk(manifest(), offer(), installed, apkSha, apk()))
    }

    @Test fun digestMismatchIsRejected() {
        assertNotNull(AppUpdatePolicy.verifyApk(manifest(), offer(), installed, otherSha, apk()))
    }

    @Test fun certMismatchIsRejected() {
        val m = manifest(); val o = offer()
        assertNotNull(AppUpdatePolicy.verifyApk(m, o, installed, apkSha, apk(signers = listOf(certB), lineage = listOf(certB))))
        assertNotNull(AppUpdatePolicy.verifyApk(m, o, installed, apkSha, apk(signers = listOf(certA, certB), lineage = emptyList())))
        assertNotNull(AppUpdatePolicy.verifyApk(m, o, installed, apkSha, null))
    }

    @Test fun rotatedKeyWithTheInstalledCertInItsLineagePasses() {
        // The release rotated from the installed key: the manifest names the new key, and the APK's
        // lineage proves the installed one.
        val m = manifest().copy(androidSigningCertSha256 = certB)
        val rotated = InstalledApp("io.most.app", 2030010000, certB)
        val o = (AppUpdatePolicy.evaluate(m, rotated) as FeedVerdict.Available).offer
        assertNull(AppUpdatePolicy.verifyApk(m, o, rotated, apkSha, apk(signers = listOf(certB), lineage = listOf(certOld, certB))))
        // An install still on the old key whose APK lineage lacks it is refused.
        val stale = InstalledApp("io.most.app", 2030010000, certOld)
        assertNotNull(AppUpdatePolicy.verifyApk(m, o, stale, apkSha, apk(signers = listOf(certB), lineage = listOf(certB))))
    }

    @Test fun packageVersionAndDebuggableApksAreRejected() {
        val m = manifest(); val o = offer()
        assertNotNull(AppUpdatePolicy.verifyApk(m, o, installed, apkSha, apk(pkg = "com.example.other")))
        assertNotNull(AppUpdatePolicy.verifyApk(m, o, installed, apkSha, apk(code = 2030010099)))
        assertNotNull(AppUpdatePolicy.verifyApk(m, o, installed, apkSha, apk(debuggable = true)))
    }

    @Test fun debuggableOrNonDirectIsDisabled() {
        assertTrue(AppUpdatePolicy.enabled(direct = true, debuggable = false))
        assertFalse(AppUpdatePolicy.enabled(direct = true, debuggable = true))
        assertFalse(AppUpdatePolicy.enabled(direct = false, debuggable = false))
        assertFalse(AppUpdatePolicy.enabled(direct = false, debuggable = true))
    }

    @Test fun sixHourThrottle() {
        val h = 60 * 60_000L
        val t0 = 1_000_000_000L
        assertTrue(AppUpdatePolicy.autoCheckDue(t0, null, autoCheck = true))
        assertFalse(AppUpdatePolicy.autoCheckDue(t0 + 5 * h, t0, autoCheck = true))
        assertFalse(AppUpdatePolicy.autoCheckDue(t0 + 6 * h - 1, t0, autoCheck = true))
        assertTrue(AppUpdatePolicy.autoCheckDue(t0 + 6 * h, t0, autoCheck = true))
        assertTrue(AppUpdatePolicy.autoCheckDue(t0 - h, t0, autoCheck = true), "a clock set back checks again")
        assertFalse(AppUpdatePolicy.autoCheckDue(t0 + 7 * h, t0, autoCheck = false))
    }

    @Test fun meteredNetworkDoesNotAutoDownload() {
        assertFalse(AppUpdatePolicy.autoDownload(metered = true))
        assertTrue(AppUpdatePolicy.autoDownload(metered = false))
    }

    // The updater end to end over fakes.

    private class Fakes(
        override var direct: Boolean = true,
        override var debuggable: Boolean = false,
        var installedApp: InstalledApp,
        var feed: String,
        var metered: Boolean = false,
        var downloaded: Pair<String, ApkArchive>?,
    ) : AppUpdateHost, AppUpdateNetwork, AppUpdateFiles, AppUpdatePrefs {
        var clock = 1_000_000_000L
        var file: Pair<String, ApkArchive>? = null
        val fetched = mutableListOf<String>()
        var downloads = 0
        var installs = 0
        override fun installed() = installedApp
        override fun now() = clock
        override suspend fun install(): Boolean { installs++; return true }
        override suspend fun fetchText(url: String): String {
            fetched += url
            return if (url == AppUpdatePolicy.FEED_URL) feed else """{"body": "Notes for Alice"}"""
        }
        override suspend fun download(url: String) { downloads++; file = downloaded }
        override fun metered() = metered
        override fun exists() = file != null
        override fun sha256() = file!!.first
        override fun inspect() = file!!.second
        override fun delete() { file = null }
        override var autoCheck = true
        override var lastCheckMs: Long? = null
        override var lastManifest: String? = null
        override var dismissedCode: Long? = null
    }

    private fun fakes() = Fakes(installedApp = installed, feed = fixture, downloaded = apkSha to apk())
    private fun updater(f: Fakes) = AppUpdater(f, f, f, f)

    @Test fun unmeteredCheckDownloadsVerifiesAndWaitsForTheTap() = runTest {
        val f = fakes()
        val u = updater(f)
        u.periodic()
        assertEquals(AppUpdateState.Status.Ready, u.state.value.status)
        assertEquals("Notes for Alice", u.state.value.notes)
        assertTrue(u.state.value.showCard)
        assertEquals(0, f.installs, "never installs without the user's tap")
        u.install()
        assertEquals(1, f.installs)
        u.onInstallResult(success = false, message = "cancelled")
        assertFalse(f.exists(), "the file is deleted after a failed install")
    }

    @Test fun meteredCheckAsksBeforeDownloading() = runTest {
        val f = fakes().apply { metered = true }
        val u = updater(f)
        u.periodic()
        assertEquals(AppUpdateState.Status.Available, u.state.value.status)
        assertTrue(u.state.value.metered)
        assertEquals(0, f.downloads)
        u.download()
        assertEquals(1, f.downloads)
        assertEquals(AppUpdateState.Status.Ready, u.state.value.status)
    }

    @Test fun badDownloadIsDeletedAndNeverInstallable() = runTest {
        val f = fakes().apply { downloaded = otherSha to apk() }
        val u = updater(f)
        u.check()
        assertEquals(AppUpdateState.Status.Failed, u.state.value.status)
        assertFalse(f.exists())
        u.install()
        assertEquals(0, f.installs)

        val g = fakes().apply { downloaded = apkSha to apk(signers = listOf(certB), lineage = listOf(certB)) }
        val v = updater(g)
        v.check()
        assertEquals(AppUpdateState.Status.Failed, v.state.value.status)
        assertFalse(g.exists())
    }

    @Test fun throttledPeriodicSkipsAndManualCheckAlwaysRuns() = runTest {
        val f = fakes().apply { installedApp = installed.copy(versionCode = 2030010100) }
        val u = updater(f)
        u.periodic()
        assertEquals(AppUpdateState.Status.UpToDate, u.state.value.status)
        assertEquals(1, f.fetched.size)
        f.clock += 60 * 60_000L
        u.periodic()
        assertEquals(1, f.fetched.size)
        u.check()
        assertEquals(2, f.fetched.size)
        f.autoCheck = false
        f.clock += 7 * 60 * 60_000L
        u.periodic()
        assertEquals(2, f.fetched.size)
    }

    @Test fun disabledUpdaterNeverTouchesTheNetwork() = runTest {
        for (f in listOf(fakes().apply { debuggable = true }, fakes().apply { direct = false })) {
            val u = updater(f)
            u.restore(); u.periodic(); u.check(); u.download(); u.install()
            assertTrue(f.fetched.isEmpty())
            assertEquals(0, f.downloads)
            assertEquals(0, f.installs)
            assertFalse(u.state.value.enabled)
            assertFalse(u.state.value.showCard)
        }
    }

    @Test fun restartRestoresAKnownUpdateAndDropsAStaleFile() = runTest {
        val f = fakes()
        updater(f).check()
        assertTrue(f.exists())
        val again = updater(f)
        again.restore()
        assertEquals(AppUpdateState.Status.Ready, again.state.value.status)
        // The update was installed: the next start finds the code current and deletes the file.
        f.installedApp = installed.copy(versionCode = 2030010100)
        updater(f).restore()
        assertFalse(f.exists())
    }

    @Test fun notNowHidesTheCardForThatVersion() = runTest {
        val f = fakes().apply { metered = true }
        val u = updater(f)
        u.check()
        assertTrue(u.state.value.showCard)
        u.dismiss()
        assertFalse(u.state.value.showCard)
        updater(f).also { it.check() }.let { assertFalse(it.state.value.showCard) }
    }
}
