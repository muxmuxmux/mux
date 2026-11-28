package io.most.app

import android.annotation.SuppressLint
import android.content.Context
import android.webkit.CookieManager
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import io.most.shared.AccountExportGuide
import io.most.shared.MostJson
import io.most.shared.PageSnapshot
import java.net.URI
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.coroutines.resume

private val linkedin = AccountExportGuide.LinkedIn
private val policy = exportPolicy(linkedin)
private val requestClaims = Mutex()
private const val PROBE_TIMEOUT_MS = 20_000L
private const val PROBE_INTERVAL_MS = 400L

private fun linkedInSession(cookies: String?): String? = cookies?.split(';')
    ?.map(String::trim)?.singleOrNull { it.startsWith("li_at=") && it.length > "li_at=".length }
    ?.let { linkedInArchiveKey("linkedin-browser-session\n" + it) }

private fun currentLinkedInSession(): String? =
    linkedInSession(CookieManager.getInstance().getCookie(linkedin.url))

private fun isLinkedInSignIn(url: String): Boolean =
    policy.allows(url) && URI(url).path.orEmpty().let { path ->
        path in setOf("/login", "/uas/login", "/authwall") || path.startsWith("/checkpoint/")
    }

internal fun hasLinkedInBrowserSession(): Boolean = currentLinkedInSession() != null

internal fun linkedInDesktopUserAgent(userAgent: String): String =
    userAgent.replaceFirst(Regex("\\([^)]*\\)"), "(X11; Linux x86_64)")
        .replace(" Mobile ", " ").replace(" Version/4.0", "")

internal suspend fun acceptLinkedInExport(context: Context, accountId: String) =
    LinkedInDeferredExports.accept(context, accountId)

/** Record a request attempt before clicking. An ambiguous result cannot repeat after reopening. */
internal suspend fun claimLinkedInArchiveRequest(context: Context, accountId: String, requestKey: String): Boolean {
    if (accountId.isBlank() || requestKey.isBlank()) return false
    if (!withContext(Dispatchers.Main.immediate) { hasLinkedInBrowserSession() }) return false
    return requestClaims.withLock {
        withContext(Dispatchers.IO) {
            val storage = context.getSharedPreferences("linkedin_export_requests", Context.MODE_PRIVATE)
            val key = linkedInArchiveKey(accountId + "\n" + requestKey)
            if (storage.contains(key)) false else storage.edit().putBoolean(key, true).commit()
        }
    }
}

internal object LinkedInDeferredExports {
    private val lock = Mutex()

    @Serializable
    private data class WaitingExport(val accountId: String, val network: String)

    private fun bindings(context: Context) =
        context.getSharedPreferences("linkedin_export_sessions", Context.MODE_PRIVATE)

    suspend fun accept(context: Context, accountId: String) = lock.withLock {
        check(accountId.isNotBlank())
        val session = withContext(Dispatchers.Main.immediate) { currentLinkedInSession() }
            ?: error("LinkedIn needs you to sign in")
        val storage = bindings(context)
        val key = linkedInArchiveKey(accountId)
        val previous = storage.getString(key, null)
        // One cookie session must never retrieve archives for two local account owners.
        check(storage.all.none { (owner, value) -> owner != key && value == session })
        withContext(Dispatchers.IO) { check(storage.edit().putString(key, session).commit()) }
        try {
            AndroidCore.call("directory.accept_export", buildJsonObject { put("account_id", accountId) })
        } catch (failure: Exception) {
            storage.edit().putString(key, previous).apply()
            throw failure
        }
    }

    suspend fun scan(context: Context) {
        if (!lock.tryLock()) return
        try {
            val result = AndroidCore.call("directory.waiting_exports", buildJsonObject {})
            val waiting = MostJson.decodeFromJsonElement(
                kotlinx.serialization.builtins.ListSerializer(WaitingExport.serializer()), result,
            )
            for (owner in waiting.filter { it.network == linkedin.network }) {
                checkAccount(context.applicationContext, owner.accountId)
            }
        } catch (failure: Exception) {
            if (failure is CancellationException) throw failure
        } finally {
            lock.unlock()
        }
    }

    private suspend fun checkAccount(context: Context, accountId: String) {
        val session = bindings(context).getString(linkedInArchiveKey(accountId), null)
        val result = if (session == null) LinkedInDownloadCheck.SignIn else withContext(Dispatchers.Main.immediate) {
            if (currentLinkedInSession() != session) LinkedInDownloadCheck.SignIn
            else probeLinkedInArchive(context, accountId, session)
        }
        when (result) {
            LinkedInDownloadCheck.Waiting -> Unit
            LinkedInDownloadCheck.SignIn -> setExportState(accountId, "sign_in")
            LinkedInDownloadCheck.Failure -> setExportState(accountId, "error")
            is LinkedInDownloadCheck.Imported -> {
                if (!result.partial) setExportState(accountId, "complete", result.archiveKey)
            }
        }
    }

    private suspend fun setExportState(accountId: String, state: String, archiveKey: String? = null) {
        AndroidCore.call("directory.set_export_state", buildJsonObject {
            put("account_id", accountId)
            put("state", state)
            archiveKey?.let { put("archive_key", it) }
        })
    }
}

private sealed interface LinkedInDownloadCheck {
    data object Waiting : LinkedInDownloadCheck
    data object SignIn : LinkedInDownloadCheck
    data object Failure : LinkedInDownloadCheck
    data class Imported(val archiveKey: String, val partial: Boolean) : LinkedInDownloadCheck
}

private data class LinkedInDownloadResponse(val url: String, val agent: String)

@SuppressLint("SetJavaScriptEnabled")
private suspend fun probeLinkedInArchive(context: Context, accountId: String, expectedSession: String): LinkedInDownloadCheck {
    var pageFailed = false
    val response = Channel<LinkedInDownloadResponse>(1)
    val web = WebView(context)
    try {
        web.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowContentAccess = false
            allowFileAccess = false
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            userAgentString = linkedInDesktopUserAgent(userAgentString)
        }
        // Give the unattached WebView a desktop-sized viewport so responsive settings can render.
        web.layout(0, 0, 1280, 900)
        web.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean =
                request.isForMainFrame && !policy.allows(request.url.toString())

            override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                if (request.isForMainFrame) pageFailed = true
            }

            override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, error: WebResourceResponse) {
                if (request.isForMainFrame) pageFailed = true
            }
        }
        web.loadUrl(linkedin.url)
        var terminal: LinkedInDownloadCheck = LinkedInDownloadCheck.Failure
        val candidate = withTimeoutOrNull(PROBE_TIMEOUT_MS) {
            var ready: Pair<PageSnapshot, LinkedInArchiveAction.Ready>? = null
            while (ready == null) {
                delay(PROBE_INTERVAL_MS)
                if (currentLinkedInSession() != expectedSession || isLinkedInSignIn(web.url.orEmpty())) {
                    terminal = LinkedInDownloadCheck.SignIn
                    break
                }
                if (pageFailed) break
                val readablePage = web.linkedInPage() ?: continue
                when (val state = linkedInArchiveAction(readablePage, Instant.now())) {
                    LinkedInArchiveAction.Unverified -> Unit
                    LinkedInArchiveAction.Pending -> {
                        terminal = LinkedInDownloadCheck.Waiting
                        break
                    }
                    is LinkedInArchiveAction.RequestNew -> break
                    is LinkedInArchiveAction.Ready -> ready = readablePage to state
                }
            }
            ready
        } ?: return terminal
        val (page, ready) = candidate
        val archiveKey = ready.archiveKey ?: return LinkedInDownloadCheck.Failure
        if (linkedInArchiveImported(accountId, archiveKey)) return LinkedInDownloadCheck.Imported(archiveKey, ready.partial)
        if (currentLinkedInSession() != expectedSession) return LinkedInDownloadCheck.SignIn
        web.setDownloadListener { url, userAgent, _, _, _ ->
            if (url != null && userAgent != null) response.trySend(LinkedInDownloadResponse(url, userAgent))
        }
        val clicked = web.evaluateLinkedIn(
            linkedInExactPageClickScript(page, ready.control, allowSubmit = false),
        ) == "true"
        if (!clicked) return LinkedInDownloadCheck.Failure
        val download = withTimeoutOrNull(PROBE_TIMEOUT_MS) { response.receive() }
            ?: return LinkedInDownloadCheck.Failure
        val url = verifiedLinkedInDownloadUrl(download.url, page.url) ?: return LinkedInDownloadCheck.Failure
        val cookies = CookieManager.getInstance().getCookie(url.toString())
        if (cookies == null || linkedInSession(cookies) != expectedSession) return LinkedInDownloadCheck.SignIn
        downloadLinkedInArchive(context, accountId, archiveKey, url, cookies, download.agent, ready.partial)
        return LinkedInDownloadCheck.Imported(archiveKey, ready.partial)
    } catch (failure: Exception) {
        if (failure is CancellationException) throw failure
        return LinkedInDownloadCheck.Failure
    } finally {
        response.close()
        web.stopLoading()
        web.destroy()
    }
}

private suspend fun WebView.linkedInPage(): PageSnapshot? {
    if (!policy.acceptsSetup(url.orEmpty())) return null
    return decodeAccountExportPage(evaluateLinkedIn(ExportBrowser.snapshotScript(policy)))
}

private suspend fun WebView.evaluateLinkedIn(script: String): String = suspendCancellableCoroutine { continuation ->
    evaluateJavascript(script) { result ->
        if (continuation.isActive) continuation.resume(result.orEmpty())
    }
}
