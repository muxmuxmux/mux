package io.most.shared

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive

/**
 * The public release's `release-manifest.json` (android-release.md "Update feed"). Unknown fields are
 * ignored; a missing stable field fails parsing.
 */
@Serializable
data class ReleaseManifest(
    val version: String,
    val androidVersionCode: Long,
    val androidPackage: String,
    val androidVariant: String,
    val androidSigningCertSha256: String,
    val assets: Map<String, String> = emptyMap(),
)

/** The installed app as the updater sees it; [signingCertSha256] is null with several signers. */
data class InstalledApp(val packageName: String, val versionCode: Long, val signingCertSha256: String?)

/**
 * A downloaded APK as `PackageManager.getPackageArchiveInfo` reads it: [signers] are its current
 * signing certificates' SHA-256s, [lineage] its signing certificate history (oldest first, current
 * last; empty with several signers).
 */
data class ApkArchive(
    val packageName: String,
    val versionCode: Long,
    val debuggable: Boolean,
    val signers: List<String>,
    val lineage: List<String>,
)

/** An update the feed offers to this installation. */
data class UpdateOffer(val version: String, val versionCode: Long, val apkSha256: String, val apkUrl: String, val notesUrl: String, val pageUrl: String)

/** What the manifest means for this installation. */
sealed interface FeedVerdict {
    data object UpToDate : FeedVerdict
    data class Rejected(val reason: String) : FeedVerdict
    data class Available(val offer: UpdateOffer) : FeedVerdict
}

/** The checks of apps.md "Direct Android updates", free of Android so they are tested directly. */
object AppUpdatePolicy {
    const val REPO = "muxmuxmux/mux"
    const val FEED_URL = "https://github.com/$REPO/releases/latest/download/release-manifest.json"
    const val APK_ASSET = "mux-android-arm64.apk"
    const val CHECK_INTERVAL_MS = 6 * 60 * 60_000L

    private val json = Json { ignoreUnknownKeys = true; isLenient = false }
    private val hex64 = Regex("[0-9a-f]{64}")
    private val semver = Regex("[0-9]+\\.[0-9]+\\.[0-9]+")

    /** The manifest, or null when the text is not one. */
    fun parse(text: String): ReleaseManifest? = runCatching { json.decodeFromString<ReleaseManifest>(text) }.getOrNull()

    /** The GitHub release's body (its notes) from the releases API, or null. */
    fun parseNotes(text: String): String? = runCatching {
        json.parseToJsonElement(text).jsonObject["body"]?.jsonPrimitive?.content
    }.getOrNull()?.trim()?.takeIf { it.isNotEmpty() }

    /** Only the direct edition's non-debuggable builds update themselves. */
    fun enabled(direct: Boolean, debuggable: Boolean): Boolean = direct && !debuggable

    /** An automatic check runs when switched on and at most every [CHECK_INTERVAL_MS]. */
    fun autoCheckDue(nowMs: Long, lastCheckMs: Long?, autoCheck: Boolean): Boolean =
        autoCheck && (lastCheckMs == null || nowMs < lastCheckMs || nowMs - lastCheckMs >= CHECK_INTERVAL_MS)

    /** A found update downloads by itself only off metered networks; on mobile data the user decides. */
    fun autoDownload(metered: Boolean): Boolean = !metered

    private fun norm(hex: String) = hex.trim().lowercase().replace(":", "")

    fun evaluate(m: ReleaseManifest, installed: InstalledApp): FeedVerdict {
        if (m.androidPackage != installed.packageName) return FeedVerdict.Rejected("The release is for another app (${m.androidPackage})")
        if (m.androidVariant != "release") return FeedVerdict.Rejected("The release is not a release build")
        if (!m.version.matches(semver)) return FeedVerdict.Rejected("The release has an unreadable version")
        val cert = norm(m.androidSigningCertSha256)
        val mine = installed.signingCertSha256?.let(::norm)
        if (!cert.matches(hex64) || mine == null || cert != mine) {
            return FeedVerdict.Rejected("The release is signed with a different key than this app")
        }
        if (m.androidVersionCode <= installed.versionCode) return FeedVerdict.UpToDate
        val sha = m.assets[APK_ASSET]?.let(::norm)
        if (sha == null || !sha.matches(hex64)) return FeedVerdict.Rejected("The release lists no checksum for the Android app")
        val tag = "v${m.version}"
        return FeedVerdict.Available(UpdateOffer(
            version = m.version,
            versionCode = m.androidVersionCode,
            apkSha256 = sha,
            apkUrl = "https://github.com/$REPO/releases/download/$tag/$APK_ASSET",
            notesUrl = "https://api.github.com/repos/$REPO/releases/tags/$tag",
            pageUrl = "https://github.com/$REPO/releases/tag/$tag",
        ))
    }

    /**
     * Whether the downloaded file may be offered for install: null when it may, else the reason.
     * The installed app's current certificate must be the APK's signer or in its lineage, so Android
     * accepts it as an update, and the APK must be signed by the manifest's certificate.
     */
    fun verifyApk(
        m: ReleaseManifest,
        offer: UpdateOffer,
        installed: InstalledApp,
        fileSha256: String,
        apk: ApkArchive?,
    ): String? {
        if (norm(fileSha256) != offer.apkSha256) return "The download did not match the release"
        if (apk == null) return "The download is not a readable Android app"
        if (apk.packageName != installed.packageName) return "The download is for another app"
        if (apk.versionCode != offer.versionCode) return "The download is not the version the release lists"
        if (apk.debuggable) return "The download is a development build"
        val signers = apk.signers.map(::norm)
        if (signers.size != 1) return "The download is not signed with this app's key"
        val mine = installed.signingCertSha256?.let(::norm) ?: return "The download is not signed with this app's key"
        if (signers[0] != norm(m.androidSigningCertSha256)) return "The download is not signed with the release's key"
        if (signers[0] != mine && mine !in apk.lineage.map(::norm)) return "The download is not signed with this app's key"
        return null
    }
}

/** Where the updater is: a card and Settings → About read this. */
data class AppUpdateState(
    /** False on a debuggable build: About says updates are off. */
    val enabled: Boolean = false,
    val autoCheck: Boolean = true,
    val lastCheckMs: Long? = null,
    val status: Status = Status.Idle,
    val offer: UpdateOffer? = null,
    val notes: String? = null,
    val metered: Boolean = false,
    val error: String? = null,
    val dismissed: Boolean = false,
) {
    enum class Status { Idle, Checking, UpToDate, Available, Downloading, Ready, Installing, Failed }

    /** The hub and About show the card while an update is known and not dismissed. */
    val showCard: Boolean get() = enabled && offer != null && !dismissed &&
        status in setOf(Status.Available, Status.Downloading, Status.Ready, Status.Installing, Status.Failed)
}

/** The local settings the updater keeps (a direct build's preferences). */
interface AppUpdatePrefs {
    var autoCheck: Boolean
    var lastCheckMs: Long?
    /** The last manifest read, so a known update survives a restart. */
    var lastManifest: String?
    /** The version code whose card the user dismissed. */
    var dismissedCode: Long?
}

/** The network: the feed and the download. */
interface AppUpdateNetwork {
    suspend fun fetchText(url: String): String
    /** Downloads [url] to the updater's file, replacing it. */
    suspend fun download(url: String)
    fun metered(): Boolean
}

/** The downloaded APK in the app's cache, and what Android reads from it. */
interface AppUpdateFiles {
    fun exists(): Boolean
    fun sha256(): String
    fun inspect(): ApkArchive?
    fun delete()
}

/** The installed app and its installer. */
interface AppUpdateHost {
    val direct: Boolean
    val debuggable: Boolean
    fun installed(): InstalledApp
    fun now(): Long
    /** Hands the verified file to Android's installer, which asks the user; false when it could not start. */
    suspend fun install(): Boolean
}

/**
 * The updater (apps.md "Direct Android updates"). It checks, downloads, verifies and hands over to the
 * installer; every Android call is behind [host], [network], [files] and [prefs].
 */
class AppUpdater(
    private val host: AppUpdateHost,
    private val network: AppUpdateNetwork,
    private val files: AppUpdateFiles,
    private val prefs: AppUpdatePrefs,
) {
    private val enabled = AppUpdatePolicy.enabled(host.direct, host.debuggable)
    private val _state = MutableStateFlow(AppUpdateState(enabled = enabled, autoCheck = prefs.autoCheck, lastCheckMs = prefs.lastCheckMs))
    val state: StateFlow<AppUpdateState> = _state.asStateFlow()
    private val mutex = Mutex()
    private var manifest: ReleaseManifest? = null

    /** Restores a known update after a restart, and drops a file the installed version made stale. */
    suspend fun restore() {
        if (!enabled) { files.delete(); return }
        mutex.withLock {
            val m = prefs.lastManifest?.let(AppUpdatePolicy::parse)
            if (m == null) { files.delete(); return }
            apply(m, notes = null, autoDownload = false)
        }
    }

    /** The periodic tick: checks when automatic checks are on and due. */
    suspend fun periodic() {
        if (!enabled || !AppUpdatePolicy.autoCheckDue(host.now(), prefs.lastCheckMs, prefs.autoCheck)) return
        check()
    }

    /** Check for updates now (the About row's tap, or a due periodic check). */
    suspend fun check() {
        if (!enabled) return
        mutex.withLock {
            _state.update { it.copy(status = AppUpdateState.Status.Checking, error = null) }
            val m = try {
                AppUpdatePolicy.parse(network.fetchText(AppUpdatePolicy.FEED_URL))
            } catch (e: Exception) {
                e.rethrowCancellation()
                fail("Could not reach the release feed")
                return
            }
            val now = host.now()
            prefs.lastCheckMs = now
            _state.update { it.copy(lastCheckMs = now) }
            if (m == null) { fail("The release feed could not be read"); return }
            prefs.lastManifest = AppUpdateJson.encode(m)
            val notes = (AppUpdatePolicy.evaluate(m, host.installed()) as? FeedVerdict.Available)?.let { a ->
                try { AppUpdatePolicy.parseNotes(network.fetchText(a.offer.notesUrl)) } catch (e: Exception) { e.rethrowCancellation(); null }
            }
            apply(m, notes, autoDownload = true)
        }
    }

    /** The card's Download tap, on any network. */
    suspend fun download() {
        if (!enabled) return
        mutex.withLock {
            val m = manifest ?: return
            val offer = (AppUpdatePolicy.evaluate(m, host.installed()) as? FeedVerdict.Available)?.offer ?: return
            fetchAndVerify(m, offer)
        }
    }

    /** The card's Install tap: re-verifies the file, then hands it to Android's installer. */
    suspend fun install() {
        if (!enabled) return
        mutex.withLock {
            val m = manifest ?: return
            val offer = (AppUpdatePolicy.evaluate(m, host.installed()) as? FeedVerdict.Available)?.offer ?: return
            if (!files.exists() || !verify(m, offer)) return
            _state.update { it.copy(status = AppUpdateState.Status.Installing, error = null) }
            val started = try { host.install() } catch (e: Exception) { e.rethrowCancellation(); false }
            if (!started) {
                _state.update { it.copy(status = AppUpdateState.Status.Ready) }
            }
        }
    }

    /** Android's installer finished: success replaces the app; anything else deletes the file. */
    fun onInstallResult(success: Boolean, message: String?) {
        files.delete()
        if (success) return
        _state.update {
            it.copy(status = AppUpdateState.Status.Failed,
                error = message?.takeIf { m -> m.isNotBlank() }?.let { m -> "The update was not installed: $m" }
                    ?: "The update was not installed")
        }
    }

    /** The installer is waiting for the user to allow mux to install apps. */
    fun needsInstallPermission() {
        _state.update { it.copy(status = AppUpdateState.Status.Ready, error = "Allow mux to install apps, then tap Install again") }
    }

    fun dismiss() {
        val code = _state.value.offer?.versionCode ?: return
        prefs.dismissedCode = code
        _state.update { it.copy(dismissed = true) }
    }

    fun setAutoCheck(on: Boolean) {
        prefs.autoCheck = on
        _state.update { it.copy(autoCheck = on) }
    }

    private suspend fun apply(m: ReleaseManifest, notes: String?, autoDownload: Boolean) {
        manifest = m
        val metered = network.metered()
        when (val v = AppUpdatePolicy.evaluate(m, host.installed())) {
            FeedVerdict.UpToDate -> {
                files.delete()
                _state.update { it.copy(status = AppUpdateState.Status.UpToDate, offer = null, notes = null, error = null, metered = metered) }
            }
            is FeedVerdict.Rejected -> {
                files.delete()
                _state.update { it.copy(status = AppUpdateState.Status.Failed, offer = null, notes = null, error = v.reason, metered = metered) }
            }
            is FeedVerdict.Available -> {
                val offer = v.offer
                _state.update {
                    it.copy(offer = offer, notes = notes ?: it.notes.takeIf { _ -> it.offer?.versionCode == offer.versionCode },
                        metered = metered, error = null, dismissed = prefs.dismissedCode == offer.versionCode,
                        status = AppUpdateState.Status.Available)
                }
                when {
                    files.exists() -> verify(m, offer)
                    autoDownload && AppUpdatePolicy.autoDownload(metered) -> fetchAndVerify(m, offer)
                }
            }
        }
    }

    private suspend fun fetchAndVerify(m: ReleaseManifest, offer: UpdateOffer) {
        _state.update { it.copy(status = AppUpdateState.Status.Downloading, error = null) }
        try {
            network.download(offer.apkUrl)
        } catch (e: Exception) {
            e.rethrowCancellation()
            files.delete()
            fail("The download did not finish")
            return
        }
        verify(m, offer)
    }

    /** Ready when the file passes every check; otherwise deleted, with the reason shown. */
    private fun verify(m: ReleaseManifest, offer: UpdateOffer): Boolean {
        val problem = try {
            AppUpdatePolicy.verifyApk(m, offer, host.installed(), files.sha256(), files.inspect())
        } catch (e: Exception) {
            e.rethrowCancellation()
            "The download could not be checked"
        }
        if (problem != null) {
            files.delete()
            fail("$problem; it was deleted")
            return false
        }
        _state.update { it.copy(status = AppUpdateState.Status.Ready, error = null) }
        return true
    }

    private fun fail(reason: String) {
        _state.update { it.copy(status = AppUpdateState.Status.Failed, error = reason) }
    }
}

internal object AppUpdateJson {
    private val json = Json { encodeDefaults = true }
    fun encode(m: ReleaseManifest): String = json.encodeToString(ReleaseManifest.serializer(), m)
}

/** The running updater, set by the direct Android edition only; null elsewhere, which shows nothing. */
object AppUpdates {
    val updater = MutableStateFlow<AppUpdater?>(null)
}
