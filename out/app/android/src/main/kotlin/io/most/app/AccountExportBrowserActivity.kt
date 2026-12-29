package io.most.app

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.SystemClock
import android.os.Looper
import android.view.MotionEvent
import android.view.KeyEvent
import android.view.ViewGroup
import android.webkit.JsPromptResult
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import io.most.shared.Glyphs
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.invisibleToUser
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.doOnLayout
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.withStarted
import io.most.shared.AccountExportGuide
import io.most.shared.AccountExportMode
import io.most.shared.Api
import io.most.shared.LinkOpenHow
import io.most.shared.MostTheme
import io.most.shared.MostJson
import io.most.shared.PageSnapshot
import io.most.shared.providerImportProblem
import io.most.shared.rememberLinkPlatform
import io.most.shared.rememberLinkedProviderFileImport
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** The linked account's provider browser and exact archive actions. */
class AccountExportBrowserActivity : ComponentActivity() {
    companion object {
        private const val GUIDE = "guide"
        private const val ACCOUNT_ID = "account_id"
        private const val ACCOUNT_NAME = "account_name"
        private const val MODE = "mode"
        private const val LOAD_TIMEOUT_MS = 15_000L
        private const val PROBE_INTERVAL_MS = 400L
        private const val META_ENTRY_PROBES = 8
        private const val VISIBLE_PAGE = """(function(){
            return window.innerWidth > 0 && window.innerHeight > 0 &&
                !!(document.body && document.body.innerText.trim());
        })()"""

        fun open(context: Context, guide: AccountExportGuide, accountId: String, accountName: String, mode: AccountExportMode,
            fresh: Boolean = false,
        ) {
            context.startActivity(Intent(context, AccountExportBrowserActivity::class.java)
                .apply { if (!fresh) addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP) }
                .putExtra(GUIDE, guide.name).putExtra(ACCOUNT_ID, accountId).putExtra(ACCOUNT_NAME, accountName)
                .putExtra(MODE, mode.name))
        }
    }

    private enum class PageLoad { Loading, Ready, Failed }

    private lateinit var web: WebView
    private val main = Handler(Looper.getMainLooper())
    private var pageLoad by mutableStateOf(PageLoad.Loading)
    private var navigation = 0
    private val fileDestinationNavigation = MetaFileDestinationNavigation()
    private var attemptedMetaEntry = false
    private var onPageReady: () -> Unit = {}
    private var exportRun: AccountExportRun? = null
    private var metaSetupOpen = false
    private var linkedInSetupOpen = false
    private var foregroundProgress by mutableStateOf<String?>(null)
    private var resumedArchive: MetaReadyPickup.Pending? = null
    private var resumeStatus by mutableStateOf("Continue on the provider page to confirm this download.")
    private var resumedIssue by mutableStateOf<String?>(null)
    private val visibleDownloads = Channel<ArchiveDownloadSignal>(1)
    private var downloadSelected = false
    private var installDownloadObserver: () -> String = { "true" }
    private var reportLoadIssue: () -> Unit = {}
    private val checkPage = Runnable { checkVisiblePage() }
    private val loadDeadline = Runnable {
        failLoad("The provider page did not appear.")
    }
    private var notice by mutableStateOf<String?>(null)
    private var manualFileBusy by mutableStateOf(false)
    private var listingObservation by mutableStateOf<ProviderListingObservation?>(null)
    internal var exportList by mutableStateOf<ProviderExportListing?>(null)
        private set
    internal var accountVerified by mutableStateOf(false)
        private set
    private var verifiedFingerprint: String? = null
    private var routedFingerprint: String? = null
    private var failedFingerprint: String? = null
    private var verifyAfter = 0L
    private var browserReceipts by mutableStateOf<List<ProviderBrowserReceipt>>(emptyList())
    private var receiptBindings by mutableStateOf<Map<String, String>>(emptyMap())
    private var receiptBindingDocuments: Map<String, String> = emptyMap()
    private var selectedExportDocumentSignature: String? = null
    private var completedReceiptKeys by mutableStateOf<Set<String>>(emptySet())
    private var activeReimport by mutableStateOf<ProviderReimportAttempt?>(null)
    private var rowGuideIssue by mutableStateOf<String?>(null)
    private var rowActionPending by mutableStateOf(false)
    private var historyLoading by mutableStateOf(false)
    private var historyIssue by mutableStateOf<String?>(null)
    private var selectedExportKey: String? = null
    private var retainedFilesView = false
    private var completedFilesDialogOpen by mutableStateOf(false)
    private var completedFilesContextChanged by mutableStateOf(false)
    private var exportTrace = emptyList<String>()
    private var refreshHistory: () -> Unit = {}


    @SuppressLint("SetJavaScriptEnabled", "ClickableViewAccessibility")
    @OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class, androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val guide = AccountExportGuide.entries.firstOrNull { it.name == intent.getStringExtra(GUIDE) }
        if (guide == null) {
            finish()
            return
        }
        val accountName = intent.getStringExtra(ACCOUNT_NAME).orEmpty()
        val accountId = intent.getStringExtra(ACCOUNT_ID).orEmpty()
        android.util.Log.i("MuxProviderExport", "${guide.network} browser opened")
        val policy = exportPolicy(guide)
        val archiveReads = ProviderArchiveReadGate { !manualFileBusy && canReadProviderPage() && hasWindowFocus() }
        val gestureToken = "mux-archive-" + UUID.randomUUID()
        val partGestureToken = "$gestureToken-parts"
        val appFileToken = "$gestureToken-app-file"
        installDownloadObserver = {
            if (policy.acceptsSetup(web.url.orEmpty())) {
                ProviderExportList.manualGestureScript(guide, accountName, gestureToken) + ";" +
                    if (guide == AccountExportGuide.LinkedIn) "true" else
                        MetaArchiveParts.manualGestureScript(policy, accountName, partGestureToken)
            } else "true"
        }
        val mode = AccountExportMode.entries.firstOrNull { it.name == intent.getStringExtra(MODE) } ?: AccountExportMode.Check
        val pickup = if (mode != AccountExportMode.Request && guide != AccountExportGuide.LinkedIn)
            MetaReadyPickup.take(accountId, guide, this) else null
        pickup?.appFileToken = appFileToken
        pickup?.browserReadGate = archiveReads
        resumedArchive = pickup
        var pendingConfirmation by mutableStateOf(pickup)
        if (guide != AccountExportGuide.LinkedIn) {
            MetaMonthlyExports.setupOpened()
            metaSetupOpen = true
        } else {
            LinkedInDeferredExports.setupOpened()
            linkedInSetupOpen = true
        }
        reportLoadIssue = {
            if (accountId.isNotBlank() && pendingConfirmation == null) lifecycleScope.launch {
                try {
                    val status = AndroidCore.call("directory.import_status", buildJsonObject {
                        put("account_id", accountId)
                    }).jsonObject
                    if (status["export_issue"]?.jsonPrimitive?.content.isNullOrBlank()) {
                        setProviderExportPhase(accountId, "error", detail = "page")
                    }
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    // The browser's own recovery controls stay available.
                }
            }
        }
        web = (pickup?.web ?: WebView(this)).apply {
            // AndroidView's wrap-content default can make a site's CSS viewport height zero.
            layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.allowContentAccess = false
            settings.allowFileAccess = false
            settings.mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            settings.useWideViewPort = true
            settings.loadWithOverviewMode = true
            settings.setSupportZoom(true)
            settings.builtInZoomControls = true
            settings.displayZoomControls = false
            if (guide == AccountExportGuide.LinkedIn) {
                settings.userAgentString = settings.userAgentString.replaceFirst(Regex("\\([^)]*\\)"), "(X11; Linux x86_64)")
                    .replace(" Mobile ", " ").replace(" Version/4.0", "")
            }
            webViewClient = object : WebViewClient() {
                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                    if (!request.isForMainFrame) return false
                    val match = fileDestinationNavigation.consume(navigation, SystemClock.elapsedRealtime(),
                        request.hasGesture(), request.isRedirect)?.takeIf {
                        request.method == "GET" && canReadProviderPage() && hasWindowFocus() &&
                            (it.redirect || view.url == it.source) && policy.acceptsSetup(it.source)
                    }
                    val selection = match?.selection as? MetaReadyPickup.FileSelection
                    val url = request.url.toString()
                    if (guide != AccountExportGuide.LinkedIn && match != null && selection != null &&
                        MetaReadyPickup.queueVerifiedMetaFileDelivery(view, selection, url, view.settings.userAgentString,
                            request.requestHeaders, navigationSource = match.source)) {
                        android.util.Log.i("MuxProviderExport", "${guide.network} file destination queued for bounded delivery")
                        return true
                    }
                    if (policy.allows(url)) {
                        // An allowed provider hop can redirect to the file host; keep the selection for it.
                        if (match != null && selection != null) fileDestinationNavigation.carry(match, url)
                        return false
                    }
                    val rejectedFile = selection != null && !isFinishing && !isDestroyed && hasWindowFocus() &&
                        MetaReadyPickup.rejectFileDestination(view, selection)
                    val destination = providerDestinationDiagnostic(url, policy)
                    if (!rejectedFile) {
                        val scope = when {
                            MetaReadyPickup.confirmationKind(view) != null -> ProviderNavigationDiagnosticScope.Confirmation
                            downloadSelected || MetaReadyPickup.hasBoundPickup(view) -> ProviderNavigationDiagnosticScope.Root
                            else -> ProviderNavigationDiagnosticScope.Other
                        }
                        providerExportLog(guide.network, providerRejectedNavigationDiagnostic(
                            scope, destination, request.hasGesture(), request.isRedirect))
                    }
                    if (rejectedFile) {
                        notice = providerImportProblem("link_origin")
                        providerExportLog(guide.network, providerRejectedFileDestinationDiagnostic(destination))
                    } else if (pageLoad == PageLoad.Loading || request.isRedirect) {
                        failLoad("This provider page needs to open in your browser.")
                    } else {
                        notice = "Continue in your browser if the provider needs another page."
                    }
                    return true
                }

                override fun onPageStarted(view: WebView, url: String, favicon: android.graphics.Bitmap?) {
                    if (fileDestinationNavigation.pageStarted(url, SystemClock.elapsedRealtime())) return
                    activeReimport?.takeIf { !it.bound && !MetaReadyPickup.isReimport(view) }?.invalidate()
                    if (pageLoad == PageLoad.Failed) return
                    if (guide != AccountExportGuide.LinkedIn && !MetaReadyPickup.hasBoundPickup(view)) clearReceiptBindings()
                    if (policy.allows(url)) beginLoad() else failLoad("This provider page needs to open in your browser.")
                }

                override fun onPageCommitVisible(view: WebView, url: String) = finishProviderPage(view, url)

                override fun onPageFinished(view: WebView, url: String) = finishProviderPage(view, url)

                private fun finishProviderPage(view: WebView, url: String) {
                    if (fileDestinationNavigation.pageCommitted(url) && pageLoad != PageLoad.Failed) beginLoad()
                    probePage(view, url)
                }

                private fun probePage(view: WebView, url: String) {
                    if (pageLoad != PageLoad.Loading || view.url != url || !policy.allows(url)) return
                    main.removeCallbacks(checkPage)
                    main.post(checkPage)
                }

                override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                    if (request.isForMainFrame) failLoad("The provider page couldn’t load.")
                }

                override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, error: WebResourceResponse) {
                    if (request.isForMainFrame && request.method == "GET") {
                        MetaReadyPickup.httpPartFailure(view, request.url.toString(), error.statusCode)?.let {
                            notice = providerImportProblem(it) + ". Earlier imported data is kept."
                            return
                        }
                    }
                    if (guide == AccountExportGuide.LinkedIn && downloadSelected && request.method == "GET") {
                        linkedInArchiveHttpIssue(request.url.toString(), error.statusCode)?.let {
                            visibleDownloads.trySend(ArchiveDownloadSignal("", "", it, navigationGeneration = navigation))
                            return
                        }
                    }
                    if (request.isForMainFrame) failLoad("The provider page couldn’t load.")
                }
            }
            webChromeClient = object : WebChromeClient() {
                override fun onJsPrompt(
                    view: WebView, url: String, message: String, defaultValue: String?, result: JsPromptResult,
                ): Boolean {
                    if (message == appFileToken) {
                        val appFile = if (guide != AccountExportGuide.LinkedIn && accountId.isNotBlank() &&
                            canReadProviderPage() && hasWindowFocus() && url == view.url && policy.acceptsSetup(url) &&
                            defaultValue != null && defaultValue.length <= 128_000)
                            MetaReadyPickup.authorizeAppFile(view, defaultValue) else null
                        val response = if (appFile == null) "deny" else {
                            val (selection, href) = appFile
                            if (href != null && MetaReadyPickup.queueVerifiedMetaFileDelivery(
                                    view, selection, href, view.settings.userAgentString, emptyMap(),
                                )) {
                                "queued"
                            } else {
                                fileDestinationNavigation.arm(selection, navigation, url, SystemClock.elapsedRealtime(), appDriven = true)
                                "allow"
                            }
                        }
                        result.confirm(response)
                        return true
                    }
                    if (message != gestureToken && message != partGestureToken) {
                        result.cancel()
                        return true
                    }
                    if (message == partGestureToken) {
                        val file = if (!manualFileBusy && accountId.isNotBlank() && canReadProviderPage() && hasWindowFocus() &&
                            url == view.url && policy.acceptsSetup(url) &&
                            defaultValue != null && defaultValue.length <= 100_000)
                            MetaReadyPickup.manualPart(view, defaultValue) else null
                        val response = if (file != null) {
                            downloadSelected = true
                            val (selection, href) = file
                            if (href != null && MetaReadyPickup.queueVerifiedMetaFileDelivery(
                                    view, selection, href, view.settings.userAgentString, emptyMap(),
                                )) "queued"
                            else {
                                fileDestinationNavigation.arm(selection, navigation, url, SystemClock.elapsedRealtime())
                                "allow"
                            }
                        } else {
                            notice = MetaReadyPickup.readingNotice(view) ?: MetaReadyPickup.fileGuidance(view)
                                ?: "Mux couldn’t verify this file selection. Wait for the current file, or reopen this import."
                            "deny"
                        }
                        providerExportLog(guide.network, "file selection ${if (file != null) "accepted" else "denied"}")
                        result.confirm(response)
                        if (file != null) main.post { exportRun?.continueImport() }
                        return true
                    }
                    val entry = if (pendingConfirmation == null && accountId.isNotBlank() && canReadProviderPage() &&
                        accountVerified && verifiedFingerprint == providerBrowserSessionFingerprint(guide) &&
                        url == view.url && policy.acceptsSetup(url) && defaultValue != null && defaultValue.length <= 100_000)
                        decodeProviderExportGesture(defaultValue, guide, accountName) else null
                    val receiptKey = entry?.let { providerExportReceiptKey(guide, it.key, receiptBindings) }
                    val deliberateReimport = entry?.let { current -> activeReimport?.let { attempt ->
                        attempt.valid && attempt.started && currentReimportIdentity(current, attempt.receipt.key, guide) == attempt.identity
                    } } == true
                    if (!deliberateReimport && receiptKey != null && (receiptKey in completedReceiptKeys ||
                            browserReceipts.any { it.key == receiptKey && it.importedAt > 0 })) {
                        notice = "This export is Imported. Choose Re-import in the export list to validate it again."
                        result.confirm("deny")
                        return true
                    }
                    val allowed = entry != null && selectedExportKey == entry.key &&
                        selectedExportDocumentSignature == entry.documentSignature &&
                        exportRun?.phase !in setOf(ExportRunPhase.Saving, ExportRunPhase.Running)
                    if (allowed) {
                        selectedExportKey = entry!!.key
                        selectedExportDocumentSignature = entry.documentSignature
                        retainedFilesView = true
                        notice = null
                        exportRun?.ingestSelection(entry.scopedPage, manual = true)
                    } else notice = "Mux couldn’t verify this export selection. Check the account and export list."
                    result.confirm(if (allowed) "allow" else "deny")
                    return true
                }
            }
            setDownloadListener { url, agent, _, _, _ ->
                fileDestinationNavigation.clear()
                android.util.Log.i("MuxProviderExport", "${guide.network} browser reported download")
                val pending = pendingConfirmation
                val boundFile = MetaReadyPickup.hasPendingPart(web)
                if ((!downloadSelected && pending == null && !boundFile) || url.isNullOrBlank() || agent.isNullOrBlank()) {
                    notice = "Mux couldn’t match this download to the selected export."
                } else {
                    val signal = ArchiveDownloadSignal(url, agent, navigationSource = web.url, navigationGeneration = navigation)
                    if (pending != null) pending.download.trySend(signal)
                    else MetaReadyPickup.queueVisibleDownload(web, visibleDownloads, signal)
                    if (pending == null && boundFile && !downloadSelected) exportRun?.continueImport()
                }
            }
        }
        val run = AccountExportRun(guide, accountName, mode, policy, web,
            canReadPage = ::canReadProviderPage,
            pageNavigation = { navigation }, scope = lifecycleScope,
            claimRequest = { claimLinkedInArchiveRequest(applicationContext, accountId, it) },
            saveAcceptance = { page, metaScope ->
                check(accountId.isNotBlank())
                if (guide == AccountExportGuide.LinkedIn) acceptLinkedInExport(applicationContext, accountId, web.settings.userAgentString)
                else check(metaScope != null && MetaMonthlyExports.accept(applicationContext, accountId, guide, accountName, metaScope, page))
            },
            authorizeDownload = {
                downloadSelected = true
                notice = null
                resumedIssue = null
                rowGuideIssue = null
            },
            saveReady = { page, manual ->
                check(accountId.isNotBlank())
                val ready = metaReadyArchive(guide, accountName, page)
                val attempt = activeReimport
                val boundReimport = MetaReadyPickup.isReimport(web)
                try {
                val reimport = boundReimport || attempt?.let { it.valid && it.bound } == true
                    if (guide == AccountExportGuide.LinkedIn) {
                        importLinkedInReadyInBrowser(applicationContext, accountId, web, page, visibleDownloads, manual,
                            onStatus = { showImportProgress(if (reimport) "Re-import · $it" else it) },
                            browserReadGate = archiveReads, reimport = reimport,
                            navigationCurrent = { navigation }, canAcquire = {
                                canReadProviderPage() && hasWindowFocus() && accountVerified &&
                                    verifiedFingerprint == providerBrowserSessionFingerprint(guide)
                            })
                        ImportOutcome.Imported
                    } else {
                        if (MetaReadyPickup.isInvalidated(web)) throw ReadyArchiveFailure("collection")
                        if (MetaReadyPickup.hasBoundPickup(web)) {
                            val result = MetaReadyPickup.resumeVisible(web) { showImportProgress(it) }
                            if (result == MetaReadyResult.Queued) return@AccountExportRun ImportOutcome.Queued
                            MetaReadyPickup.boundOperation(web)?.let {
                                MetaMonthlyExports.finishReadySession(applicationContext, accountId, guide, it)
                            }
                            return@AccountExportRun ImportOutcome.Imported
                        }
                        if (ready == null) throw ReadyArchiveFailure("page")
                        if (!MetaMonthlyExports.acceptExisting(applicationContext, accountId, guide, accountName, page, connectedOnly = true)) {
                            throw ReadyArchiveFailure("account")
                        }
                        val profile = currentMetaSession(guide)?.profile ?: throw ReadyArchiveFailure("sign_in")
                        if (!verifyMetaExportProfile(accountId, profile)) throw ReadyArchiveFailure("account")
                        val result = MetaReadyPickup.importVisible(web, accountId, guide, accountName, profile, page, ready, visibleDownloads, manual,
                            onStatus = { showImportProgress(if (reimport) "Re-import · $it" else it) }, reimport = reimport,
                            reimportCollectionKey = attempt?.receipt?.takeIf { it.partCount > 0 }?.key,
                            appFileToken = appFileToken,
                            canAcquire = { canReadProviderPage() && hasWindowFocus() }, browserReadGate = archiveReads)
                        if (result == MetaReadyResult.Queued) ImportOutcome.Queued else {
                            MetaMonthlyExports.finishReadySession(applicationContext, accountId, guide, ready.key.orEmpty())
                            ImportOutcome.Imported
                        }
                    }
                } catch (failure: ReadyArchiveFailure) {
                    if (!MetaReadyPickup.hasBoundPickup(web) && failure.issue != "link_timeout") activeReimport = null
                    when (failure.issue) {
                        "sign_in" -> setProviderExportPhase(accountId, "sign_in")
                        "confirmation" -> if (ready != null) setProviderExportPhase(accountId, "reauth_required", key = ready.operationKey)
                        else -> setProviderExportPhase(accountId, "error", detail = failure.issue)
                    }
                    throw failure
                }
            },
            onImportFinished = {
                downloadSelected = false
                if (notice == providerImportProblem("link_origin")) notice = null
                MetaReadyPickup.retainPendingDownload(web, visibleDownloads)
                foregroundProgress = null
                if (!MetaReadyPickup.hasBoundPickup(web) && exportRun?.uncertainHandoff != true) activeReimport = null
            },
            saveConnection = { page ->
                check(accountId.isNotBlank())
                if (guide == AccountExportGuide.LinkedIn)
                    acceptLinkedInExport(context = applicationContext, accountId = accountId,
                        userAgent = web.settings.userAgentString, connectedOnly = true)
                else check(MetaMonthlyExports.acceptExisting(applicationContext, accountId, guide, accountName, page, connectedOnly = true))
            },
            canReconnect = {
                guide != AccountExportGuide.LinkedIn && accountId.isNotBlank() &&
                    MetaMonthlyExports.hasSchedule(applicationContext, accountId, guide) &&
                    MetaMonthlyExports.canReconnect(applicationContext, accountId, guide)
            },
            saveReconnect = { check(MetaMonthlyExports.reconnect(applicationContext, accountId, guide)) },
            onAccepted = {
                clearReceiptBindings()
                listingObservation = null
                refreshHistory()
            },
            onImported = {
                completedFilesDialogOpen = MetaReadyPickup.hasBoundCollection(web)
                activeReimport = null
                selectedExportKey?.let { row ->
                    val key = if (guide == AccountExportGuide.LinkedIn) row else MetaReadyPickup.receiptKey(web)
                    if (key != null) {
                        bindReceipt(row, key)
                        completedReceiptKeys = completedReceiptKeys + key
                    }
                }
                MetaReadyPickup.release(web)
                refreshHistory()
            },
            canResumeImport = { guide != AccountExportGuide.LinkedIn && MetaReadyPickup.hasBoundPickup(web) },
            boundReadyPage = { if (guide == AccountExportGuide.LinkedIn) null else MetaReadyPickup.boundReadyPage(web) },
            accountVerified = { accountVerified && verifiedFingerprint == providerBrowserSessionFingerprint(guide) },
            beforeImport = {
                val attempt = activeReimport
                if (attempt != null && !MetaReadyPickup.isReimport(web)) {
                    if (!attempt.valid) throw ReadyArchiveFailure("page")
                    val fresh = decodeProviderExportListing(web.evaluateProviderPage(ProviderExportList.snapshotScript(guide, accountName)), guide, accountName)
                    val entry = fresh.entries.singleOrNull { it.key == attempt.identity.rowKey && it.state == ProviderExportState.Ready }
                        ?: throw ReadyArchiveFailure("page")
                    val identity = currentReimportIdentity(entry, attempt.receipt.key, guide) ?: throw ReadyArchiveFailure("account")
                    if (!attempt.authorizeRead(identity, exportRun?.uncertainHandoff == true)) throw ReadyArchiveFailure("page")
                }
            },
            verifyRequestAccount = {
                if (!verifyProviderBrowserAccount(guide, accountId, web.settings.userAgentString)) false
                else if (guide == AccountExportGuide.LinkedIn) {
                    acceptLinkedInExport(applicationContext, accountId, web.settings.userAgentString, connectedOnly = true)
                    true
                } else {
                    val page = decodeAccountExportPage(web.evaluateProviderPage(ExportBrowser.snapshotScript(policy)))
                    page != null && MetaMonthlyExports.acceptExisting(applicationContext, accountId, guide, accountName, page, connectedOnly = true)
                }
            },
            diagnose = { stage, result -> logDetector(guide, stage, "result=${result.name}") },
            providerPrompt = ::pendingProviderPrompt,
        )
        exportRun = run
        lifecycleScope.launch {
            snapshotFlow { run.phase }.collect { phase ->
                android.util.Log.i("MuxProviderExport", "${guide.network} browser step ${phase.name}")
            }
        }
        onPageReady = {
            if (pendingConfirmation == null) {
                if (accountVerified) openMetaEntry(guide, policy)
                run.observe()
            }
        }
        val app = applicationContext
        var resumedImportJob: Job? = null
        fun followDownload() {
            val pickup = pendingConfirmation ?: return
            if (resumedImportJob?.isActive == true) return
            resumedImportJob = lifecycleScope.launch {
                when (val outcome = MetaReadyPickup.await(pickup, visible = true, awaitingConfirmation = true) { resumeStatus = it }) {
                    MetaReadyResult.Imported -> {
                        MetaMonthlyExports.finishReadySession(app, accountId, guide, pickup.evidence.key.orEmpty())
                        selectedExportKey?.let { row -> MetaReadyPickup.verifiedReceiptKey(web)?.let { bindReceipt(row, it) } }
                        pendingConfirmation = null
                        resumedArchive = null
                        MetaReadyPickup.release(web)
                        refreshHistory()
                        run.observe()
                        notice = "Import complete."
                    }
                    MetaReadyResult.Queued -> {
                        resumeStatus = "All remaining archive files are queued. You can close this browser while mux imports them."
                        pendingConfirmation = null
                        notice = resumeStatus
                    }
                    is MetaReadyResult.Failure -> {
                        when (outcome.reason) {
                            "sign_in" -> setProviderExportPhase(accountId, "sign_in")
                            "confirmation" -> setProviderExportPhase(accountId, "reauth_required", key = pickup.evidence.operationKey)
                            else -> setProviderExportPhase(accountId, "error", detail = outcome.reason)
                        }
                        notice = outcome.guidance ?: providerImportProblem(outcome.reason)
                        resumedIssue = outcome.reason
                        pendingConfirmation = null
                        pickup.download.tryReceive()
                        web.evaluateJavascript(installDownloadObserver()) { run.observe() }
                    }
                    else -> Unit
                }
            }
        }
        fun openGuide() {
            attemptedMetaEntry = false
            beginLoad(restart = true)
            web.loadUrl(guide.url)
        }
        var lastHistoryRead = 0L
        suspend fun readHistory() {
            val rows = try {
                AndroidCore.call("directory.archive_history", buildJsonObject { put("account_id", accountId) }) as? JsonArray
            } catch (error: CancellationException) { throw error }
            catch (_: Exception) { null }
            lastHistoryRead = android.os.SystemClock.elapsedRealtime()
            if (rows == null) {
                historyIssue = "Import history couldn’t be checked."
                return
            }
            historyIssue = null
            browserReceipts = rows.mapNotNull { raw -> runCatching {
                val row = raw.jsonObject
                fun text(key: String) = row[key]?.jsonPrimitive?.content
                ProviderBrowserReceipt(text("key") ?: return@runCatching null, text("state").orEmpty(),
                    text("requested") ?: text("ready"), text("imported_at")?.toLongOrNull() ?: 0,
                    text("part_count")?.toIntOrNull() ?: 0, text("completed_parts")?.toIntOrNull() ?: 0)
            }.getOrNull() }
            lastHistoryRead = android.os.SystemClock.elapsedRealtime()
        }
        refreshHistory = {
            historyLoading = true
            lifecycleScope.launch { try { readHistory() } finally { historyLoading = false } }
        }
        refreshHistory()
        fun backToExports() {
            if (isFinishing || manualFileBusy) return
            if (pendingConfirmation != null || rowActionPending ||
                run.phase in setOf(ExportRunPhase.Saving, ExportRunPhase.Running)) return
            // DownloadListener cannot correlate a late response with its old request.
            // Retire the bound WebView and reopen Check with the same provider cookie store.
            fileDestinationNavigation.clear()
            downloadSelected = false
            resumedImportJob?.cancel()
            run.close()
            MetaReadyPickup.release(web)
            web.stopLoading()
            open(this, guide, accountId, accountName, AccountExportMode.Check, fresh = true)
            finish()
        }
        fun clearLinkedInDownloadSignals() {
            if (guide == AccountExportGuide.LinkedIn) {
                while (visibleDownloads.tryReceive().isSuccess) Unit
            }
        }
        fun ingestEntry(selected: ProviderExportEntry, kind: ProviderActionKind) {
            android.util.Log.i("MuxProviderExport", "${guide.network} row action ${kind.name}")
            val fingerprint = providerBrowserSessionFingerprint(guide)
            val observed = listingObservation?.takeIf { it.settled && it.navigation == navigation && it.session == fingerprint }
            val entry = exportList?.currentImportSelection(selected) ?: return
            if (observed == null || !canReadProviderPage() || !hasWindowFocus() ||
                !accountVerified || fingerprint == null || verifiedFingerprint != fingerprint ||
                completedFilesDialogOpen || pendingProviderPrompt() != ProviderActionPrompt.None ||
                manualFileBusy || rowActionPending || historyLoading || historyIssue != null || run.requestInProgress ||
                run.phase in setOf(ExportRunPhase.Saving, ExportRunPhase.Running) ||
                exportList?.state in setOf(ProviderExportState.Unknown, ProviderExportState.Ambiguous)) return
            if ((run.uncertainHandoff || MetaReadyPickup.hasBoundPickup(web)) && selectedExportKey != entry.key) return
            if (kind == ProviderActionKind.Continue) {
                if (MetaReadyPickup.hasBoundPickup(web) || run.uncertainHandoff) run.continueImport()
                else notice = "This partial import needs a fresh verified export selection. Choose Import to check its contents safely."
                return
            }
            val receiptKey = providerExportReceiptKey(guide, entry.key, receiptBindings)
            val receipt = browserReceipts.firstOrNull { it.key == receiptKey }
            val imported = receiptKey != null && receiptKey in completedReceiptKeys || receipt?.importedAt?.let { it > 0 } == true
            if (kind == ProviderActionKind.Reimport) {
                if (!imported || receipt == null || MetaReadyPickup.hasBoundPickup(web) || run.uncertainHandoff) return
                val original = currentReimportIdentity(entry, receipt.key, guide) ?: run {
                    notice = "This export couldn’t be verified for re-import."
                    rowGuideIssue = "page"
                    return
                }
                rowActionPending = true
                lifecycleScope.launch {
                    try {
                        if (!verifyProviderBrowserAccount(guide, accountId, web.settings.userAgentString) ||
                            providerBrowserSessionFingerprint(guide) != original.sessionFingerprint) throw ReadyArchiveFailure("account")
                        val fresh = decodeProviderExportListing(web.evaluateProviderPage(ProviderExportList.snapshotScript(guide, accountName)), guide, accountName)
                        val current = fresh.entries.singleOrNull { it.key == original.rowKey && it.state == ProviderExportState.Ready &&
                            it.documentSignature == original.documentSignature } ?: throw ReadyArchiveFailure("page")
                        val identity = currentReimportIdentity(current, receipt.key, guide) ?: throw ReadyArchiveFailure("account")
                        if (identity != original) throw ReadyArchiveFailure("page")
                        val attempt = ProviderReimportAttempt(identity, receipt)
                        if (!attempt.start(identity)) throw ReadyArchiveFailure("page")
                        activeReimport = attempt
                        selectedExportKey = current.key
                        selectedExportDocumentSignature = current.documentSignature
                        retainedFilesView = true
                        notice = null
                        clearLinkedInDownloadSignals()
                        run.ingestSelection(current.scopedPage, ProviderExportList.selectScript(guide, accountName, current))
                    } catch (error: CancellationException) { throw error }
                    catch (failure: ReadyArchiveFailure) {
                        activeReimport = null
                        notice = providerImportProblem(failure.issue)
                        rowGuideIssue = failure.issue
                        if (failure.issue == "account") {
                            accountVerified = false
                            failedFingerprint = providerBrowserSessionFingerprint(guide)
                        }
                    }
                    catch (_: Exception) {
                        activeReimport = null
                        notice = "This export couldn’t be verified for re-import."
                        rowGuideIssue = "page"
                    }
                    finally { rowActionPending = false }
                }
                return
            }
            if (imported) { notice = "This export is already imported. Use its Import button to check it again."; return }
            activeReimport = null
            selectedExportKey = entry.key
            selectedExportDocumentSignature = entry.documentSignature
            retainedFilesView = true
            notice = null
            if (MetaReadyPickup.hasBoundPickup(web)) run.continueImport()
            else {
                clearLinkedInDownloadSignals()
                run.ingestSelection(entry.scopedPage, ProviderExportList.selectScript(guide, accountName, entry))
            }
        }
        lifecycleScope.launch {
            while (isActive) {
                try {
                    // Nothing is watched while the browser is off screen.
                    lifecycle.withStarted {}
                    if (android.os.SystemClock.elapsedRealtime() - lastHistoryRead > 4_000L) readHistory()
                    if (canReadProviderPage()) {
                        val fingerprint = providerBrowserSessionFingerprint(guide)
                        if (fingerprint == null || providerBrowserRequiresLogin(guide, web.url.orEmpty()) &&
                            run.phase != ExportRunPhase.Saving && pendingConfirmation == null) {
                            accountVerified = false
                            listingObservation = null
                            logAccountState(guide, "signed_out")
                            if (!MetaReadyPickup.hasBoundPickup(web)) activeReimport = null
                            clearReceiptBindings()
                            verifiedFingerprint = null
                            routedFingerprint = null
                            failedFingerprint = null
                        } else {
                            if (verifiedFingerprint != fingerprint) {
                                accountVerified = false
                                listingObservation = null
                                clearReceiptBindings()
                                if (failedFingerprint != fingerprint || android.os.SystemClock.elapsedRealtime() >= verifyAfter) {
                                    logAccountState(guide, "verifying")
                                    val matches = verifyProviderBrowserAccount(guide, accountId, web.settings.userAgentString)
                                    if (matches && fingerprint == providerBrowserSessionFingerprint(guide)) {
                                        verifiedFingerprint = fingerprint
                                        accountVerified = true
                                        logAccountState(guide, "verified")
                                        failedFingerprint = null
                                    } else {
                                        logAccountState(guide, "not_matched")
                                        failedFingerprint = fingerprint
                                        verifyAfter = android.os.SystemClock.elapsedRealtime() + 30_000L
                                    }
                                }
                            } else accountVerified = true
                            if (accountVerified) {
                                if (routedFingerprint != fingerprint) {
                                    routedFingerprint = fingerprint
                                    if (!policy.acceptsSetup(web.url.orEmpty()) && run.phase != ExportRunPhase.Saving && !run.uncertainHandoff && !MetaReadyPickup.hasBoundPickup(web) && pendingConfirmation == null) {
                                        openGuide()
                                        delay(400)
                                        continue
                                    }
                                }
                                if (run.phase != ExportRunPhase.Saving && pendingConfirmation == null && !rowActionPending) {
                                    val scannedNavigation = navigation
                                    val page = decodeAccountExportPage(web.evaluateProviderPage(ExportBrowser.snapshotScript(policy)))
                                    val navigationEntry = page?.let { metaExportEntry(guide, it) }
                                    if (navigationEntry != null) openMetaEntry(guide, policy)
                                    else {
                                        val listing = decodeProviderExportListing(web.evaluateProviderPage(ProviderExportList.snapshotScript(guide, accountName)), guide, accountName)
                                        val files = if (retainedFilesView && guide != AccountExportGuide.LinkedIn)
                                            decodeMetaArchiveParts(web.evaluateProviderPage(MetaArchiveParts.snapshotScript(policy, accountName)), guide, accountName) else null
                                        if (!canReadProviderPage() || scannedNavigation != navigation ||
                                            providerBrowserSessionFingerprint(guide) != fingerprint) {
                                            delay(400)
                                            continue
                                        }
                                        logExportListing(guide, listing)
                                        listingObservation = listingObservation?.observe(scannedNavigation, fingerprint, listing.state)
                                            ?: ProviderListingObservation(scannedNavigation, fingerprint, listing.state)
                                        if (files == null) {
                                            if (completedFilesDialogOpen) {
                                                val visibleDialog = when (web.evaluateProviderPage(MetaArchiveParts.visibleDialogScript())) {
                                                    "true" -> ProviderDialogVisibility.Visible
                                                    "false" -> ProviderDialogVisibility.Absent
                                                    else -> ProviderDialogVisibility.Unavailable
                                                }
                                                val row = listing.entries.singleOrNull { it.key == selectedExportKey }
                                                val decision = completedProviderDialogDecision(visibleDialog,
                                                    listing.state,
                                                    selectedExportKey?.let { receiptBindingDocuments[it] }, row?.documentSignature)
                                                if (decision != ProviderCompletedDialogDecision.Closed) {
                                                    if (decision == ProviderCompletedDialogDecision.Changed) completedFilesContextChanged = true
                                                    delay(1_000L)
                                                    continue
                                                }
                                                completedFilesDialogOpen = false
                                            }
                                            if (guide != AccountExportGuide.LinkedIn && listing.entries.any { it.state == ProviderExportState.Processing })
                                                clearReceiptBindings()
                                            receiptBindings = retainProviderReceiptBindings(receiptBindings, receiptBindingDocuments,
                                                listing.entries.associate { it.key to it.documentSignature })
                                            receiptBindingDocuments = receiptBindingDocuments.filterKeys { it in receiptBindings }
                                            exportList = listing
                                            if (listing.state !in setOf(ProviderExportState.Unknown, ProviderExportState.Ambiguous)) retainedFilesView = false
                                        }
                                    }
                                }
                            }
                        }
                    }
                } catch (error: CancellationException) { throw error }
                catch (_: Exception) {
                    val fingerprint = verifiedFingerprint
                    if (canReadProviderPage() && accountVerified && fingerprint != null &&
                        fingerprint == providerBrowserSessionFingerprint(guide)) {
                        listingObservation = listingObservation?.observe(navigation, fingerprint, ProviderExportState.Unknown)
                            ?: ProviderListingObservation(navigation, fingerprint, ProviderExportState.Unknown)
                    }
                    notice = "The provider’s export list couldn’t be verified."
                    exportList = (exportList ?: ProviderExportListing(ProviderExportState.Unknown))
                        .copy(state = ProviderExportState.Unknown, requestAllowed = false, issue = "page")
                }
                delay(1_000L)
            }
        }
        fun operating(): Boolean = rowActionPending || pendingConfirmation != null ||
            run.requestInProgress || run.phase in setOf(ExportRunPhase.Saving, ExportRunPhase.Running)
        fun canUseImportOptions(): Boolean = !isFinishing && !isDestroyed &&
            providerImportFallbackAvailable(run.phase, run.requestInProgress, archiveReads.browserReading, manualFileBusy)
        fun cancelAndClose() {
            resumedImportJob?.cancel()
            run.cancel()
            finish()
        }
        fun requestExport() {
            val fingerprint = providerBrowserSessionFingerprint(guide)
            val listing = exportList ?: return
            val observation = listingObservation ?: return
            if (manualFileBusy || operating() || listing.hasPendingRequest || !canReadProviderPage() || !hasWindowFocus() || !accountVerified ||
                fingerprint == null || verifiedFingerprint != fingerprint || !observation.settled ||
                observation.navigation != navigation || observation.session != fingerprint ||
                observation.state != listing.state || !listing.requestAllowed || historyLoading || historyIssue != null ||
                completedFilesDialogOpen || completedFilesContextChanged || run.uncertainHandoff ||
                MetaReadyPickup.hasBoundPickup(web) || MetaReadyPickup.isInvalidated(web) ||
                pendingProviderPrompt() != ProviderActionPrompt.None) return
            notice = null
            activeReimport = null
            clearReceiptBindings()
            run.requestNewExport(includeAllInformation = false, createExport = true)
        }
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (operating()) cancelAndClose()
                else if (pageLoad == PageLoad.Ready && web.canGoBack()) web.goBack()
                else finish()
            }
        })
        setContent {
            MostTheme {
                Surface(Modifier.fillMaxSize()) {
                  BoxWithConstraints(Modifier.fillMaxSize()) {
                    val messages = remember { SnackbarHostState() }
                    val messageScope = rememberCoroutineScope()
                    val linkPlatform = rememberLinkPlatform()
                    val api = remember { Api(AndroidCore) }
                    var more by remember { mutableStateOf(false) }
                    val pickFile = rememberLinkedProviderFileImport(api, guide, accountId, accountName,
                        canImport = { !isFinishing && !isDestroyed },
                        withArchiveRead = archiveReads::localRead,
                        onBusy = { manualFileBusy = it },
                        onError = { message -> if (message != null) messageScope.launch { messages.showSnackbar(message) } },
                        onImported = {
                            refreshHistory()
                            messageScope.launch { messages.showSnackbar("Archive imported.") }
                        },
                    )
                    val paneMaxHeight = (maxHeight * 0.40f).coerceAtMost(220.dp)
                    val paneScroll = rememberScrollState()
                    val copy = ProviderBrowserCopy(guide)
                    val typing = WindowInsets.isImeVisible || WindowInsets.ime.getBottom(LocalDensity.current) > 0
                    val accountInstruction = if (accountName.isBlank()) "Sign in with the account you connected to Mux."
                        else "Sign in on the provider page with the same account as $accountName in Mux."
                    Column(Modifier.safeDrawingPadding().imePadding().semantics { testTagsAsResourceId = true }) {
                        Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                            IconButton(onClick = { if (operating()) cancelAndClose() else finish() },
                                modifier = Modifier.testTag("provider-export-back")) {
                                Icon(Glyphs.Back, contentDescription = if (operating()) "Cancel" else "Close", modifier = Modifier.size(22.dp))
                            }
                            Text(copy.title, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium,
                                maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Box {
                                IconButton(onClick = { more = true }, modifier = Modifier.testTag("provider-export-more")) {
                                    Icon(Glyphs.More, contentDescription = "More", modifier = Modifier.size(22.dp))
                                }
                                DropdownMenu(expanded = more, onDismissRequest = { more = false }) {
                                    val available = canUseImportOptions()
                                    DropdownMenuItem(text = { Text("Import a file") }, enabled = available && accountId.isNotBlank(), onClick = {
                                        more = false
                                        if (canUseImportOptions()) runCatching { pickFile() }.onFailure {
                                            messageScope.launch { messages.showSnackbar("Couldn’t open the Android file picker.") }
                                        }
                                    })
                                    DropdownMenuItem(text = { Text("Open in external browser") }, enabled = available, onClick = {
                                        more = false
                                        if (canUseImportOptions()) {
                                            // Handoff the public settings URL, which contains no WebView account or download data.
                                            val error = runCatching { linkPlatform.open(guide.url, LinkOpenHow.BrowserApp, inAppBrowser = false) }
                                                .getOrElse { "Couldn’t open the ${guide.provider} export page in your browser." }
                                            error?.let { message ->
                                                messageScope.launch { messages.showSnackbar(message) }
                                            }
                                        }
                                    })
                                }
                            }
                        }
                        Box(Modifier.weight(1f).fillMaxWidth()) {
                            AndroidView(factory = {
                                web.also { view ->
                                    view.doOnLayout {
                                        if (pickup == null) openGuide()
                                        else {
                                            pageLoad = PageLoad.Ready
                                            web.evaluateJavascript(installDownloadObserver(), null)
                                            followDownload()
                                        }
                                    }
                                }
                            }, modifier = Modifier.fillMaxSize().testTag("provider-export-web"))
                            if (pageLoad == PageLoad.Loading) Box(Modifier.align(Alignment.TopCenter).padding(top = 12.dp)) {
                                CircularProgressIndicator()
                            }
                        }
                        val issue = run.lastImportIssue ?: resumedIssue ?: rowGuideIssue
                        val status = when {
                            issue != null -> if (run.lastImportIssue != null) run.status else notice ?: providerImportProblem(issue)
                            else -> foregroundProgress ?: notice ?: run.status
                        }
                        val busy = manualFileBusy || operating() || historyLoading || pageLoad == PageLoad.Loading
                        val fingerprint = providerBrowserSessionFingerprint(guide)
                        val account = when {
                            accountVerified && fingerprint != null && verifiedFingerprint == fingerprint -> ProviderActionAccount.Verified
                            fingerprint == null -> ProviderActionAccount.SignedOut
                            failedFingerprint == fingerprint -> ProviderActionAccount.WrongAccount
                            else -> ProviderActionAccount.Verifying
                        }
                        val listing = exportList
                        val observation = listingObservation?.takeIf { it.navigation == navigation && it.session == fingerprint }
                        val settled = pageLoad == PageLoad.Ready && observation?.let { it.settled && it.state == listing?.state } == true
                        val pinned = selectedExportKey.takeIf { run.uncertainHandoff || MetaReadyPickup.hasBoundPickup(web) }
                        val mayRecheckFile = MetaReadyPickup.mayRecheckFile(web)
                        val manualGuidance = if (mayRecheckFile) MetaReadyPickup.fileGuidance(web) else MetaReadyPickup.fileGestureGuidance(web)
                        val context = ProviderActionContext(account, pendingProviderPrompt(), busy, pinned,
                            listing?.state ?: ProviderExportState.Unknown,
                            localHistoryIssue = historyIssue, manualFileGuidance = manualGuidance,
                            requiresFreshBrowser = MetaReadyPickup.isInvalidated(web) || completedFilesContextChanged,
                            completedFilesDialogOpen = completedFilesDialogOpen)
                        val requestContext = if (context.listingState == ProviderExportState.Unknown &&
                            listing?.entries.isNullOrEmpty()) context.copy(listingState = ProviderExportState.NoExports) else context
                        val exportEnabled = settled && providerRequestPresentation(requestContext, listing?.requestAllowed == true).enabled
                        val guidance = providerImportGuide(context, run.phase, status,
                            accountInstruction = when (account) {
                                ProviderActionAccount.Verifying -> copy.verifyingAccount
                                ProviderActionAccount.WrongAccount -> copy.wrongAccount
                                else -> accountInstruction
                            },
                            pageMessage = when (pageLoad) {
                                PageLoad.Loading -> copy.opening
                                PageLoad.Failed -> notice ?: "The provider page couldn’t load."
                                PageLoad.Ready -> null
                            },
                            pageFailed = pageLoad == PageLoad.Failed,
                            resumedConfirmation = resumeStatus.takeIf { pendingConfirmation != null },
                            issue = issue, exportListObserved = listing != null, mayRecheckFile = mayRecheckFile,
                            requestInProgress = run.requestInProgress, activeProgress = foregroundProgress,
                            canContinueRequest = run.canContinueRequest, profileChoiceVisible = run.profileChoiceVisible,
                            currentPageObserved = observation != null, listingSettled = settled, provider = guide.provider)
                        val guidanceLine = (guidance as? ProviderImportGuide.Instruction)?.let { instruction ->
                            when (instruction.action) {
                                ProviderGuideAction.SaveRequest -> instruction.takeIf { run.canRetryConfirmedRequestSave }
                                    ?: instruction.copy(action = null)
                                ProviderGuideAction.CreateExport, ProviderGuideAction.RequestExport,
                                ProviderGuideAction.StopRequest -> instruction.copy(action = null)
                                else -> instruction
                            }
                        } ?: when (run.outcome) {
                            ImportOutcome.Imported -> ProviderImportGuide.Instruction("Import complete.")
                            ImportOutcome.Queued -> ProviderImportGuide.Instruction(run.status)
                            else -> notice?.let { ProviderImportGuide.Instruction(it) }
                                ?: ProviderImportGuide.Instruction("${guide.provider} is preparing your export. Mux will check back.")
                                    .takeIf { listing?.hasPendingRequest == true }
                        }
                        val paneModifier = if (typing) Modifier.height(0.dp).clipToBounds()
                            .clearAndSetSemantics { invisibleToUser() }
                        else Modifier.heightIn(min = 64.dp.coerceAtMost(paneMaxHeight), max = paneMaxHeight)
                        Surface(Modifier.fillMaxWidth().then(paneModifier)
                            .semantics { testTagsAsResourceId = true }.testTag("provider-export-pane"),
                            shape = RoundedCornerShape(topStart = 16.dp, topEnd = 16.dp),
                            color = MaterialTheme.colorScheme.tertiaryContainer,
                            contentColor = MaterialTheme.colorScheme.onTertiaryContainer,
                            tonalElevation = 3.dp, shadowElevation = 6.dp) {
                            Column {
                                Column(Modifier.weight(1f, fill = false).verticalScroll(paneScroll)) {
                                    if (manualFileBusy) ProviderBrowserBar(ProviderImportGuide.Instruction("Reading the selected archive…")) {}
                                    else guidanceLine?.let { line ->
                                        ProviderBrowserBar(line) { action ->
                                            when (action) {
                                                ProviderGuideAction.BackToExports -> backToExports()
                                                ProviderGuideAction.RetryHistory -> refreshHistory()
                                                ProviderGuideAction.RetryImport -> run.continueImport()
                                                ProviderGuideAction.ContinueFile -> if (MetaReadyPickup.mayRecheckFile(web)) run.continueImport()
                                                ProviderGuideAction.ContinueRequest -> run.continueRequest()
                                                ProviderGuideAction.SaveRequest -> if (run.canRetryConfirmedRequestSave) run.acceptRequest()
                                                else -> Unit
                                            }
                                        }
                                    }
                                    if (settled && listing != null && account == ProviderActionAccount.Verified &&
                                        context.prompt == ProviderActionPrompt.None) {
                                        ProviderExportRows(guide, listing, browserReceipts, receiptBindings, completedReceiptKeys, context,
                                            onAction = ::ingestEntry)
                                    }
                                }
                                Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), horizontalArrangement = Arrangement.End) {
                                    if (operating()) TextButton(onClick = ::cancelAndClose,
                                        modifier = Modifier.testTag("provider-export-cancel")) { Text("Cancel") }
                                    TextButton(enabled = exportEnabled && listing?.hasPendingRequest != true, onClick = ::requestExport,
                                        modifier = Modifier.testTag("provider-export-request")) { Text("Export") }
                                }
                            }
                        }
                    }
                    SnackbarHost(messages, Modifier.align(Alignment.BottomCenter).safeDrawingPadding())
                  }
                }
            }
        }
    }

    private fun currentReimportIdentity(entry: ProviderExportEntry, receiptKey: String, guide: AccountExportGuide): ProviderReimportIdentity? {
        val fingerprint = providerBrowserSessionFingerprint(guide) ?: return null
        if (!accountVerified || fingerprint != verifiedFingerprint || entry.documentSignature.isBlank()) return null
        return ProviderReimportIdentity(entry.key, receiptKey, fingerprint, navigation, entry.documentSignature)
            .takeIf { it.complete }
    }

    private fun logAccountState(guide: AccountExportGuide, state: String) {
        check(state in setOf("signed_out", "verifying", "verified", "not_matched"))
        logDetector(guide, ProviderExportDetectorStage.Account, "result=$state")
    }

    private fun logExportListing(guide: AccountExportGuide, listing: ProviderExportListing) {
        val summary = "result=${listing.state.name} rows=${listing.entries.size} ready=${listing.entries.count { it.state == ProviderExportState.Ready }} processing=${listing.entries.count { it.state == ProviderExportState.Processing }} unavailable=${listing.entries.count { it.state == ProviderExportState.Unavailable }}" +
            " issue=${listing.issue ?: "none"} requestable=${listing.requestAllowed} ${listing.diagnostic}"
        logDetector(guide, ProviderExportDetectorStage.List, summary)
    }

    private fun logDetector(guide: AccountExportGuide, stage: ProviderExportDetectorStage, summary: String) {
        val line = "page=$navigation detector=${stage.name} $summary".trimEnd()
        if (line in exportTrace) return
        exportTrace = (exportTrace + line).takeLast(24)
        providerExportLog(guide.network, "provider page detection $line")
    }

    private fun clearReceiptBindings() {
        completedFilesContextChanged = false
        completedFilesDialogOpen = false
        receiptBindings = emptyMap()
        receiptBindingDocuments = emptyMap()
    }

    private fun bindReceipt(row: String, key: String) {
        val signature = exportList?.entries?.singleOrNull { it.key == row }?.documentSignature
            ?: selectedExportDocumentSignature.takeIf { selectedExportKey == row }
        if (signature.isNullOrBlank()) return
        receiptBindings = receiptBindings + (row to key)
        receiptBindingDocuments = receiptBindingDocuments + (row to signature)
    }

    private fun showImportProgress(value: String) {
        foregroundProgress = value
        selectedExportKey?.let { row -> MetaReadyPickup.verifiedReceiptKey(web)?.let { key ->
            if (receiptBindings[row] != key) bindReceipt(row, key)
        } }
    }

    private fun beginLoad(restart: Boolean = false) {
        navigation++
        listingObservation = null
        main.removeCallbacks(checkPage)
        if (pageLoad != PageLoad.Loading || restart) {
            main.removeCallbacks(loadDeadline)
            main.postDelayed(loadDeadline, LOAD_TIMEOUT_MS)
        }
        pageLoad = PageLoad.Loading
        notice = null
    }

    private fun checkVisiblePage() {
        if (pageLoad != PageLoad.Loading || isFinishing || isDestroyed) return
        val checkedNavigation = navigation
        web.evaluateJavascript(VISIBLE_PAGE) { result ->
            if (pageLoad != PageLoad.Loading || checkedNavigation != navigation || isFinishing || isDestroyed) return@evaluateJavascript
            main.removeCallbacks(checkPage)
            if (result == "true") {
                web.evaluateJavascript(installDownloadObserver()) observer@{ observer ->
                    if (pageLoad != PageLoad.Loading || checkedNavigation != navigation || isFinishing || isDestroyed) return@observer
                    main.removeCallbacks(loadDeadline)
                    pageLoad = PageLoad.Ready
                    onPageReady()
                    if (observer != "true") notice = "Mux couldn’t watch this page for a download. Choose Import for a verified export in the list."
                }
            } else {
                main.postDelayed(checkPage, PROBE_INTERVAL_MS)
            }
        }
    }

    override fun onRestart() {
        super.onRestart()
        // Archives keep importing off screen. The rows wait for the history that names them.
        refreshHistory()
    }

    override fun onResume() {
        super.onResume()
        android.util.Log.i("MuxProviderExport", "provider browser resumed")
        main.post { if (canReadProviderPage()) onPageReady() }
    }

    private fun openMetaEntry(guide: AccountExportGuide, policy: ExportBrowserPolicy, probes: Int = META_ENTRY_PROBES) {
        if (attemptedMetaEntry || !canReadProviderPage() || !isMetaPermissionsPage(guide, web.url.orEmpty())) return
        val checkedNavigation = navigation
        web.evaluateJavascript(ExportBrowser.snapshotScript(policy), snapshot@{ raw ->
            if (attemptedMetaEntry || checkedNavigation != navigation || !canReadProviderPage()) return@snapshot
            val page = decodeAccountExportPage(raw)
            if (page?.dialogOpen == true) {
                attemptedMetaEntry = true
                return@snapshot
            }
            val entry = page?.let { metaExportEntry(guide, it) }
            if (entry == null) {
                if (probes > 1) main.postDelayed({
                    if (checkedNavigation == navigation) openMetaEntry(guide, policy, probes - 1)
                }, PROBE_INTERVAL_MS) else {
                    attemptedMetaEntry = true
                    notice = "Open Export your information on the provider page, then try again."
                }
                return@snapshot
            }
            attemptedMetaEntry = true
            val click = ExportBrowser.clickScript(policy, page, entry.control, entry.requiredLines,
                allowSubmit = false, requireNoDialog = true)
            web.evaluateJavascript(click) { clicked ->
                if (clicked != "true" && canReadProviderPage() && checkedNavigation == navigation) {
                    notice = "Open Export your information on the provider page, then try again."
                }
            }
        })
    }

    private fun pendingProviderPrompt(): ProviderActionPrompt = when (MetaReadyPickup.confirmationKind(web)) {
        "password" -> ProviderActionPrompt.Password
        null -> ProviderActionPrompt.None
        else -> ProviderActionPrompt.Security
    }

    private fun canReadProviderPage(): Boolean =
        !isFinishing && !isDestroyed && pageLoad == PageLoad.Ready &&
            lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)

    private fun failLoad(message: String) {
        if (pageLoad == PageLoad.Failed || isFinishing || isDestroyed) return
        exportRun?.stop()
        pageLoad = PageLoad.Failed
        notice = message
        main.removeCallbacks(checkPage)
        main.removeCallbacks(loadDeadline)
        web.stopLoading()
        reportLoadIssue()
    }


    override fun onStop() {
        android.util.Log.i("MuxProviderExport", "provider browser paused")
        super.onStop()
    }

    override fun dispatchTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_DOWN) fileDestinationNavigation.clear()
        return super.dispatchTouchEvent(event)
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        if (event.action == KeyEvent.ACTION_DOWN) fileDestinationNavigation.clear()
        return super.dispatchKeyEvent(event)
    }

    override fun onPause() {
        fileDestinationNavigation.clear()
        super.onPause()
    }

    override fun onDestroy() {
        fileDestinationNavigation.clear()
        main.removeCallbacksAndMessages(null)
        exportRun?.close()
        if (metaSetupOpen) MetaMonthlyExports.setupClosed()
        if (linkedInSetupOpen) LinkedInDeferredExports.setupClosed()
        visibleDownloads.close()
        if (::web.isInitialized) MetaReadyPickup.release(web)
        resumedArchive?.download?.close()
        if (::web.isInitialized) {
            (web.parent as? ViewGroup)?.removeView(web)
            web.destroy()
        }
        super.onDestroy()

    }
}

@Composable
@OptIn(androidx.compose.ui.ExperimentalComposeUiApi::class)
private fun ProviderBrowserBar(
    guidance: ProviderImportGuide.Instruction,
    onAction: (ProviderGuideAction) -> Unit,
) {
    Row(
        Modifier.fillMaxWidth()
            .semantics { testTagsAsResourceId = true }.testTag("provider-export-guidance")
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(Glyphs.Model, contentDescription = "mux automation guide",
            modifier = Modifier.size(20.dp).testTag("provider-export-guide-icon"),
            tint = MaterialTheme.colorScheme.tertiary)
        Text(guidance.text, Modifier.weight(1f).testTag("provider-export-status"), style = MaterialTheme.typography.bodyMedium)
        guidance.action?.let { action ->
            TextButton(modifier = Modifier.testTag("provider-export-guide-action"), onClick = { onAction(action) }) {
                Text(if (action == ProviderGuideAction.SaveRequest) "Retry" else action.label)
            }
        }
    }
}
