package io.most.app

import android.os.Handler
import android.os.Looper
import android.webkit.WebView
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import io.most.shared.AccountExportGuide
import io.most.shared.AccountExportMode
import io.most.shared.MostJson
import io.most.shared.PageSnapshot
import io.most.shared.providerImportProblem
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive

internal enum class ExportRunPhase { SignIn, Ready, Running, Review, ImportReady, AwaitDownload, Waiting, AcceptRequest, Reconnect, Saving }

internal class AccountExportRun(
    private val guide: AccountExportGuide,
    private val accountName: String,
    private val mode: AccountExportMode,
    private val policy: ExportBrowserPolicy,
    private val web: WebView,
    private val canReadPage: () -> Boolean,
    private val pageNavigation: () -> Int,
    private val scope: CoroutineScope,
    private val claimRequest: suspend (String) -> Boolean,
    private val saveAcceptance: suspend (PageSnapshot, Boolean?) -> Unit,
    private val saveReady: suspend (PageSnapshot, Boolean) -> Unit,
    private val authorizeDownload: () -> Unit,
    private val saveConnection: suspend (PageSnapshot) -> Unit,
    private val canReconnect: () -> Boolean,
    private val saveReconnect: suspend () -> Unit,
    private val onAccepted: () -> Unit,
    private val onImported: () -> Unit,
    private val canResumeImport: () -> Boolean = { false },
) {
    private val main = Handler(Looper.getMainLooper())
    private val poll = Runnable { read() }
    private val chosen = mutableSetOf<String>()
    private val submitted = mutableSetOf<String>()
    private var run = 0
    private var replacementRequest: String? = null
    private var allowAllInformation = false
    private var submittedMetaScope: Boolean? = null
    private var unchanged = 0
    private var awaitingReadySnapshot = false
    private val downloadNeeded = if (guide == AccountExportGuide.LinkedIn)
        "LinkedIn didn’t hand off the file. Tap Download archive on the LinkedIn page."
    else
        "${guide.provider} didn’t hand off the file. Tap Download on the ready archive."
    private var closed = false
    var phase by mutableStateOf(ExportRunPhase.SignIn)
        private set
    var status by mutableStateOf("Waiting for sign-in")
        private set

    fun observe() = schedule(0)

    fun start(includeAllInformation: Boolean = false) {
        if (mode != AccountExportMode.Request || !canReadPage() || phase != ExportRunPhase.Ready) return
        run++
        chosen.clear()
        allowAllInformation = includeAllInformation
        unchanged = 0
        phase = ExportRunPhase.Running
        status = "Checking the provider page…"
        observe()
    }

    fun stop() {
        if (phase != ExportRunPhase.Running) return
        run++
        review("Automation stopped. Continue on the provider page.")
        observe()
    }

    fun continueImport() = importReady()

    fun manualDownload(page: PageSnapshot) {
        if (guide == AccountExportGuide.LinkedIn && page.dialogOpen) return
        if ((providerStep(page) as? GuidedExportStep.AwaitArchive)?.ready == true) {
            android.util.Log.i("MuxProviderExport", "${guide.network} manual archive control verified")
            importReady(page)
        }
    }

    private fun importReady(manualPage: PageSnapshot? = null) {
        if (closed || (phase == ExportRunPhase.Saving && !(awaitingReadySnapshot && manualPage != null)) ||
            (manualPage == null && ((phase != ExportRunPhase.ImportReady && !canResumeImport()) || !canReadPage()))) return
        awaitingReadySnapshot = manualPage == null
        run++
        phase = ExportRunPhase.Saving
        status = "Verifying the ready archive…"
        fun verified(page: PageSnapshot?) {
            awaitingReadySnapshot = false
            if (page == null || ((providerStep(page) as? GuidedExportStep.AwaitArchive)?.ready != true && !canResumeImport())) {
                review("The previously ready archive is no longer verified. Check the export activity again.")
                observe()
                return
            }
            authorizeDownload()
            android.util.Log.i("MuxProviderExport", "${guide.network} ready import bound ${if (manualPage == null) "assisted" else "manual"}")
            scope.launch {
                try {
                    saveReady(page, manualPage != null)
                    onImported()
                } catch (error: CancellationException) {
                    throw error
                } catch (failure: ReadyArchiveFailure) {
                    if (failure.issue == "link_timeout") {
                        phase = ExportRunPhase.AwaitDownload
                        status = failure.guidance ?: downloadNeeded
                    } else {
                        phase = ExportRunPhase.ImportReady
                        status = providerImportProblem(failure.issue)
                    }
                    android.util.Log.i("MuxProviderExport", "${guide.network} ready import stopped ${failure.issue}")
                } catch (_: Exception) {
                    phase = ExportRunPhase.ImportReady
                    status = "Mux couldn’t verify this account and ready archive. Check which account is signed in."
                }
            }
        }
        if (manualPage != null) verified(manualPage) else snapshot(::verified)
    }

    fun acceptRequest() {
        if (mode != AccountExportMode.Request || submitted.isEmpty() || !canReadPage() || phase != ExportRunPhase.AcceptRequest) return
        run++
        phase = ExportRunPhase.Saving
        status = "Saving export setup…"
        snapshot { page ->
            if (page == null || (providerStep(page) as? GuidedExportStep.AwaitArchive)?.ready != false) {
                review("Check the export status on the provider page.")
                observe()
                return@snapshot
            }
            scope.launch {
                try {
                    saveAcceptance(page, submittedMetaScope)
                    onAccepted()
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    phase = ExportRunPhase.AcceptRequest
                    status = "Couldn’t save the confirmed request. Try again."
                }
            }
        }
    }

    fun checkConnectedAccount() {
        if (!canReadPage() || phase !in setOf(ExportRunPhase.Ready, ExportRunPhase.Waiting)) return
        run++
        phase = ExportRunPhase.Saving
        status = "Verifying your provider account…"
        snapshot { page ->
            val step = page?.let(::providerStep)
            if (page == null || step !is GuidedExportStep.Click && (step as? GuidedExportStep.AwaitArchive)?.ready != false) {
                review("The provider’s export status changed. Check the page again.")
                observe()
                return@snapshot
            }
            scope.launch {
                try {
                    saveConnection(page)
                    onAccepted()
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    phase = ExportRunPhase.Ready
                    status = "Mux couldn’t verify the signed-in provider account."
                }
            }
        }
    }

    fun reconnect() {
        if (!canReadPage() || phase != ExportRunPhase.Reconnect || !canReconnect()) return
        run++
        phase = ExportRunPhase.Saving
        status = "Reconnecting monthly exports…"
        scope.launch {
            try {
                saveReconnect()
                onAccepted()
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                phase = ExportRunPhase.Reconnect
                status = "Couldn’t reconnect monthly exports. Try again."
            }
        }
    }

    private fun schedule(delay: Long = if (phase == ExportRunPhase.Running) 400 else 1000) {
        main.removeCallbacks(poll)
        if (!closed && phase != ExportRunPhase.Saving) main.postDelayed(poll, delay)
    }

    private fun read() {
        if (closed || phase == ExportRunPhase.Saving || !canReadPage()) return
        if (!policy.acceptsSetup(web.url.orEmpty())) {
            if (phase == ExportRunPhase.Running) waitForChange()
            else {
                phase = ExportRunPhase.SignIn
                status = "Waiting for sign-in"
            }
            schedule()
            return
        }
        snapshot { page ->
            val ready = page?.let { metaReadyArchive(guide, accountName, it) } != null
            if (!ready && phase != ExportRunPhase.Running && submittedMetaScope == null && canReconnect()) {
                phase = ExportRunPhase.Reconnect
                status = "Use this sign-in to reconnect monthly exports."
                schedule()
                return@snapshot
            }
            val step = page?.let(::providerStep) ?: GuidedExportStep.SignIn
            when (step) {
                GuidedExportStep.SignIn -> if (phase == ExportRunPhase.Running) waitForChange() else {
                    phase = ExportRunPhase.SignIn
                    status = "Waiting for sign-in"
                }
                is GuidedExportStep.Review -> {
                    if (mode == AccountExportMode.Request && step.canApproveAllInformation && phase != ExportRunPhase.Running && "meta-submit" !in submitted) {
                        phase = ExportRunPhase.Ready
                        status = step.message
                    } else review(step.message)
                }
                is GuidedExportStep.SetDates -> review("Choose the custom dates on the provider page.")
                is GuidedExportStep.AwaitArchive -> {
                    phase = when {
                        step.ready && phase == ExportRunPhase.AwaitDownload -> ExportRunPhase.AwaitDownload
                        step.ready -> ExportRunPhase.ImportReady
                        mode == AccountExportMode.Request && submitted.isNotEmpty() -> ExportRunPhase.AcceptRequest
                        else -> ExportRunPhase.Waiting
                    }
                    status = if (phase == ExportRunPhase.AwaitDownload) downloadNeeded else step.message
                }
                is GuidedExportStep.Click -> {
                    if (phase == ExportRunPhase.Running) {
                        apply(page ?: return@snapshot, step)
                    } else if (step.key in submitted) {
                        review("Waiting for the provider to confirm the request.")
                    } else {
                        if (phase != ExportRunPhase.Ready) phase = ExportRunPhase.Ready
                        if (!status.startsWith("Automation stopped")) status =
                            if (mode == AccountExportMode.Request) "The provider offers a new export request."
                            else "No ready archive is visible. Check the signed-in provider account."
                    }
                }
            }
            schedule()
        }
    }

    private fun providerStep(page: PageSnapshot): GuidedExportStep =
        if (guide == AccountExportGuide.LinkedIn) linkedInStep(page)
        else if (metaReadyArchive(guide, accountName, page) != null)
            GuidedExportStep.AwaitArchive("Ready to import. Tap Download on the provider page or Continue import.", ready = true)
        else if (containsMetaReadyDownloads(page))
            GuidedExportStep.Review("A ready export is shown, but Mux couldn’t verify it for this account.")
        else metaGuidedExportStep(guide, accountName, page, allowAllInformation)

    private fun linkedInStep(page: PageSnapshot): GuidedExportStep {
        if (!hasLinkedInBrowserSession()) return GuidedExportStep.SignIn
        when (val action = linkedInArchiveAction(page, Instant.now())) {
            is LinkedInArchiveAction.Ready -> return GuidedExportStep.AwaitArchive(
                if (action.partial) "The first LinkedIn archive is ready. Tap Download archive."
                else "Ready to import. Tap Download archive or Continue import.", ready = true,
            )
            LinkedInArchiveAction.Pending -> return GuidedExportStep.AwaitArchive("LinkedIn is preparing the archive.")
            is LinkedInArchiveAction.RequestNew -> {
                if (accountName.isBlank()) return GuidedExportStep.Review("Confirm the intended account and review the archive on LinkedIn.")
                return GuidedExportStep.Click("linkedin-replace:${action.requestTime}", "Requesting a new archive",
                    AccountExportOption(action.control, emptySet()), submit = true)
            }
            LinkedInArchiveAction.Unverified -> Unit
        }
        linkedInLargerArchiveSelection(page)?.let {
            return GuidedExportStep.Click("linkedin-larger", "Selecting the larger archive", it)
        }
        linkedInRequestOption(page)?.let {
            if (accountName.isNotBlank()) return GuidedExportStep.Click(
                "${replacementRequest ?: "linkedin-first"}:submit", "Requesting the archive", it, submit = true,
            )
        }
        return GuidedExportStep.Review("Review and complete the archive request on LinkedIn.")
    }

    private fun snapshot(onPage: (PageSnapshot?) -> Unit) {
        val expectedRun = run
        val expectedNavigation = pageNavigation()
        web.evaluateJavascript(ExportBrowser.snapshotScript(policy)) { raw ->
            if (!valid(expectedRun, expectedNavigation)) {
                if (!closed && expectedRun == run && phase == ExportRunPhase.Saving) onPage(null)
                return@evaluateJavascript
            }
            onPage(decodeAccountExportPage(raw))
        }
    }

    private fun apply(page: PageSnapshot, step: GuidedExportStep.Click) {
        if (mode != AccountExportMode.Request) return
        val seen = if (step.submit) submitted else chosen
        if (!seen.add(step.key)) {
            waitForChange()
            return
        }
        unchanged = 0
        status = step.label
        val expectedRun = run
        val expectedNavigation = pageNavigation()
        val option = step.option
        fun click() {
            if (step.metaAllInformation != null) submittedMetaScope = step.metaAllInformation
            val script = if (step.submit && guide == AccountExportGuide.LinkedIn) {
                linkedInExactPageClickScript(page, option.control, allowSubmit = true, requiredControl = option.requiredControl)
            } else {
                ExportBrowser.clickScript(policy, page, option.control, option.requiredLines,
                    allowSubmit = step.submit, requireNoDialog = step.requireNoDialog, requiredControl = option.requiredControl,
                    exactPage = step.submit || option.exactPage, requiredDates = option.requiredDates)
            }
            web.evaluateJavascript(script) { result ->
                if (!valid(expectedRun, expectedNavigation) || phase != ExportRunPhase.Running) return@evaluateJavascript
                if (result != "true") {
                    if (step.metaAllInformation != null) submittedMetaScope = null
                    review("The provider page changed. Continue on the provider page.")
                }
                schedule()
            }
        }
        if (step.submit && guide == AccountExportGuide.LinkedIn) scope.launch {
            val claimed = try {
                claimRequest(step.key)
            } catch (error: CancellationException) {
                throw error
            } catch (_: Exception) {
                false
            }
            if (!valid(expectedRun, expectedNavigation) || phase != ExportRunPhase.Running) return@launch
            if (!claimed) {
                review("Check LinkedIn for an existing request before trying again.")
                return@launch
            }
            if (step.key.startsWith("linkedin-replace:")) replacementRequest = step.key
            click()
        } else {
            click()
        }
    }

    private fun valid(expectedRun: Int, expectedNavigation: Int): Boolean =
        !closed && canReadPage() && expectedRun == run && expectedNavigation == pageNavigation()

    private fun waitForChange() {
        if (++unchanged >= 30) review("The provider did not confirm the next step. Continue on the provider page.")
    }

    private fun review(message: String) {
        phase = ExportRunPhase.Review
        status = message
    }

    fun close() {
        closed = true
        run++
        main.removeCallbacks(poll)
    }
}

internal fun decodeAccountExportPage(raw: String?): PageSnapshot? = runCatching {
    val text = (Json.parseToJsonElement(raw.orEmpty()) as JsonPrimitive).content
    MostJson.decodeFromString(PageSnapshot.serializer(), text)
}.getOrNull()
