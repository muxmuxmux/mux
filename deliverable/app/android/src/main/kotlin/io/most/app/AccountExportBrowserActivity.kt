package io.most.app

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.ViewGroup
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
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.doOnLayout
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.lifecycleScope
import io.most.shared.AccountExportGuide
import io.most.shared.AccountExportMode
import io.most.shared.MostTheme
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/** An account's setup page. Each assisted click follows the user's review of the visible profile. */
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

        fun open(context: Context, guide: AccountExportGuide, accountId: String, accountName: String, mode: AccountExportMode) {
            context.startActivity(Intent(context, AccountExportBrowserActivity::class.java)
                .putExtra(GUIDE, guide.name).putExtra(ACCOUNT_ID, accountId).putExtra(ACCOUNT_NAME, accountName)
                .putExtra(MODE, mode.name))
        }
    }

    private enum class PageLoad { Loading, Ready, Failed }

    private lateinit var web: WebView
    private val main = Handler(Looper.getMainLooper())
    private var pageLoad by mutableStateOf(PageLoad.Loading)
    private var navigation = 0
    private var attemptedMetaEntry = false
    private var onPageReady: () -> Unit = {}
    private var exportRun: AccountExportRun? = null
    private var metaSetupOpen = false
    private var linkedInSetupOpen = false
    private var foregroundProgress by mutableStateOf<String?>(null)
    private var foregroundConfirmation by mutableStateOf<CompletableDeferred<Unit>?>(null)
    private var acceptedSetup = false
    private var resumedArchive: MetaReadyPickup.Pending? = null
    private var resumeStatus by mutableStateOf("Continue on the provider page to confirm this download.")
    private var canContinueDownload by mutableStateOf(false)
    private var continuingDownload = false
    private var scheduleCheck: (() -> Unit)? = null
    private var reportLoadIssue: () -> Unit = {}
    private val checkPage = Runnable { checkVisiblePage() }
    private val loadDeadline = Runnable {
        failLoad("The provider page did not appear.")
    }
    private var notice by mutableStateOf<String?>(null)

    @SuppressLint("SetJavaScriptEnabled")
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
        val mode = AccountExportMode.entries.firstOrNull { it.name == intent.getStringExtra(MODE) } ?: AccountExportMode.Check
        val pickup = if (mode == AccountExportMode.Resume) MetaReadyPickup.take(accountId, guide, this) else null
        resumedArchive = pickup
        if (guide != AccountExportGuide.LinkedIn) {
            MetaMonthlyExports.setupOpened()
            metaSetupOpen = true
        } else {
            LinkedInDeferredExports.setupOpened()
            linkedInSetupOpen = true
        }
        reportLoadIssue = {
            if (accountId.isNotBlank() && pickup == null) lifecycleScope.launch {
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
                override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean =
                    if (request.isForMainFrame && !policy.allows(request.url.toString())) {
                        if (pageLoad == PageLoad.Loading || request.isRedirect) {
                            failLoad("This provider page needs to open in your browser.")
                        } else {
                            notice = "Continue in your browser if the provider needs another page."
                        }
                        true
                    } else false

                override fun onPageStarted(view: WebView, url: String, favicon: android.graphics.Bitmap?) {
                    if (pageLoad == PageLoad.Failed) return
                    if (policy.allows(url)) beginLoad() else failLoad("This provider page needs to open in your browser.")
                }

                override fun onPageCommitVisible(view: WebView, url: String) = probePage(view, url)

                override fun onPageFinished(view: WebView, url: String) = probePage(view, url)

                private fun probePage(view: WebView, url: String) {
                    if (pageLoad != PageLoad.Loading || view.url != url || !policy.allows(url)) return
                    main.removeCallbacks(checkPage)
                    main.post(checkPage)
                }

                override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                    if (request.isForMainFrame) failLoad("The provider page couldn’t load.")
                }

                override fun onReceivedHttpError(view: WebView, request: WebResourceRequest, error: WebResourceResponse) {
                    if (request.isForMainFrame) failLoad("The provider page couldn’t load.")
                }
            }
            if (pickup == null) setDownloadListener { _, _, _, _, _ ->
                android.util.Log.i("MuxProviderExport", "${guide.network} provider download tapped before Mux verified archive")
                notice = "Use Mux’s import action for the verified ready export."
            }
        }
        val run = AccountExportRun(guide, accountName, mode, policy, web,
            canReadPage = ::canReadProviderPage, pageNavigation = { navigation }, scope = lifecycleScope,
            claimRequest = { claimLinkedInArchiveRequest(applicationContext, accountId, it) },
            saveAcceptance = { page, metaScope ->
                check(accountId.isNotBlank())
                if (guide == AccountExportGuide.LinkedIn) acceptLinkedInExport(applicationContext, accountId, web.settings.userAgentString)
                else check(metaScope != null && MetaMonthlyExports.accept(applicationContext, accountId, guide, accountName, metaScope, page))
            },
            saveReady = { page ->
                check(accountId.isNotBlank())
                val ready = metaReadyArchive(guide, accountName, page)
                try {
                    if (guide == AccountExportGuide.LinkedIn) {
                        importLinkedInReadyInBrowser(applicationContext, accountId, web, page) { foregroundProgress = it }
                    } else {
                        if (ready == null) throw ReadyArchiveFailure("page")
                        if (!MetaMonthlyExports.acceptExisting(applicationContext, accountId, guide, accountName, page, connectedOnly = true)) {
                            throw ReadyArchiveFailure("account")
                        }
                        val profile = currentMetaSession(guide)?.profile ?: throw ReadyArchiveFailure("sign_in")
                        if (!verifyMetaExportProfile(accountId, profile)) throw ReadyArchiveFailure("account")
                        MetaReadyPickup.importVisible(web, accountId, guide, accountName, profile, page, ready,
                            onStatus = { foregroundProgress = it }, confirmContinuation = {
                                foregroundProgress = "The same archive is ready. Continue to finish its download."
                                val confirmed = CompletableDeferred<Unit>()
                                foregroundConfirmation = confirmed
                                try { withTimeoutOrNull(120_000) { confirmed.await() } != null }
                                finally { foregroundConfirmation = null }
                            })
                        MetaMonthlyExports.finishReadySession(applicationContext, accountId, guide, ready.operationKey)
                    }
                } catch (failure: ReadyArchiveFailure) {
                    when (failure.issue) {
                        "sign_in" -> setProviderExportPhase(accountId, "sign_in")
                        "confirmation" -> if (ready != null) setProviderExportPhase(accountId, "reauth_required", key = ready.operationKey)
                        else -> setProviderExportPhase(accountId, "error", detail = failure.issue)
                    }
                    throw failure
                } finally {
                    foregroundProgress = null
                }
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
            onAccepted = { acceptedSetup = true; finish() },
            onImported = ::finish,
        )
        exportRun = run
        lifecycleScope.launch {
            snapshotFlow { run.phase }.collect { phase ->
                android.util.Log.i("MuxProviderExport", "${guide.network} browser step ${phase.name}")
            }
        }
        onPageReady = {
            if (pickup == null) {
                openMetaEntry(guide, policy)
                run.observe()
            }
        }
        val app = applicationContext
        scheduleCheck = { launchProviderArchiveCheck(app, guide, accountId) }
        fun followDownload(explicitContinue: Boolean = false) {
            if (pickup == null || continuingDownload) return
            canContinueDownload = false
            continuingDownload = true
            lifecycleScope.launch {
                try {
                    val early = if (explicitContinue) MetaReadyPickup.continueReady(pickup) else null
                    when (val outcome = early ?: MetaReadyPickup.await(pickup, visible = true) { resumeStatus = it }) {
                        MetaReadyResult.Imported -> {
                            MetaMonthlyExports.finishReadySession(app, accountId, guide, pickup.evidence.operationKey)
                            finish()
                        }
                        MetaReadyResult.ReadyAgain -> {
                            resumeStatus = "The provider returned to the same ready export."
                            canContinueDownload = true
                        }
                        is MetaReadyResult.Failure -> {
                            when (outcome.reason) {
                                "sign_in" -> setProviderExportPhase(accountId, "sign_in")
                                "confirmation" -> setProviderExportPhase(accountId, "reauth_required", key = pickup.evidence.operationKey)
                                else -> setProviderExportPhase(accountId, "error", detail = outcome.reason)
                            }
                            resumeStatus = if (outcome.reason == "confirmation") "The provider didn’t confirm yet. Close and try again."
                                else "Mux couldn’t continue this download. Check its status again."
                        }
                        else -> Unit
                    }
                } finally {
                    continuingDownload = false
                }
            }
        }
        fun openGuide() {
            attemptedMetaEntry = false
            beginLoad(restart = true)
            web.loadUrl(guide.url)
        }
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (pickup == null && pageLoad == PageLoad.Ready && web.canGoBack()) web.goBack() else finish()
            }
        })
        setContent {
            MostTheme {
                Surface(Modifier.fillMaxSize()) {
                    var menuOpen by remember { mutableStateOf(false) }
                    var guideOpen by remember { mutableStateOf(false) }
                    var confirmingOption by remember { mutableStateOf(false) }
                    var includeAllInformation by remember { mutableStateOf(false) }
                    val typing = WindowInsets.ime.getBottom(LocalDensity.current) != 0
                    val accountInstruction = if (accountName.isBlank()) "Sign in on the provider page below with the same account you connected to Mux."
                        else "Sign in below with the same provider account as $accountName in Mux."
                    Column(Modifier.safeDrawingPadding().imePadding()) {
                        Row(Modifier.fillMaxWidth().padding(start = 16.dp), verticalAlignment = Alignment.CenterVertically) {
                            val title = if (mode == AccountExportMode.Request) "${guide.provider} export request" else "${guide.provider} import"
                            Text(title, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium,
                                maxLines = 1, overflow = TextOverflow.Ellipsis)
                            if (!typing && pageLoad != PageLoad.Failed) Box {
                                TextButton(onClick = { menuOpen = true }) { Text("Options") }
                                DropdownMenu(expanded = menuOpen, onDismissRequest = { menuOpen = false }) {
                                    DropdownMenuItem(text = { Text(if (guideOpen) "Hide setup guide" else "Show setup guide") },
                                        onClick = { menuOpen = false; guideOpen = !guideOpen })
                                    DropdownMenuItem(text = { Text("Open in browser") },
                                        onClick = { menuOpen = false; openInBrowser(guide) })
                                }
                            }
                            TextButton(onClick = ::finish) { Text("Close") }
                        }
                        if ((!typing || run.phase == ExportRunPhase.Running) && pageLoad != PageLoad.Failed) {
                            Row(Modifier.fillMaxWidth().padding(start = 16.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                                Text(if (pickup == null) foregroundProgress ?: run.status else resumeStatus, Modifier.weight(1f), style = MaterialTheme.typography.bodySmall)
                                val confirmation = foregroundConfirmation
                                if (confirmation != null) {
                                    TextButton(onClick = { confirmation.complete(Unit) }) { Text("Continue download") }
                                } else if (canContinueDownload) {
                                    TextButton(onClick = { followDownload(explicitContinue = true) }) { Text("Continue download") }
                                } else if (pickup == null) when (run.phase) {
                                    ExportRunPhase.Ready, ExportRunPhase.Waiting -> {
                                        TextButton(enabled = pageLoad == PageLoad.Ready && accountId.isNotBlank(),
                                            onClick = run::checkConnectedAccount) { Text("Check status") }
                                        if (mode == AccountExportMode.Request && run.phase == ExportRunPhase.Ready) {
                                            TextButton(enabled = pageLoad == PageLoad.Ready && accountId.isNotBlank(),
                                                onClick = { includeAllInformation = false; confirmingOption = true }) { Text("Request export") }
                                        }
                                    }
                                    ExportRunPhase.Running -> TextButton(onClick = run::stop) { Text("Stop") }
                                    ExportRunPhase.ImportReady -> TextButton(enabled = pageLoad == PageLoad.Ready && accountId.isNotBlank(),
                                        onClick = run::continueImport) { Text("Continue import") }
                                    ExportRunPhase.AcceptRequest -> TextButton(enabled = pageLoad == PageLoad.Ready && accountId.isNotBlank(),
                                        onClick = run::acceptRequest) { Text("Save confirmed request") }
                                    ExportRunPhase.Reconnect -> TextButton(onClick = run::reconnect) { Text("Reconnect") }
                                    else -> Unit
                                }
                            }
                            if (!typing && pickup == null && (guideOpen || run.phase == ExportRunPhase.SignIn)) {
                                Text(accountInstruction,
                                    Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.bodyMedium)
                                if (guideOpen) Text(guide.instructions, Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
                                    style = MaterialTheme.typography.bodySmall)
                            }
                            notice?.takeIf { pageLoad == PageLoad.Ready }?.let {
                                Text(it, Modifier.padding(start = 16.dp, end = 16.dp, bottom = 4.dp),
                                    style = MaterialTheme.typography.bodySmall)
                            }
                        }
                        Box(Modifier.weight(1f).fillMaxWidth()) {
                            AndroidView(factory = { web.also { it.doOnLayout {
                                if (pickup == null) openGuide()
                                else {
                                    pageLoad = PageLoad.Ready
                                    followDownload()
                                }
                            } } }, modifier = Modifier.fillMaxSize())
                            if (pageLoad != PageLoad.Ready) Surface(Modifier.fillMaxSize()) {
                                Column(Modifier.fillMaxSize().padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically),
                                    horizontalAlignment = Alignment.CenterHorizontally) {
                                    if (pageLoad == PageLoad.Loading) {
                                        CircularProgressIndicator()
                                        Text("Opening ${guide.provider}…")
                                    } else {
                                        Text(notice ?: "The provider page couldn’t load.")
                                        Button(onClick = { openInBrowser(guide) }) { Text("Open in browser") }
                                        TextButton(onClick = ::openGuide) { Text("Try again") }
                                    }
                                }
                            }
                        }
                    }
                    if (confirmingOption) AlertDialog(
                        onDismissRequest = { confirmingOption = false },
                        title = { Text("Verify the provider account") },
                        text = {
                            Column {
                                Text(accountInstruction)
                                if (guide != AccountExportGuide.LinkedIn) Row(verticalAlignment = Alignment.CenterVertically) {
                                    Checkbox(checked = includeAllInformation, onCheckedChange = { includeAllInformation = it })
                                    Text("Include all available information")
                                }
                            }
                        },
                        confirmButton = {
                            TextButton(onClick = {
                                confirmingOption = false
                                run.start(includeAllInformation)
                            }) { Text("Automate export") }
                        },
                        dismissButton = { TextButton(onClick = { confirmingOption = false }) { Text("Cancel") } },
                    )
                }
            }
        }
    }

    private fun beginLoad(restart: Boolean = false) {
        navigation++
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
                main.removeCallbacks(loadDeadline)
                pageLoad = PageLoad.Ready
                onPageReady()
            } else {
                main.postDelayed(checkPage, PROBE_INTERVAL_MS)
            }
        }
    }

    override fun onResume() {
        super.onResume()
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
                    notice = "Open Export your information on the provider page, or choose Open in browser from Options."
                }
                return@snapshot
            }
            attemptedMetaEntry = true
            val click = ExportBrowser.clickScript(policy, page, entry.control, entry.requiredLines,
                allowSubmit = false, requireNoDialog = true)
            web.evaluateJavascript(click) { clicked ->
                if (clicked != "true" && canReadProviderPage() && checkedNavigation == navigation) {
                    notice = "Open Export your information on the provider page, or choose Open in browser from Options."
                }
            }
        })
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

    private fun openInBrowser(guide: AccountExportGuide) {
        exportRun?.stop()
        runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(guide.url))) }
            .onFailure { notice = "Couldn’t open the provider in your browser." }
    }

    override fun onDestroy() {
        main.removeCallbacksAndMessages(null)
        exportRun?.close()
        if (metaSetupOpen) MetaMonthlyExports.setupClosed()
        if (linkedInSetupOpen) LinkedInDeferredExports.setupClosed()
        resumedArchive?.download?.close()
        if (::web.isInitialized) {
            (web.parent as? ViewGroup)?.removeView(web)
            web.destroy()
        }
        super.onDestroy()
        if (acceptedSetup) scheduleCheck?.invoke()
    }
}
