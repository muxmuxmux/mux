package io.most.app

import android.annotation.SuppressLint
import android.content.ClipData
import android.content.ClipboardManager
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.webkit.CookieManager
import android.webkit.URLUtil
import android.webkit.WebView
import android.webkit.WebViewClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback
import androidx.activity.enableEdgeToEdge
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.testTagsAsResourceId
import androidx.compose.ui.unit.dp
import io.most.shared.GPhotosPart
import io.most.shared.GPhotosStatus
import io.most.shared.MostJson
import io.most.shared.MostTheme
import io.most.shared.LinkOpenHow
import io.most.shared.TakeoutStartUrl
import io.most.shared.rememberLinkPlatform
import kotlinx.coroutines.launch
import io.most.shared.PageSnapshot
import io.most.shared.SetupMove
import io.most.shared.SetupPhase
import io.most.shared.SetupTask
import io.most.shared.planSetup
import io.most.shared.isRunning
import io.most.shared.mergePartLinks
import io.most.shared.takeoutCancelPrompt
import io.most.shared.takeoutPanel
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.ThreadPoolExecutor
import java.util.concurrent.TimeUnit

/**
 * The provider browser for Takeout setup and download links (google-photos.md "The Takeout browser"). The user signs in on Google's own page and confirms the account in the
 * panel. When Google starts a part's download, the download listener hands the part's URL, name and
 * size, the browser's cookies for it and the user agent to the core, which downloads and reads it
 * as a stream; the web view itself downloads nothing. The next part's link is then loaded. When the
 * browser closes, its Google cookies are expired, so the browser keeps no sign-in. URLs and cookies
 * are never logged.
 */
class TakeoutBrowserActivity : ComponentActivity() {
    companion object {
        const val EXTRA_LINKS = "links"
        const val EXTRA_EXPORT = "export"
        /** Setting up an export on Takeout's start page: most fills in the page; nothing is downloaded. */
        const val EXTRA_SETUP = "setup"
        /** The stored session's account: Google's sign-in is prefilled with it, and the page in it is confirmed. */
        const val EXTRA_ACCOUNT = "account"
        /** How long Setup waits for the page to show a step's effect before it stops. */
        private const val SETUP_PATIENCE = 6
        private const val TAG = "most"
        private val GOOGLE_HOSTS = listOf("https://google.com", "https://www.google.com", "https://accounts.google.com",
            "https://takeout.google.com", "https://takeout-download.usercontent.google.com", "https://usercontent.google.com")
    }

    /** One task at a time. The thread ends when idle, since a part may still be handed over as the browser closes. */
    private val worker = ThreadPoolExecutor(1, 1, 10, TimeUnit.SECONDS, LinkedBlockingQueue()).apply { allowCoreThreadTimeOut(true) }
    private lateinit var web: WebView
    private val main = Handler(Looper.getMainLooper())
    private var links: List<String> = emptyList()
    private var exportId = ""
    /** The export's Manage page, when that is what the email links: each Download button gives a part. */
    private var manage: String? = null
    private var next = 0
    /** Every part's link read from the export's page, by part index; after Confirm most opens each in turn. */
    private var queue: List<Pair<Int, String>> = emptyList()
    private var current by mutableStateOf<Pair<Int, String>?>(null)
    /** The number of parts the export's email lists, from the core's status. */
    private var emailParts = 0
    private val state = TakeoutBrowserState()
    private lateinit var diagnostics: TakeoutBrowserDiagnostics
    private val downloadRecovery = TakeoutDownloadRecovery()
    private val downloadCallbacks = TakeoutDownloadCallbacks()
    private val downloadSignIn = TakeoutSignIn()
    private val observeDownloadSignIn = Runnable { readDownloadSignIn() }
    private val downloadLoadTimeout = Runnable {
        if (!downloadBrowsing() || state.downloadWait != TakeoutDownloadWait.Loading) return@Runnable
        diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.NoResponse))
        setDownloadWait(TakeoutDownloadWait.NoResponse)
    }
    private var downloadFailedUrl: String? = null
    private var downloadStartedUrl: String? = null
    private var downloadViewedUrl: String? = null
    private var downloadAccountUrl: String? = null
    private var downloadEpoch = 0
    private var confirmedAccount = ""
    private var confirmedUser: Int? = null
    private var armedPartUrl: String? = null
    private val setupSignIn = TakeoutSignIn()
    private val observeSetupSignIn = Runnable { readSetupSignIn() }
    private val advanceSetup = Runnable { setupStep() }
    private var signInViewedUrl: String? = null
    private var setupForegroundEpoch = 0
    private var resumed = false
    private val filePicker = registerForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        GooglePhotos.onFilePicked(this, uri)
    }
    /** The account to sign in as (a new sign-in for the stored session), or "". */
    private var expectedAccount = ""
    /** Setup's automation: the task it is on, clicks tried on it, snapshots waited. */
    private var setupTask = 0
    private var setupTries = 0
    private var setupWaits = 0
    private var setupSubmitted = false
    private val browser = ExportBrowserPolicy(
        setOf("accounts.google.com", "takeout.google.com", "takeout-download.usercontent.google.com", "usercontent.google.com"),
        "takeout.google.com",
        Regex("(?:/|/(?:u/\\d+/)?settings/takeout/?|/u/\\d+/?)"),
        "Google Account:",
    )

    /** Reads the progress for the panel, while the browser is on screen. */
    private val poll = object : Runnable {
        override fun run() {
            refreshProgress()
            main.postDelayed(this, 2000)
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    @OptIn(ExperimentalLayoutApi::class)
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        links = intent.getStringArrayListExtra(EXTRA_LINKS).orEmpty().filter { browser.allows(it) && Uri.parse(it).host == "takeout.google.com" }
        exportId = intent.getStringExtra(EXTRA_EXPORT).orEmpty()
        if (links.isEmpty()) {
            finish()
            return
        }
        manage = links.singleOrNull()?.takeIf { Uri.parse(it).path.orEmpty().startsWith("/manage/") }
        state.setup = intent.getBooleanExtra(EXTRA_SETUP, false)
        expectedAccount = intent.getStringExtra(EXTRA_ACCOUNT).orEmpty()
        diagnostics = TakeoutBrowserDiagnostics(if (state.setup) TakeoutDiagnosticMode.Setup else TakeoutDiagnosticMode.Download)
        diagnostics.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.Loading))
        if (!state.setup) downloadRecovery.select(links.first())

        web = WebView(this)
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, true)
        web.webViewClient = object : WebViewClient() {
            override fun onPageStarted(view: WebView, url: String, favicon: android.graphics.Bitmap?) {
                reportPage(TakeoutDiagnosticNavigationStage.Started, url)
                if (state.setup) resetSetupSignIn()
                else {
                    downloadStartedUrl = url
                    downloadFailedUrl = null
                    // The user's Download button on a verified Manage page may navigate through
                    // several main-frame redirects before WebView delivers the file.
                    if (downloadAccountUrl != null && state.input.confirmed && !downloadRecovery.needsAccount && isPartLink(url)) {
                        inAccount(url)?.let { part ->
                            armedPartUrl = part
                            downloadRecovery.select(part)
                            current = Uri.parse(part).getQueryParameter("i")?.toIntOrNull()?.let { it to part }
                        }
                    }
                    resetDownloadObservation()
                    if (takeoutSetupHost(url) == "accounts.google.com") {
                        armedPartUrl = null
                        downloadRecovery.requireAccount()
                        setDownloadWait(TakeoutDownloadWait.GoogleVerification)
                    }
                }
            }
            override fun onPageCommitVisible(view: WebView, url: String) =
                visiblePage(view, url, TakeoutDiagnosticNavigationStage.Committed)
            override fun onPageFinished(view: WebView, url: String) {
                if (view.url != url) return
                onPage(view, url)
                visiblePage(view, url, TakeoutDiagnosticNavigationStage.Finished)
            }
            override fun doUpdateVisitedHistory(view: WebView, url: String, isReload: Boolean) =
                visiblePage(view, url, TakeoutDiagnosticNavigationStage.HistoryUpdated)
            override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) =
                mainFrameError(request)
            override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, error: WebResourceResponse) =
                mainFrameError(request)
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean =
                request.isForMainFrame && !browser.allows(request.url.toString())
        }
        web.setDownloadListener { url, userAgent, contentDisposition, mimeType, contentLength -> onDownload(url, userAgent, contentDisposition, mimeType, contentLength) }

        setContent {
            MostTheme {
                BoxWithConstraints(Modifier.fillMaxSize()) {
                    val messages = remember { SnackbarHostState() }
                    val scope = rememberCoroutineScope()
                    val linkPlatform = rememberLinkPlatform()
                    val typing = WindowInsets.isImeVisible || WindowInsets.ime.getBottom(LocalDensity.current) > 0
                    val paneHeight = (maxHeight * 0.40f).coerceAtMost(220.dp)
                    val projection = takeoutPanel(state.input)
                    val offered = canOpenFallback()
                    Box(Modifier.fillMaxSize().semantics { testTagsAsResourceId = true }) {
                        Column(Modifier.fillMaxSize().safeDrawingPadding().imePadding()) {
                            ProviderBrowserHeader("Google Photos exports",
                                if (state.setup || projection.safeToClose) "Close" else "Cancel",
                                close = { if (state.setup || projection.safeToClose) finish() else cancel() }) {
                                ProviderBrowserMore(
                                    importFileEnabled = offered, openBrowserEnabled = offered,
                                    onImportFile = {
                                        if (canOpenFallback()) runCatching {
                                            diagnostics.record(TakeoutDiagnosticEvent.Recovery(TakeoutDiagnosticRecovery.FilePickerRequested))
                                            filePicker.launch(GooglePhotos.archiveMimeTypes)
                                        }
                                            .onFailure { scope.launch { messages.showSnackbar("Couldn’t open the Android file picker.") } }
                                    },
                                    onOpenBrowser = {
                                        if (canOpenFallback()) {
                                            diagnostics.record(TakeoutDiagnosticEvent.Recovery(TakeoutDiagnosticRecovery.ExternalBrowserRequested))
                                            val message = runCatching {
                                                linkPlatform.open(TakeoutStartUrl, LinkOpenHow.BrowserApp, inAppBrowser = false)
                                            }.getOrElse { "Couldn’t open Google Takeout in your browser." }
                                            message?.let { scope.launch { messages.showSnackbar(it) } }
                                        }
                                    },
                                    moreActions = {
                                        DropdownMenuItem(text = { Text("Copy diagnostics") }, onClick = {
                                            it()
                                            val copied = runCatching {
                                                val clipboard = getSystemService(ClipboardManager::class.java) ?: return@runCatching false
                                                @Suppress("DEPRECATION")
                                                val version = packageManager.getPackageInfo(packageName, 0).versionName.orEmpty()
                                                val report = version.takeIf { it.matches(Regex("[0-9]+\\.[0-9]+\\.[0-9]+")) }
                                                    ?.let { "Mux version: ${it}\n" }.orEmpty() + diagnostics.snapshot()
                                                clipboard.setPrimaryClip(ClipData.newPlainText("Google Takeout diagnostics", report))
                                                true
                                            }.getOrDefault(false)
                                            scope.launch {
                                                messages.showSnackbar(if (copied) "Diagnostics copied." else "Couldn’t copy diagnostics.")
                                            }
                                        })
                                        if (!state.setup && projection.cancelInOverflow) {
                                            DropdownMenuItem(text = { Text("Cancel") },
                                                onClick = { it(); cancel() })
                                        }
                                    },
                                )
                            }
                            ProviderBrowserViewport(web = { web })
                            ProviderBrowserPane(typing, paneHeight) {
                                TakeoutBrowserPanel(state, TakeoutPanelActions(
                                    confirm = ::confirmAccount, pickAnother = ::pickAnother,
                                    continueInBackground = ::finish, stopAll = ::stopAll,
                                    keepDownloading = ::finish, doItMyself = ::doItMyself,
                                    continueSignIn = { if (state.setup) continueSetupSignIn() else continueDownloadSignIn() },
                                ))
                            }
                        }
                        SnackbarHost(messages, Modifier.align(Alignment.BottomCenter).safeDrawingPadding())
                    }
                }
            }
        }
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (web.canGoBack()) web.goBack() else cancel()
            }
        })
        // The export belongs to one Google account: the user picks it first.
        if (!state.setup) setDownloadWait(TakeoutDownloadWait.Loading)
        web.loadUrl(chooser(links[0]))
    }

    override fun onStart() {
        super.onStart()
        if (::web.isInitialized && !state.setup) main.post(poll)
    }

    override fun onResume() {
        super.onResume()
        resumed = true
        if (!::web.isInitialized) return
        diagnostics.record(TakeoutDiagnosticEvent.Lifecycle(TakeoutDiagnosticLifecycle.Resumed))
        if (state.setup && state.setupInput.phase == SetupPhase.Automating) scheduleSetupStep()
        else {
            if (state.downloadWait == TakeoutDownloadWait.Loading) scheduleDownloadTimeout()
            observeForegroundPage()
        }
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!::web.isInitialized) return
        diagnostics.record(TakeoutDiagnosticEvent.Lifecycle(
            if (hasFocus) TakeoutDiagnosticLifecycle.WindowFocused else TakeoutDiagnosticLifecycle.WindowUnfocused,
        ))
        if (hasFocus && resumed) observeForegroundPage()
    }

    private fun observeForegroundPage() {
        if (state.setup) {
            signInViewedUrl = null
            observeSetupPage()
        } else {
            // A provider prompt can return focus without committing a new document.
            if (downloadAccountUrl == null) downloadViewedUrl = null
            observeDownloadPage()
        }
    }

    override fun onPause() {
        resumed = false
        if (::diagnostics.isInitialized) diagnostics.record(TakeoutDiagnosticEvent.Lifecycle(TakeoutDiagnosticLifecycle.Paused))
        setupForegroundEpoch++
        signInViewedUrl = null
        setupSignIn.stop()
        main.removeCallbacks(observeSetupSignIn)
        main.removeCallbacks(advanceSetup)
        resetDownloadObservation()
        main.removeCallbacks(downloadLoadTimeout)
        super.onPause()
    }

    override fun onStop() {
        main.removeCallbacks(poll)
        super.onStop()
    }

    private fun canOpenFallback(): Boolean {
        if (isFinishing || isDestroyed) return false
        if (state.setup) return state.setupInput.phase != SetupPhase.Automating
        return state.input.refused || state.downloadWait != null || current?.first?.let { it in state.input.handed } != false
    }

    private fun reportPage(stage: TakeoutDiagnosticNavigationStage, url: String) {
        val page = when (takeoutSetupHost(url)) {
            "accounts.google.com" -> TakeoutDiagnosticPage.GoogleAccount
            "takeout.google.com" -> TakeoutDiagnosticPage.Takeout
            else -> if (browser.allows(url)) TakeoutDiagnosticPage.Download else TakeoutDiagnosticPage.Other
        }
        diagnostics.record(TakeoutDiagnosticEvent.Navigation(stage, page))
    }

    private fun visiblePage(view: WebView, url: String, stage: TakeoutDiagnosticNavigationStage) {
        if (view.url != url || !browser.allows(url)) return
        reportPage(stage, url)
        if (state.setup) observeSetupPage() else {
            if (downloadStartedUrl != null && downloadStartedUrl != url &&
                stage != TakeoutDiagnosticNavigationStage.HistoryUpdated) return
            downloadStartedUrl = url
            observeDownloadPage()
        }
    }

    private fun mainFrameError(request: WebResourceRequest) {
        val url = request.url.toString()
        if (!request.isForMainFrame || !browser.allows(url) || url != web.url) return
        diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.MainFrameLoadFailed))
        if (!state.setup && !state.input.refused && (!state.input.confirmed || current != null)) {
            resetDownloadObservation()
            downloadFailedUrl = url
            setDownloadWait(TakeoutDownloadWait.LoadFailed)
        }
    }

    private fun onPage(view: WebView, url: String) {
        if (!browser.allows(url)) return
        if (url.contains("disallowed_useragent")) {
            browserRefused()
            return
        }
        val setupEpoch = setupForegroundEpoch
        val epoch = downloadEpoch
        view.evaluateJavascript(
            "(function(){try{return document.body ? document.body.innerText.indexOf('browser or app may not be secure') >= 0 : false;}catch(e){return false;}})()"
        ) {
            val current = if (state.setup) setupForegroundEpoch == setupEpoch else downloadEpoch == epoch
            if (it == "true" && current && view.url == url && !isFinishing && !isDestroyed) browserRefused()
        }
    }

    private fun browserRefused() {
        state.update { it.copy(refused = true) }
        diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.ProviderBrowserRefused))
    }

    private fun resetSetupSignIn() {
        signInViewedUrl = null
        setupSignIn.stop()
        main.removeCallbacks(observeSetupSignIn)
        state.canContinueSignIn = false
        if (state.setupInput.phase == SetupPhase.Confirm) {
            state.setupInput = state.setupInput.copy(phase = SetupPhase.SignIn, account = "")
            state.update { it.copy(signedIn = false, account = "", confirmed = false) }
        }
    }

    private fun observeSetupPage() {
        if (!resumed || isFinishing || isDestroyed || state.setupInput.phase != SetupPhase.SignIn) return
        val url = web.url ?: return
        if (url == signInViewedUrl) return
        signInViewedUrl = url
        val host = takeoutSetupHost(url)
        val canObserve = host == "takeout.google.com" && browser.acceptsSetup(url)
        state.canContinueSignIn = host != null && !canObserve
        if (host != null) diagnostics.record(TakeoutDiagnosticEvent.Phase(
            if (canObserve) TakeoutDiagnosticPhase.VerifyingAccount else TakeoutDiagnosticPhase.WaitingForVerification,
        ))
        main.removeCallbacks(observeSetupSignIn)
        setupSignIn.restart()
        if (canObserve) main.post(observeSetupSignIn)
    }

    private fun readSetupSignIn() {
        if (!resumed || isFinishing || isDestroyed || state.setupInput.phase != SetupPhase.SignIn) return
        val url = web.url?.takeIf(browser::acceptsSetup) ?: return
        val read = setupSignIn.next(url) ?: return
        web.evaluateJavascript(takeoutSignInAccountScript) { raw ->
            if (!resumed || isFinishing || isDestroyed || state.setupInput.phase != SetupPhase.SignIn) return@evaluateJavascript
            val result = accountObservation(setupSignIn, read, raw) ?: return@evaluateJavascript
            val label = result.label
            if (label != null) {
                setupSignIn.stop()
                state.canContinueSignIn = false
                state.update { it.copy(signedIn = true, account = label, refused = false) }
                state.setupInput = state.setupInput.copy(phase = SetupPhase.Confirm, account = label)
                diagnostics.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.ConfirmingAccount))
            } else if (setupSignIn.pending) {
                main.removeCallbacks(observeSetupSignIn)
                main.postDelayed(observeSetupSignIn, 750)
            } else {
                state.canContinueSignIn = true
                diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.AccountNotVerified))
            }
        }
    }

    private fun continueSetupSignIn() {
        if (!resumed || isFinishing || isDestroyed || state.input.refused ||
            state.setupInput.phase != SetupPhase.SignIn || !state.canContinueSignIn || takeoutSetupHost(web.url) == null) return
        val target = links.firstOrNull()?.takeIf(browser::acceptsSetup) ?: return
        diagnostics.record(TakeoutDiagnosticEvent.Recovery(TakeoutDiagnosticRecovery.ContinueRequested))
        resetSetupSignIn()
        web.loadUrl(target)
    }

    private fun downloadBrowsing(): Boolean =
        resumed && !state.setup && !isFinishing && !isDestroyed && !state.input.refused

    private fun setDownloadWait(wait: TakeoutDownloadWait?) {
        state.downloadWait = wait
        if (wait != TakeoutDownloadWait.Loading) main.removeCallbacks(downloadLoadTimeout)
        val waitingPart = if (wait == TakeoutDownloadWait.GoogleVerification) current?.first ?: -1 else -1
        if (waitingPart != state.input.passwordPart) {
            state.update { it.copy(passwordPart = waitingPart) }
            ImportNotification.password = if (waitingPart >= 0) waitingPart to state.input.total else null
            ImportNotification.onChanged(this)
        }
        val phase = when (wait) {
            TakeoutDownloadWait.GoogleVerification -> TakeoutDiagnosticPhase.WaitingForVerification
            TakeoutDownloadWait.CheckingAccount, TakeoutDownloadWait.AccountUnverified -> TakeoutDiagnosticPhase.VerifyingAccount
            TakeoutDownloadWait.AccountChanged -> TakeoutDiagnosticPhase.ConfirmingAccount
            TakeoutDownloadWait.AccountBeforeFile -> TakeoutDiagnosticPhase.VerifyingDownload
            TakeoutDownloadWait.Loading -> TakeoutDiagnosticPhase.Loading
            TakeoutDownloadWait.NoResponse, TakeoutDownloadWait.LoadFailed -> TakeoutDiagnosticPhase.Error
            null -> if (state.input.confirmed) TakeoutDiagnosticPhase.WaitingForDownload else TakeoutDiagnosticPhase.ConfirmingAccount
        }
        diagnostics.record(TakeoutDiagnosticEvent.Phase(phase))
    }

    private fun resetDownloadObservation() {
        downloadViewedUrl = null
        downloadAccountUrl = null
        downloadEpoch++
        downloadSignIn.stop()
        main.removeCallbacks(observeDownloadSignIn)
    }

    private fun observeDownloadPage() {
        if (!downloadBrowsing()) return
        val url = web.url ?: return
        if (downloadStartedUrl != null && downloadStartedUrl != url) return
        if (url == downloadFailedUrl || state.downloadWait == TakeoutDownloadWait.AccountBeforeFile ||
            url == downloadViewedUrl) return
        when (takeoutSetupHost(url)) {
            "accounts.google.com" -> {
                downloadViewedUrl = url
                downloadRecovery.requireAccount()
                setDownloadWait(TakeoutDownloadWait.GoogleVerification)
            }
            "takeout.google.com" -> {
                downloadViewedUrl = url
                setDownloadWait(TakeoutDownloadWait.CheckingAccount)
                downloadSignIn.restart()
                main.removeCallbacks(observeDownloadSignIn)
                main.post(observeDownloadSignIn)
            }
        }
    }

    private fun readDownloadSignIn() {
        if (!downloadBrowsing()) return
        val url = web.url?.takeIf { it == downloadViewedUrl } ?: return
        val read = downloadSignIn.next(url) ?: return
        web.evaluateJavascript(takeoutSignInAccountScript) { raw ->
            if (!downloadBrowsing() || state.downloadWait != TakeoutDownloadWait.CheckingAccount) return@evaluateJavascript
            val result = accountObservation(downloadSignIn, read, raw) ?: return@evaluateJavascript
            val label = result.label
            if (label == null) {
                if (downloadSignIn.pending) main.postDelayed(observeDownloadSignIn, 750)
                else {
                    diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.AccountNotVerified))
                    setDownloadWait(TakeoutDownloadWait.AccountUnverified)
                }
                return@evaluateJavascript
            }
            acceptDownloadAccountPage(url, label)
        }
    }

    private fun accountObservation(signIn: TakeoutSignIn, read: TakeoutSignIn.Read, raw: String?): TakeoutSignIn.Observation? {
        val page = raw?.let { runCatching { MostJson.parseToJsonElement(it) as? JsonObject }.getOrNull() }
        return signIn.complete(read, web.url,
            (page?.get("url") as? JsonPrimitive)?.content, (page?.get("account") as? JsonPrimitive)?.content)
    }

    private fun acceptDownloadAccountPage(url: String, label: String) {
        val sameAccount = confirmedAccount.isNotBlank() && emailOf(label).equals(confirmedAccount, ignoreCase = true)
        if (confirmedAccount.isNotBlank() && !sameAccount) {
            diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.AccountChanged))
            downloadRecovery.requireAccount()
            queue = emptyList()
        }
        downloadAccountUrl = url
        state.update { it.copy(signedIn = true, account = label, confirmed = sameAccount) }
        setDownloadWait(null)
        if (sameAccount || confirmedAccount.isBlank() && expectedAccount.isNotBlank() &&
            emailOf(label).equals(expectedAccount, ignoreCase = true)) {
            confirmAccount()
        }
        if (web.url == url && Uri.parse(url).path.orEmpty().contains("/manage/")) readPartLinks(url, label)
    }

    private fun continueDownloadSignIn() {
        if (!downloadBrowsing()) return
        val target = downloadRecovery.continueTo(state.downloadWait, web.url, TakeoutStartUrl) ?: return
        diagnostics.record(TakeoutDiagnosticEvent.Recovery(TakeoutDiagnosticRecovery.ContinueRequested))
        navigateDownload(target, part = isPartLink(target) && !downloadRecovery.needsAccount)
    }

    private fun navigateDownload(url: String, part: Boolean = false) {
        if (takeoutSetupHost(url) != "takeout.google.com") return
        resetDownloadObservation()
        downloadStartedUrl = url
        downloadFailedUrl = null
        armedPartUrl = url.takeIf { part }
        setDownloadWait(TakeoutDownloadWait.Loading)
        scheduleDownloadTimeout()
        web.loadUrl(url)
    }

    private fun scheduleDownloadTimeout() {
        main.removeCallbacks(downloadLoadTimeout)
        main.postDelayed(downloadLoadTimeout, 12_000)
    }

    private fun readPartLinks(url: String, label: String) {
        val epoch = downloadEpoch
        fun currentPage(): Boolean = downloadBrowsing() && downloadEpoch == epoch &&
            downloadAccountUrl == url && web.url == url && state.input.account == label
        for (delay in PART_LINK_READS) main.postDelayed({
            if (currentPage()) web.evaluateJavascript(PART_LINKS_JS) { raw ->
                if (currentPage()) onPartLinks(raw)
            }
        }, delay)
    }

    /** Google's account chooser, continuing to [target], prefilled with the stored account [unverified]. */
    private fun chooser(target: String): String =
        "https://accounts.google.com/AccountChooser?continue=" + Uri.encode(target) +
            (if (expectedAccount.isNotBlank()) "&Email=" + Uri.encode(expectedAccount) else "")

    /** The account index on a verified Takeout document. */
    private fun authUser(url: String?): Int? {
        val u = url?.let(Uri::parse) ?: return null
        return Regex("(?:^|/)u/(\\d+)(?:/|$)").find(u.path.orEmpty())?.groupValues?.get(1)?.toIntOrNull()
            ?: u.getQueryParameter("authuser")?.toIntOrNull()?.takeIf { it >= 0 }
    }

    /** The address in the verified account label. */
    private fun emailOf(label: String): String = takeoutAccountEmail(label).orEmpty()

    // ---- Setup's automation (google-photos.md "Setup") ----

    /** Confirm account in Setup: most fills in the page from here. */
    private fun startSetup() {
        if (takeoutAccountEmail(state.input.account) == null) {
            state.setupInput = state.setupInput.copy(phase = SetupPhase.Stuck, current = SetupTask.DeselectAll,
                stuckReason = "The signed-in account couldn't be verified. Continue manually in Google Takeout.")
            return
        }
        state.setupInput = state.setupInput.copy(phase = SetupPhase.Automating, current = SetupTask.values()[0])
        diagnostics.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.RequestingExport))
        setupTask = 0
        setupTries = 0
        setupWaits = 0
        scheduleSetupStep()
    }

    private fun scheduleSetupStep(delay: Long = 0L) {
        main.removeCallbacks(advanceSetup)
        if (resumed) main.postDelayed(advanceSetup, delay)
    }

    /** Do it myself: the automation stops; the panel lists the steps left. */
    private fun doItMyself() {
        val p = state.setupInput.phase
        if (p == SetupPhase.Automating) {
            main.removeCallbacks(advanceSetup)
            state.setupInput = state.setupInput.copy(phase = SetupPhase.Manual)
            diagnostics.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.Manual))
        }
    }

    /** One look at the page: click the next control, or record the task as done, or stop. */
    private fun setupStep() {
        if (!resumed || isFinishing || isDestroyed || state.setupInput.phase != SetupPhase.Automating) return
        val tasks = SetupTask.values()
        val task = tasks[setupTask]
        val epoch = setupForegroundEpoch
        web.evaluateJavascript(ExportBrowser.snapshotScript(browser)) { raw ->
            if (!resumed || isFinishing || isDestroyed || epoch != setupForegroundEpoch ||
                state.setupInput.phase != SetupPhase.Automating) return@evaluateJavascript
            val text = runCatching { (kotlinx.serialization.json.Json.parseToJsonElement(raw) as? JsonPrimitive)?.content }.getOrNull()
            val page = text?.let { runCatching { MostJson.decodeFromString(PageSnapshot.serializer(), it) }.getOrNull() } ?: PageSnapshot()
            val account = emailOf(state.input.account)
            val valid = web.url == page.url && browser.acceptsSetup(page.url) && account.isNotBlank() && account.equals(emailOf(page.account), ignoreCase = true)
            val move = when {
                !valid -> SetupMove.Stuck(task, "The signed-in Takeout page couldn't be verified")
                task == SetupTask.Create && setupSubmitted && planSetup(task, page, setupTries) !is SetupMove.Done ->
                    SetupMove.Stuck(task, "The export request hasn't been confirmed")
                else -> planSetup(task, page, setupTries)
            }
            when (move) {
                is SetupMove.Click -> {
                    setupTries++
                    setupWaits = 0
                    state.setupInput = state.setupInput.copy(current = task)
                    val control = page.controls.singleOrNull { it.i == move.control }
                    if (control == null) {
                        state.setupInput = state.setupInput.copy(phase = SetupPhase.Stuck, stuckReason = "The control changed")
                        return@evaluateJavascript
                    }
                    if (task == SetupTask.Create) setupSubmitted = true
                    web.evaluateJavascript(ExportBrowser.clickScript(browser, page, control)) click@{ clicked ->
                        if (!resumed || isFinishing || isDestroyed || epoch != setupForegroundEpoch ||
                            state.setupInput.phase != SetupPhase.Automating) return@click
                        if (clicked == "true") scheduleSetupStep(1500)
                        else state.setupInput = state.setupInput.copy(phase = SetupPhase.Stuck, stuckReason = "The control changed before it could be confirmed")
                    }
                }
                is SetupMove.Done -> {
                    setupTries = 0
                    setupWaits = 0
                    state.setupInput = state.setupInput.copy(done = state.setupInput.done + (task to move.note))
                    if (setupTask + 1 >= tasks.size) setupCreated()
                    else {
                        setupTask++
                        state.setupInput = state.setupInput.copy(current = tasks[setupTask])
                        scheduleSetupStep(400)
                    }
                }
                is SetupMove.Stuck -> {
                    // The page may still be drawing the step: look again a few times before stopping.
                    if (++setupWaits < SETUP_PATIENCE) scheduleSetupStep(1000)
                    else state.setupInput = state.setupInput.copy(phase = SetupPhase.Stuck, current = task, stuckReason = move.reason)
                }
            }
        }
    }

    /** The export is created: the panel says Done, and the browser's session is kept for the schedule. */
    private fun setupCreated() {
        state.setupInput = state.setupInput.copy(phase = SetupPhase.Created, current = null)
        diagnostics.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.ReadyToClose))
        val user = authUser(web.url)
        val ua = web.settings.userAgentString
        val account = emailOf(state.input.account)
        val cm = CookieManager.getInstance()
        val cookies = buildMap { for (h in GOOGLE_HOSTS) cm.getCookie(h)?.let { put(h, it) } }
        val app = applicationContext
        worker.execute {
            try {
                AndroidCore.ensureStarted(app)
                AndroidCore.callBlocking("gphotos.session.save", buildJsonObject {
                    putJsonObject("cookies") { for ((k, v) in cookies) put(k, v) }
                    user?.let { put("authuser", it) }
                    put("user_agent", ua)
                    put("account", account)
                    put("setup", true)
                })
            } catch (e: Exception) {
                Log.w(TAG, "Keeping the Google sign-in failed: ${e.javaClass.simpleName}")
            }
        }
    }

    /** A file response can arrive without a Takeout page. It does not establish an account. */
    private fun onDownload(url: String, userAgent: String, contentDisposition: String?, mimeType: String?, length: Long) {
        if (!downloadBrowsing() || !browser.allows(url) || Uri.parse(url).host == "accounts.google.com") return
        if (!state.input.confirmed || downloadRecovery.needsAccount) {
            // Discard the captured address. Verify on Takeout, then reopen the original route.
            resetDownloadObservation()
            downloadRecovery.requireAccount()
            setDownloadWait(TakeoutDownloadWait.AccountBeforeFile)
            return
        }
        if (armedPartUrl == null && (downloadAccountUrl == null || downloadAccountUrl != web.url)) return
        val name = URLUtil.guessFileName(url, contentDisposition, mimeType)
        val part = downloadCallbacks.part(armedPartUrl, current?.first, next, confirmedUser,
            url, name, state.input.handed) ?: return
        val boundUrl = inAccount(url) ?: return
        downloadCallbacks.recordHandoff(url)
        handOver(boundUrl, userAgent, name, part, length)
    }

    /** When the Manage page's part links are read after it loads, in milliseconds. */
    private val PART_LINK_READS = listOf(0L, 2_000L, 6_000L)

    /** The links the export's page offers for its parts (google-photos.md step 5) [unverified against the live page]. */
    private val PART_LINKS_JS = "(function(){try{return JSON.stringify(Array.from(document.querySelectorAll('a[href]')).map(function(a){return a.href;})" +
        ".filter(function(h){return /^https:\\/\\/takeout\\.google\\.com\\/.*download.*[?&]j=/.test(h);}));}catch(e){return '[]';}})()"

    /**
     * The part links read from the page, merged with those read before: the panel's total, and after
     * Confirm each is opened in turn.
     */
    private fun onPartLinks(raw: String?) {
        val json = raw?.let { runCatching { kotlinx.serialization.json.Json.parseToJsonElement(it) }.getOrNull() }
        val text = (json as? JsonPrimitive)?.content ?: return
        val list = runCatching { kotlinx.serialization.json.Json.parseToJsonElement(text) as? JsonArray }.getOrNull().orEmpty()
            .mapNotNull { (it as? JsonPrimitive)?.content?.takeIf(::isPartLink) }
        val merged = mergePartLinks(queue, list.map { Uri.parse(it).getQueryParameter("i")?.toIntOrNull() to it })
        if (merged.isEmpty() || merged == queue) return // No new links: the user taps Download on each part.
        queue = merged
        state.update { it.copy(total = maxOf(queue.size, emailParts)) }
        if (state.input.confirmed && current == null) choosePart()
    }

    /** Confirm account: downloads may be handed over; the parts are opened in turn. */
    private fun confirmAccount() {
        if (state.setup) {
            if (!resumed || state.setupInput.phase != SetupPhase.Confirm || !browser.acceptsSetup(web.url.orEmpty())) return
            state.update { it.copy(confirmed = true) }
            startSetup()
            return
        }
        val page = downloadAccountUrl ?: return
        if (!downloadBrowsing() || web.url != page || downloadStartedUrl != page) return
        val selected = emailOf(state.input.account)
        if (selected.isBlank()) return
        val previousUser = confirmedUser.takeIf { selected.equals(confirmedAccount, ignoreCase = true) }
        confirmedAccount = selected
        confirmedUser = authUser(page) ?: previousUser
        state.update { it.copy(confirmed = true) }
        val retry = downloadRecovery.accountVerified()
        setDownloadWait(null)
        if (retry != null) loadSelectedDownload(retry)
        else if (queue.isNotEmpty() && current == null) choosePart()
    }

    /** Pick another: back to Google's account chooser for the current export or part. */
    private fun pickAnother() {
        diagnostics.record(TakeoutDiagnosticEvent.Recovery(TakeoutDiagnosticRecovery.PickAnotherRequested))
        state.update { it.copy(signedIn = false, account = "", confirmed = false, refused = false) }
        expectedAccount = ""
        if (state.setup) {
            resetSetupSignIn()
            state.setupInput = state.setupInput.copy(phase = SetupPhase.SignIn, account = "")
            web.loadUrl(chooser(links.first()))
            return
        }
        resetDownloadObservation()
        downloadStartedUrl = null
        downloadFailedUrl = null
        downloadRecovery.requireAccount()
        confirmedAccount = ""
        confirmedUser = null
        armedPartUrl = null
        queue = emptyList()
        current = null
        val target = manage ?: links.getOrElse(next) { links.first() }
        downloadRecovery.select(target)
        setDownloadWait(TakeoutDownloadWait.Loading)
        scheduleDownloadTimeout()
        web.loadUrl(chooser(target))
    }

    /** Loads the next pending part, or goes back to Manage to see later pages. */
    private fun choosePart(returnToManage: Boolean = false) {
        if (!downloadBrowsing() || !state.input.confirmed || downloadRecovery.needsAccount) return
        val done = state.input.parts.filter { it.state == "done" || it.isRunning() }.mapTo(mutableSetOf()) { it.index }
        current = queue.firstOrNull { (i, _) -> i !in state.input.handed && i !in done }
        val target = current?.second ?: manage?.takeIf { returnToManage } ?: return
        loadSelectedDownload(target)
    }

    private fun isPartLink(url: String): Boolean {
        if (takeoutSetupHost(url) != "takeout.google.com") return false
        val uri = Uri.parse(url)
        return links.any { it == url && it != manage } ||
            (uri.path.orEmpty().contains("download", ignoreCase = true) && uri.getQueryParameter("j") != null)
    }

    private fun loadSelectedDownload(target: String) {
        val url = inAccount(target)
        if (url == null) {
            diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.AccountChanged))
            downloadRecovery.requireAccount()
            setDownloadWait(TakeoutDownloadWait.AccountChanged)
            return
        }
        downloadRecovery.select(url)
        navigateDownload(url, part = current != null || isPartLink(target))
    }

    /** A link in the confirmed account. Reject an explicitly different account index. */
    private fun inAccount(link: String): String? {
        val user = confirmedUser ?: return link
        val explicit = authUser(link)
        if (explicit != null) return link.takeIf { explicit == user }
        return Uri.parse(link).buildUpon().appendQueryParameter("authuser", user.toString()).build().toString()
    }

    private fun handOver(url: String, userAgent: String, name: String, index: Int, length: Long) {
        if (index in state.input.handed) return
        val sourceUrl = armedPartUrl ?: current?.takeIf { it.first == index }?.second?.let(::inAccount)
        val user = confirmedUser
        val account = confirmedAccount
        armedPartUrl = null
        state.update { it.copy(handed = it.handed + index, passwordPart = -1) }
        if (ImportNotification.password != null) {
            ImportNotification.password = null
            ImportNotification.onChanged(this)
        }
        setDownloadWait(null)
        diagnostics.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.HandingOver))
        val cm = CookieManager.getInstance()
        val cookies = buildMap {
            cm.getCookie(url)?.let { put(url, it) }
            for (h in GOOGLE_HOSTS) cm.getCookie(h)?.let { put(h, it) }
        }
        val app = applicationContext
        worker.execute {
            try {
                AndroidCore.ensureStarted(app)
                AndroidCore.callBlocking("gphotos.download", buildJsonObject {
                    put("url", url)
                    sourceUrl?.let { put("source_url", it) }
                    put("name", name)
                    put("size", length)
                    put("export_id", exportId)
                    put("index", index)
                    user?.let { put("authuser", it) }
                    put("user_agent", userAgent)
                    put("account", account)
                    putJsonObject("cookies") { for ((k, v) in cookies) put(k, v) }
                })
            } catch (e: Exception) {
                diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.PartHandoffFailed))
                Log.w(TAG, "Handing a Takeout part to the core failed: ${e.javaClass.simpleName}")
            }
            refreshProgress()
        }
        next++
        runOnUiThread {
            // Opening the parts on their own after Confirm: the next one, with no tap.
            if (queue.isNotEmpty()) {
                choosePart(returnToManage = true)
                return@runOnUiThread
            }
            val target = manage ?: links.getOrNull(next)
            if (target != null && downloadBrowsing()) loadSelectedDownload(target)
        }
    }

    /**
     * This export's parts as the core reports them, for panel progress and Details.
     */
    private fun refreshProgress() {
        worker.execute {
            val s = runCatching {
                MostJson.decodeFromJsonElement(GPhotosStatus.serializer(), AndroidCore.callBlocking("gphotos.status", JsonObject(emptyMap())))
            }.getOrNull()
            if (s == null) {
                diagnostics.record(TakeoutDiagnosticEvent.Error(TakeoutDiagnosticError.CoreStatusUnavailable))
                return@execute
            }
            val mine: List<GPhotosPart> = s.parts.filter { it.exportId == exportId }.sortedBy { it.index }
            val listed = s.exports.firstOrNull { it.id == exportId }?.parts ?: 0
            runOnUiThread {
                if (isFinishing || isDestroyed) return@runOnUiThread
                emailParts = listed
                state.metered = s.metered && s.settings.wifiOnly
                state.update { it.copy(parts = mine, total = maxOf(it.total, queue.size, listed)) }
                val panel = takeoutPanel(state.input)
                diagnostics.record(TakeoutDiagnosticEvent.Progress(panel.handedCount, state.input.total, mine.count { it.state == "done" }))
                if (panel.safeToClose) diagnostics.record(TakeoutDiagnosticEvent.Phase(TakeoutDiagnosticPhase.ReadyToClose))
            }
        }
    }

    /** Cancel: closes at once when nothing was handed over, else asks first. */
    private fun cancel() {
        diagnostics.record(TakeoutDiagnosticEvent.Recovery(TakeoutDiagnosticRecovery.CancelRequested))
        if (takeoutCancelPrompt(takeoutPanel(state.input)) == null) finish() else state.asking = true
    }

    /** Stop all: every part stops and the stored sign-in is deleted. */
    private fun stopAll() {
        ImportNotification.stopAll(this)
        finish()
    }

    override fun onDestroy() {
        if (ImportNotification.password != null) {
            ImportNotification.password = null
            ImportNotification.onChanged(this)
        }
        if (::web.isInitialized) {
            web.stopLoading()
            web.destroy()
            expireGoogleCookies()
        }
        super.onDestroy()
    }

    /** Expires the browser's Google cookies, so the browser keeps no sign-in. */
    private fun expireGoogleCookies() {
        val cm = CookieManager.getInstance()
        for (h in GOOGLE_HOSTS) {
            val names = cm.getCookie(h)?.split(';')?.map { it.substringBefore('=').trim() }?.filter { it.isNotEmpty() }.orEmpty()
            val host = Uri.parse(h).host ?: continue
            for (n in names) {
                for (domain in listOf("", "; Domain=.google.com", "; Domain=$host")) {
                    cm.setCookie(h, "$n=; Max-Age=0; Path=/$domain; Secure")
                    cm.setCookie(h, "$n=; Max-Age=0; Path=/$domain")
                }
            }
        }
        cm.flush()
    }
}
