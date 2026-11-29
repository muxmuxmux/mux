package io.most.app

import android.content.Context
import android.content.MutableContextWrapper
import android.os.SystemClock
import android.webkit.CookieManager
import android.webkit.WebView
import io.most.shared.AccountExportGuide
import io.most.shared.PageControl
import io.most.shared.PageSnapshot
import java.net.URI
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.coroutines.resume

internal data class MetaReadyEvidence(
    val control: PageControl,
    val requested: String?,
    val key: String?,
    val operationKey: String,
)

private fun String.readyLine() = replace(Regex("[\\s\\u00a0]+"), " ").trim()

internal fun containsMetaReadyDownloads(page: PageSnapshot): Boolean =
    page.text.lineSequence().any { it.readyLine() == "Available downloads" }

internal fun metaReadyKey(guide: AccountExportGuide, accountName: String, date: String): String =
    linkedInArchiveKey("${guide.network}\n${accountName.readyLine()}\nExport to Device · Once · JSON\n$date")

internal fun metaReadyArchive(guide: AccountExportGuide, accountName: String, page: PageSnapshot): MetaReadyEvidence? {
    if (guide == AccountExportGuide.LinkedIn || accountName.isBlank() || !exportPolicy(guide).acceptsSetup(page.url)) return null
    val lines = page.text.lineSequence().map(String::readyLine).filter(String::isNotEmpty).toList()
    val heading = lines.indices.singleOrNull { lines[it] == "Available downloads" } ?: return null
    val card = "${accountName.readyLine()} (${guide.provider})"
    val after = (heading + 1 until lines.size).firstOrNull { lines[it] in setOf("Requested", "Past activity") } ?: lines.size
    val index = (heading + 1 until after).singleOrNull { lines[it] == card } ?: return null
    val format = "Export to Device · Once · JSON"
    if (lines.getOrNull(index + 1) != "Available information" || lines.getOrNull(index + 2) != format) return null
    val download = page.controls.singleOrNull {
        it.role in setOf("button", "link") && !it.disabled && it.label.readyLine() == "Download"
    } ?: return null
    val following = lines.drop(index + 3).takeWhile { it != "Download" && !it.endsWith(" (${guide.provider})") }.take(4)
    val requested = following.singleOrNull { it.startsWith("Requested on ") }
        ?.removePrefix("Requested on ")?.let(::parseMetaReceiptDate)?.toString()
    val key = requested?.let { metaReadyKey(guide, accountName, it) }
    // Identity for this browser action when Meta does not show an archive ID or date.
    // Durable import identity comes from the verified ZIP contents in that case.
    val operation = key ?: linkedInArchiveKey("${guide.network}\n$card\n$format\nready-control")
    return MetaReadyEvidence(download, requested, key, operation)
}

internal enum class MetaReadyPage { Continue, Password, Checkpoint, ReadyAgain, ChangedAccount, ChangedArchive }

internal fun metaReadyPage(
    original: MetaReadyEvidence, expectedProfile: String, currentProfile: String?,
    candidate: MetaReadyEvidence?, challenge: String, returnedFromChallenge: Boolean = false,
): MetaReadyPage = when {
    currentProfile != null && currentProfile != expectedProfile -> MetaReadyPage.ChangedAccount
    challenge == "password" -> MetaReadyPage.Password
    challenge == "checkpoint" -> MetaReadyPage.Checkpoint
    candidate != null && candidate.operationKey != original.operationKey -> MetaReadyPage.ChangedArchive
    returnedFromChallenge && candidate != null && currentProfile == expectedProfile -> MetaReadyPage.ReadyAgain
    else -> MetaReadyPage.Continue
}

internal data class ArchiveDownloadSignal(val url: String, val userAgent: String)

internal sealed interface MetaReadyResult {
    data object Imported : MetaReadyResult
    data object Password : MetaReadyResult
    data object Checkpoint : MetaReadyResult
    data object ReadyAgain : MetaReadyResult
    data class Failure(val reason: String) : MetaReadyResult
}

internal object MetaReadyPickup {
    data class Pending(
        val owner: String, val guide: AccountExportGuide, val name: String, val profile: String,
        val evidence: MetaReadyEvidence, val web: WebView, val download: Channel<ArchiveDownloadSignal>,
        val destinationRejected: () -> Boolean,
    )

    private val pending = mutableMapOf<String, Pending>()

    fun take(owner: String, guide: AccountExportGuide, context: Context): Pending? {
        val entry = pending[owner]?.takeIf { it.guide == guide } ?: return null
        pending.remove(owner)
        (entry.web.context as? MutableContextWrapper)?.baseContext = context
        return entry
    }

    fun discard(guide: AccountExportGuide, owner: String) {
        val entry = pending[owner]?.takeIf { it.guide == guide } ?: return
        pending.remove(owner)
        entry.download.close()
        entry.web.stopLoading()
        entry.web.destroy()
    }

    suspend fun start(
        web: WebView, accountId: String, guide: AccountExportGuide, profileName: String,
        profile: String, page: PageSnapshot, ready: MetaReadyEvidence, requestedRange: MetaRequestedExport?,
        destinationRejected: () -> Boolean,
    ): MetaReadyResult {
        val download = Channel<ArchiveDownloadSignal>(1)
        val entry = Pending(accountId, guide, profileName, profile, ready, web, download, destinationRejected)
        web.setDownloadListener { url, agent, _, _, _ ->
            if (!url.isNullOrBlank() && !agent.isNullOrBlank()) download.trySend(ArchiveDownloadSignal(url, agent))
        }
        if (ready.key != null) {
            if (archivePreviouslyImported(accountId, ready.key)) {
                download.close()
                return MetaReadyResult.Imported
            }
            val range = requestedRange?.takeIf { it.requestedOn == ready.requested && it.start != null }
            observeProviderArchive(accountId, ready.key, "ready", ready.requested, rangeStart = range?.start, rangeEnd = range?.end)
        }
        val script = ExportBrowser.clickScript(exportPolicy(guide), page, ready.control, allowSubmit = false, exactPage = true)
        if (web.readyEvaluate(script) != "true") {
            download.close()
            return MetaReadyResult.Failure("page")
        }
        android.util.Log.i("MuxProviderExport", "${guide.network} ready download selected")
        val result = await(entry, visible = false)
        if (result == MetaReadyResult.Password || result == MetaReadyResult.Checkpoint) {
            pending.put(accountId, entry)?.let {
                it.download.close()
                it.web.stopLoading()
                it.web.destroy()
            }
        } else download.close()
        return result
    }

    suspend fun importVisible(
        web: WebView, owner: String, guide: AccountExportGuide, name: String, profile: String,
        page: PageSnapshot, ready: MetaReadyEvidence, onStatus: (String) -> Unit,
        confirmContinuation: suspend () -> Boolean,
    ) {
        val signal = Channel<ArchiveDownloadSignal>(1)
        val entry = Pending(owner, guide, name, profile, ready, web, signal, { false })
        web.setDownloadListener { url, agent, _, _, _ ->
            if (!url.isNullOrBlank() && !agent.isNullOrBlank()) signal.trySend(ArchiveDownloadSignal(url, agent))
        }
        try {
            ready.key?.let { key ->
                if (archivePreviouslyImported(owner, key)) return
                observeProviderArchive(owner, key, "ready", ready.requested)
            }
            onStatus("Waiting for ${guide.provider} to start the archive download…")
            val option = ExportBrowser.clickScript(exportPolicy(guide), page, ready.control, allowSubmit = false, exactPage = true)
            if (currentMetaSession(guide)?.profile != profile || web.readyEvaluate(option) != "true") {
                throw ReadyArchiveFailure("page")
            }
            var result = await(entry, visible = true, onStatus = onStatus)
            if (result == MetaReadyResult.ReadyAgain && confirmContinuation()) {
                result = continueReady(entry) ?: await(entry, visible = true, onStatus = onStatus)
            }
            when (result) {
                MetaReadyResult.Imported -> Unit
                is MetaReadyResult.Failure -> throw ReadyArchiveFailure(result.reason)
                else -> throw ReadyArchiveFailure("confirmation")
            }
        } finally {
            web.setDownloadListener(null)
            signal.close()
        }
    }

    suspend fun await(entry: Pending, visible: Boolean, onStatus: (String) -> Unit = {}): MetaReadyResult {
        var passedChallenge = false
        val handoffDeadline = SystemClock.elapsedRealtime() + 20_000L
        return try {
            withTimeoutOrNull(if (visible) 300_000L else 12_000L) {
                while (true) {
                    val location = entry.web.url.orEmpty()
                    if (entry.destinationRejected() || !exportPolicy(entry.guide).allows(location)) {
                        return@withTimeoutOrNull MetaReadyResult.Failure("link_origin")
                    }
                    val session = currentMetaSession(entry.guide)
                    if (session != null && session.profile != entry.profile) {
                        return@withTimeoutOrNull MetaReadyResult.Failure("sign_in")
                    }
                    val link = entry.download.tryReceive().getOrNull()
                    if (link != null) {
                        android.util.Log.i("MuxProviderExport", "${entry.guide.network} browser reported download")
                        if (session == null) return@withTimeoutOrNull MetaReadyResult.Failure("sign_in")
                        onStatus("Importing the ready archive…")
                        return@withTimeoutOrNull import(entry, link)
                    }
                    val challenge = metaReadyChallenge(entry.web, entry.guide)
                    when (metaReadyPage(entry.evidence, entry.profile, session?.profile, null, challenge)) {
                        MetaReadyPage.Password -> {
                            if (!visible) return@withTimeoutOrNull MetaReadyResult.Password
                            passedChallenge = true
                            onStatus("Re-enter your password directly on the provider page.")
                        }
                        MetaReadyPage.Checkpoint -> {
                            if (!visible) return@withTimeoutOrNull MetaReadyResult.Checkpoint
                            passedChallenge = true
                            onStatus("Complete the provider’s security check to continue.")
                        }
                        else -> if (visible && passedChallenge && session?.profile == entry.profile) {
                            val page = decodeAccountExportPage(entry.web.readyEvaluate(ExportBrowser.snapshotScript(exportPolicy(entry.guide))))
                            val ready = page?.let { metaReadyArchive(entry.guide, entry.name, it) }
                            when (metaReadyPage(entry.evidence, entry.profile, session.profile, ready, challenge,
                                returnedFromChallenge = true)) {
                                MetaReadyPage.ChangedArchive -> return@withTimeoutOrNull MetaReadyResult.Failure("page")
                                MetaReadyPage.ReadyAgain -> return@withTimeoutOrNull MetaReadyResult.ReadyAgain
                                else -> Unit
                            }
                        }
                    }
                    if (visible && !passedChallenge && SystemClock.elapsedRealtime() >= handoffDeadline) {
                        return@withTimeoutOrNull MetaReadyResult.Failure("link_timeout")
                    }
                    delay(400)
                }
                @Suppress("UNREACHABLE_CODE")
                MetaReadyResult.Failure("link_timeout")
            } ?: MetaReadyResult.Failure(if (visible && passedChallenge) "confirmation" else "link_timeout")
        } catch (failure: Exception) {
            if (failure is CancellationException) throw failure
            MetaReadyResult.Failure("download")
        }
    }

    suspend fun continueReady(entry: Pending): MetaReadyResult? {
        val session = currentMetaSession(entry.guide)
        if (session?.profile != entry.profile) return MetaReadyResult.Failure("sign_in")
        val policy = exportPolicy(entry.guide)
        val page = decodeAccountExportPage(entry.web.readyEvaluate(ExportBrowser.snapshotScript(policy)))
            ?: return MetaReadyResult.Failure("page")
        val ready = metaReadyArchive(entry.guide, entry.name, page)?.takeIf { it.operationKey == entry.evidence.operationKey }
            ?: return MetaReadyResult.Failure("page")
        // This continuation needs a new user click. Returning to the ready
        // list by itself could also be the provider's cancellation path.
        val script = ExportBrowser.clickScript(policy, page, ready.control, allowSubmit = false, exactPage = true)
        return if (entry.web.readyEvaluate(script) == "true") null else MetaReadyResult.Failure("page")
    }

    private suspend fun import(entry: Pending, signal: ArchiveDownloadSignal): MetaReadyResult {
        val url = runCatching { URI(signal.url) }.getOrNull() ?: return MetaReadyResult.Failure("link_origin")
        if (!exportPolicy(entry.guide).allows(url.toString()) || url.rawFragment != null ||
            exportPolicy(entry.guide).acceptsSetup(url.toString())) return MetaReadyResult.Failure("link_origin")
        val cookies = CookieManager.getInstance().getCookie(url.toString()).orEmpty()
        if (metaSession(entry.guide, cookies)?.profile != entry.profile) return MetaReadyResult.Failure("sign_in")
        setProviderExportPhase(entry.owner, "reading", detail = "reading", key = entry.evidence.operationKey)
        // A ready card can omit the date range. An additive import preserves
        // earlier relationships until a full snapshot is explicitly verified.
        val failure = importReadyArchive(entry.owner, entry.evidence.key.orEmpty(), url, cookies, signal.userAgent, incremental = true)
        if (failure == "unavailable") {
            entry.evidence.key?.let { observeProviderArchive(entry.owner, it, "unavailable", entry.evidence.requested) }
        }
        return if (failure.isEmpty()) MetaReadyResult.Imported else MetaReadyResult.Failure(failure)
    }
}

private suspend fun metaReadyChallenge(web: WebView, guide: AccountExportGuide): String {
    if (!exportPolicy(guide).allows(web.url.orEmpty())) return ""
    // Inspect only the type and visibility of password inputs. Never read a
    // value, copy a field, or submit the provider's authentication form.
    val raw = web.readyEvaluate("""(function(){
      var path=location.pathname, t=(document.body?.innerText||'').toLowerCase();
      var password=Array.from(document.querySelectorAll('input[type=password]')).some(function(e){
        var r=e.getBoundingClientRect();return r.width>0&&r.height>0&&!e.disabled;
      });
      if(password&&(t.includes('password')||/reauth|checkpoint|login/.test(path)))return 'password';
      if(/checkpoint|challenge/.test(path)||t.includes('security check'))return 'checkpoint';
      return '';
    })()""")
    return raw.trim('"')
}

private suspend fun WebView.readyEvaluate(script: String): String = suspendCancellableCoroutine { continuation ->
    evaluateJavascript(script) { result -> if (continuation.isActive) continuation.resume(result.orEmpty()) }
}
