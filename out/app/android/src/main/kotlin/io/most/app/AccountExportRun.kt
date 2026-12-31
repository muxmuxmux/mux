package io.most.app

import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.webkit.WebView
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import io.most.shared.AccountExportGuide
import io.most.shared.AccountExportMode
import io.most.shared.CoreError
import io.most.shared.MostJson
import io.most.shared.PageSnapshot
import io.most.shared.providerImportProblem
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive

internal enum class ImportOutcome { Imported, Queued, Failed, Stopped }

internal enum class ExportRunPhase { SignIn, Ready, Running, Review, ImportReady, AwaitDownload, Waiting, AcceptRequest, Reconnect, Saving }

internal class AccountExportRun(
    private val guide: AccountExportGuide,
    private val accountName: String,
    private val mode: AccountExportMode,
    private val policy: ExportBrowserPolicy,
    private val web: WebView,
    private val canReadPage: () -> Boolean,
    private val pageNavigation: () -> Int,
    scope: CoroutineScope,
    private val claimRequest: suspend (String) -> Boolean,
    private val saveAcceptance: suspend (PageSnapshot, Boolean?) -> Unit,
    private val saveReady: suspend (PageSnapshot, Boolean) -> ImportOutcome,
    private val authorizeDownload: () -> Unit,
    private val saveConnection: suspend (PageSnapshot) -> Unit,
    private val canReconnect: () -> Boolean,
    private val saveReconnect: suspend () -> Unit,
    private val onAccepted: () -> Unit,
    private val onImported: () -> Unit,
    private val canResumeImport: () -> Boolean = { false },
    private val boundReadyPage: () -> PageSnapshot? = { null },
    private val accountVerified: () -> Boolean = { false },
    private val verifyRequestAccount: suspend () -> Boolean = { false },
    private val beforeImport: suspend () -> Unit = {},
    private val onImportFinished: () -> Unit = {},
    private val diagnose: (ProviderExportDetectorStage, ProviderExportDetectorResult) -> Unit = { _, _ -> },
    private val providerPrompt: () -> ProviderActionPrompt = { ProviderActionPrompt.None },
) {
    private val work = SupervisorJob(scope.coroutineContext[Job])
    private val wizardScope = CoroutineScope(scope.coroutineContext + work)
    private val main = Handler(Looper.getMainLooper())
    private val poll = Runnable { read() }
    private val chosen = mutableSetOf<String>()
    private val submitted = mutableSetOf<String>()
    private var run = 0
    private var allowAllInformation = false
    /** Set only by Create export in the verified No export ready state, for this one request. */
    private var acceptWhenConfirmed = false
    private var submittedMetaScope: Boolean? = null
    private var phaseWait: ProviderExportPhaseWait? = null
    private var waitingStage = ProviderExportDetectorStage.Create
    private var readingRun: Int? = null
    private var applying = false
    private var awaitingReadySnapshot = false
    private val downloadNeeded = "${guide.provider} didn’t deliver the selected archive file."
    private var requestAuthorized by mutableStateOf(false)
    private var requestUncertain by mutableStateOf(false)
    val requestInProgress: Boolean get() = requestAuthorized || requestUncertain
    private var requestReceiptConfirmed = false
    private data class ReceiptSaveRetry(val navigation: Int, val page: PageSnapshot)
    private var receiptSaveRetry by mutableStateOf<ReceiptSaveRetry?>(null)
    val canRetryConfirmedRequestSave: Boolean
        get() = phase == ExportRunPhase.AcceptRequest &&
            receiptSaveRetry?.navigation == pageNavigation() && accountVerified()
    private var requestStartArchiveKey: String? = null
    private var linkedInReplacementActivated = false
    private var requestStartMetaReceipt: LocalDate? = null
    private var rejectedNavigation: Pair<String, PageSnapshot>? = null
    private var resumableStep by mutableStateOf(false)
    var profileChoiceVisible by mutableStateOf(false)
        private set
    val canContinueRequest: Boolean get() = requestAuthorized && phase == ExportRunPhase.Ready && resumableStep
    private var recoveryMessage: String? = null
    var lastImportIssue by mutableStateOf<String?>(null)
        private set
    /** How the latest import or automation ended; null while one runs or before any finished. */
    var outcome by mutableStateOf<ImportOutcome?>(null)
        private set
    var uncertainHandoff by mutableStateOf(false)
        private set
    private var closed = false
    private val phaseState = mutableStateOf(ExportRunPhase.SignIn)
    /** Held while an export is saved or read, so an automatic app update waits (apps.md). */
    private var busy: io.most.shared.AppBusy.Hold? = null
    var phase: ExportRunPhase
        get() = phaseState.value
        private set(value) {
            phaseState.value = value
            val working = !closed && value in setOf(ExportRunPhase.Saving, ExportRunPhase.Running)
            if (working && busy == null) busy = io.most.shared.AppBusy.hold("account export")
            if (!working) { busy?.release(); busy = null }
        }
    var status by mutableStateOf("Waiting for sign-in")
        private set

    fun observe() = schedule(0)

    fun start(includeAllInformation: Boolean = false) = requestNewExport(includeAllInformation)

    /**
     * This is called only by the deliberately confirmed Request new export list item, or by Create
     * export when no export is ready. [createExport] saves the provider's verified receipt without
     * a second tap, with the same acceptance and follow-up schedule as Save confirmed request.
     */
    fun requestNewExport(includeAllInformation: Boolean = false, createExport: Boolean = false) {
        outcome = null
        if (!canReadPage() || !accountVerified() || phase in setOf(ExportRunPhase.Saving, ExportRunPhase.Running)) return
        if (submissionMayExist() && !requestReceiptConfirmed) {
            review("Check the provider’s existing exports for the outstanding request.")
            return
        }
        run++
        acceptWhenConfirmed = createExport || guide == AccountExportGuide.Facebook
        val expectedRun = run
        recoveryMessage = null
        requestUncertain = false
        phase = ExportRunPhase.Saving
        status = "Verifying the account before requesting an export…"
        wizardScope.launch {
            val verified = try { verifyRequestAccount() }
            catch (error: CancellationException) { throw error }
            catch (_: Exception) { false }
            if (closed || expectedRun != run) return@launch
            android.util.Log.i("MuxProviderExport", "${guide.network} request account " + if (verified && accountVerified()) "verified" else "rejected")
            if (!verified || !accountVerified()) {
                diagnose(ProviderExportDetectorStage.Account, ProviderExportDetectorResult.Rejected)
                requestAuthorized = false
                review("Log in with the exact linked provider account before requesting an export.")
                return@launch
            }
            diagnose(ProviderExportDetectorStage.Account, ProviderExportDetectorResult.Matched)
            if (requestReceiptConfirmed) {
                submitted.clear()
                submittedMetaScope = null
                requestReceiptConfirmed = false
            }
            val sourceNavigation = pageNavigation()
            val source = decodeAccountExportPage(web.evaluateProviderPage(ExportBrowser.snapshotScript(policy)))
            if (closed || expectedRun != run) return@launch
            if (!accountVerified()) {
                review("The provider account changed. Sign in with the linked account before exporting.")
                return@launch
            }
            if (source == null || !valid(expectedRun, sourceNavigation) ||
                source.url != web.url || !policy.acceptsSetup(source.url)) {
                review("Return to exports and wait for the provider page to load before requesting an export.")
                return@launch
            }
            requestStartArchiveKey = if (guide == AccountExportGuide.LinkedIn) {
                when (val current = linkedInArchiveAction(source, Instant.now())) {
                    is LinkedInArchiveAction.Ready -> current.archiveKey
                    is LinkedInArchiveAction.RequestNew -> current.archiveKey
                    else -> null
                }
            } else null
            linkedInReplacementActivated = false
            if (guide != AccountExportGuide.LinkedIn) requestStartMetaReceipt = metaRequestedDate(guide, accountName, source)
            rejectedNavigation = null
            resumableStep = false
            requestAuthorized = true
            android.util.Log.i("MuxProviderExport", "${guide.network} explicit request authorized")
            chosen.clear()
            allowAllInformation = includeAllInformation
            phaseWait = ProviderExportPhaseWait(SystemClock.elapsedRealtime())
            waitingStage = ProviderExportDetectorStage.Create
            phase = ExportRunPhase.Running
            status = providerExportWaitingText(guide, waitingStage)
            observe()
        }
    }

    fun ingestSelection(page: PageSnapshot, selectionScript: String? = null, manual: Boolean = false) {
        if (closed || !canReadPage() || !accountVerified() || phase in setOf(ExportRunPhase.Saving, ExportRunPhase.Running)) return
        run++
        requestAuthorized = false
        recoveryMessage = null
        phase = ExportRunPhase.Saving
        status = "Verifying the selected export…"
        saveVerified(page, manual, selectionScript)
    }

    fun stop() {
        if (phase != ExportRunPhase.Running) return
        cancel()
        observe()
    }

    fun cancel() {
        requestUncertain = requestUncertain || submissionMayExist() && !requestReceiptConfirmed
        requestAuthorized = false
        acceptWhenConfirmed = false
        receiptSaveRetry = null
        run++
        readingRun = null
        applying = false
        awaitingReadySnapshot = false
        work.cancelChildren()
        main.removeCallbacks(poll)
        outcome = ImportOutcome.Stopped
        review("Export setup stopped. Check the provider’s existing exports before starting again.")
    }

    fun continueRequest() {
        if (!canContinueRequest || !canReadPage() || !accountVerified()) return
        resumableStep = false
        rejectedNavigation = null
        phase = ExportRunPhase.Running
        status = "Checking the next export step…"
        observe()
    }

    fun continueImport() = importReady()

    fun manualDownload(page: PageSnapshot) {
        if (!accountVerified()) return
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
            saveVerified(page, manualPage != null)

        }
        val boundPage = if (manualPage == null && canResumeImport()) boundReadyPage() else null
        if (boundPage != null) {
            awaitingReadySnapshot = false
            saveVerified(boundPage, manual = false)
        } else if (manualPage != null) verified(manualPage) else snapshot(onPage = ::verified)
    }

    /** The coarse step a ready import reached, for diagnostics: account, then import. */
    private var importStage = "account"

    private fun saveVerified(page: PageSnapshot, manual: Boolean, selectionScript: String? = null) {
        lastImportIssue = null
        outcome = null
        authorizeDownload()
        wizardScope.launch {
            try {
                importStage = "account"
                if (!accountVerified()) throw ReadyArchiveFailure("account")
                beforeImport()
                if (!accountVerified()) throw ReadyArchiveFailure("account")
                importStage = "import"
                val result = if (selectionScript == null) saveReady(page, manual)
                else coroutineScope {
                    val importing = async(start = CoroutineStart.UNDISPATCHED) { saveReady(page, true) }
                    val selection = web.evaluateProviderPage(selectionScript)
                    if (selection != "true" && selection != "null") {
                        importing.cancelAndJoin()
                        throw ReadyArchiveFailure("page")
                    }
                    importing.await()
                }
                phase = ExportRunPhase.Waiting
                uncertainHandoff = false
                recoveryMessage = null
                status = if (result == ImportOutcome.Queued) {
                    "All remaining archive files are queued. You can close this browser while mux imports them."
                } else "The selected export was imported."
                outcome = result
                if (result == ImportOutcome.Imported) {
                    onImported()
                    observe()
                }
            } catch (error: CancellationException) { throw error }
            catch (failure: ReadyArchiveFailure) {
                lastImportIssue = failure.issue
                // A missing file handoff waits for the user's next file tap; it is not an outcome.
                outcome = ImportOutcome.Failed.takeIf { failure.issue != "link_timeout" }
                uncertainHandoff = failure.issue == "link_timeout"
                phase = if (failure.issue == "link_timeout") ExportRunPhase.AwaitDownload else ExportRunPhase.ImportReady
                status = failure.guidance ?: if (failure.issue == "link_timeout") downloadNeeded else providerImportProblem(failure.issue)
                recoveryMessage = status
                providerExportLog(guide.network, "ready import stopped ${failure.issue}")
            } catch (error: Exception) {
                // Log only the stage and exception class; messages can contain provider data.
                val issue = unexpectedImportIssue(error)
                providerExportLog(guide.network, "ready import stopped $issue " +
                    "stage=$importStage error=${error.javaClass.simpleName}")
                lastImportIssue = issue
                outcome = ImportOutcome.Failed
                phase = ExportRunPhase.ImportReady
                status = providerImportProblem(issue)
                recoveryMessage = status
            } finally {
                onImportFinished()
            }
        }
    }

    fun acceptRequest() {
        val retry = receiptSaveRetry
        if ((!requestAuthorized && !canRetryConfirmedRequestSave) || !submissionMayExist() || !canReadPage() ||
            !accountVerified() || providerPrompt() != ProviderActionPrompt.None || phase != ExportRunPhase.AcceptRequest) return
        receiptSaveRetry = null
        val expectedNavigation = pageNavigation()
        run++
        phase = ExportRunPhase.Saving
        status = "Saving export setup…"
        snapshot { page ->
            val step = page?.let(::providerStep) as? GuidedExportStep.AwaitArchive
            val freshReady = if (page != null && guide == AccountExportGuide.LinkedIn)
                (linkedInArchiveAction(page, Instant.now()) as? LinkedInArchiveAction.Ready)?.archiveKey
                    ?.let { it != requestStartArchiveKey } == true else false
            val sameConfirmedReceipt = retry == null || page != null && when (guide) {
                AccountExportGuide.LinkedIn -> retry.page == page
                else -> sameMetaRequestedReceipt(guide, accountName, retry.page, page)
            }
            if (page == null || !accountVerified() || step == null || step.ready && !freshReady ||
                !freshReceipt(page, freshReady) || !sameConfirmedReceipt) {
                diagnose(ProviderExportDetectorStage.Receipt, ProviderExportDetectorResult.Rejected)
                requestAuthorized = false
                requestUncertain = true
                recoveryMessage = "Check the existing exports for this request. Mux couldn’t verify the receipt again."
                review(requireNotNull(recoveryMessage))
                observe()
                return@snapshot
            }
            wizardScope.launch {
                try {
                    saveAcceptance(page, submittedMetaScope)
                    requestAuthorized = false
                    requestReceiptConfirmed = true
                    requestUncertain = false
                    diagnose(ProviderExportDetectorStage.Receipt, ProviderExportDetectorResult.Saved)
                    phase = ExportRunPhase.Waiting
                    status = "${guide.provider} is preparing your export. Mux will check back."
                    onAccepted()
                    observe()
                } catch (error: CancellationException) {
                    throw error
                } catch (_: Exception) {
                    diagnose(ProviderExportDetectorStage.Receipt, ProviderExportDetectorResult.SaveFailed)
                    requestAuthorized = false
                    requestUncertain = true
                    if (accountVerified() && expectedNavigation == pageNavigation()) {
                        receiptSaveRetry = ReceiptSaveRetry(expectedNavigation, page)
                        phase = ExportRunPhase.AcceptRequest
                        status = "The provider confirmed the request. Retry saving its receipt."
                        recoveryMessage = status
                    } else {
                        recoveryMessage = "The provider confirmed the request, but Mux couldn’t save it. Check the existing exports."
                        review(requireNotNull(recoveryMessage))
                    }
                    observe()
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
            wizardScope.launch {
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
        wizardScope.launch {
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
        if (closed || phase == ExportRunPhase.Saving || readingRun == run || applying) return
        val prompt = if (requestAuthorized) providerPrompt() else ProviderActionPrompt.None
        phaseWait?.observeProviderPrompt(SystemClock.elapsedRealtime(), prompt != ProviderActionPrompt.None)
        if (prompt != ProviderActionPrompt.None) {
            waitForChange()
            if (requestAuthorized) status = when (prompt) {
                ProviderActionPrompt.Password -> "Complete the password prompt on the provider page."
                ProviderActionPrompt.Security -> "Complete the security check on the provider page."
                ProviderActionPrompt.None -> status
            }
            schedule()
            return
        }
        if (!canReadPage()) {
            if (requestAuthorized) {
                waitForChange()
                schedule()
            }
            return
        }
        if (requestAuthorized && phaseWait?.expired(SystemClock.elapsedRealtime()) == true) {
            waitForChange()
            return
        }
        if (requestAuthorized && !accountVerified()) {
            // A page transition or cookie refresh can temporarily invalidate the browser's proof.
            // Its account verifier must confirm the same linked account again before any click.
            waitForChange(ProviderExportDetectorStage.Account)
            schedule()
            return
        }
        if (!policy.acceptsSetup(web.url.orEmpty())) {
            profileChoiceVisible = false
            if (phase == ExportRunPhase.Running) waitForChange()
            else {
                phase = ExportRunPhase.SignIn
                status = "Waiting for sign-in"
            }
            schedule()
            return
        }
        val expectedRun = run
        readingRun = expectedRun
        snapshot(onDone = {
            if (readingRun == expectedRun) readingRun = null
            if (expectedRun == run) schedule()
        }) { page ->
            if (page == null) {
                profileChoiceVisible = false
                if (requestAuthorized && phase == ExportRunPhase.Running) waitForChange()
                schedule()
                return@snapshot
            }
            profileChoiceVisible = guide == AccountExportGuide.Facebook && isFacebookExportProfileChooser(page)
            val maySelectProfile = !requestAuthorized && outcome != ImportOutcome.Stopped && !requestUncertain
            if (maySelectProfile && guide != AccountExportGuide.LinkedIn && accountVerified()) {
                metaVerifiedProfileSelection(guide, accountName, page)?.let { selectProfile(page, it) }
            }
            if (!requestAuthorized) {
                if (recoveryMessage != null) status = recoveryMessage!!
                else {
                    val step = providerStep(page)
                    phase = if ((step as? GuidedExportStep.AwaitArchive)?.ready == true) ExportRunPhase.ImportReady else ExportRunPhase.Review
                    status = when {
                        step is GuidedExportStep.AwaitArchive && !step.ready -> "The provider is preparing an export."
                        step is GuidedExportStep.AwaitArchive -> "Choose Ingest for the exact export in the list."
                        profileChoiceVisible -> FACEBOOK_PROFILE_SELECTION_GUIDANCE
                        else -> "Choose an existing export to import, or open Create export to start a new request."
                    }
                }
                schedule()
                return@snapshot
            }
            val ready = metaReadyArchive(guide, accountName, page) != null
            if (!ready && !profileChoiceVisible && phase != ExportRunPhase.Running &&
                submittedMetaScope == null && canReconnect()) {
                phase = ExportRunPhase.Reconnect
                status = "Use this sign-in to reconnect monthly exports."
                schedule()
                return@snapshot
            }
            val step = providerStep(page)
            when (step) {
                GuidedExportStep.SignIn -> if (phase == ExportRunPhase.Running) waitForChange() else {
                    phase = ExportRunPhase.SignIn
                    status = "Waiting for sign-in"
                }
                is GuidedExportStep.Review -> {
                    val stage = if (submissionMayExist()) ProviderExportDetectorStage.Receipt
                        else reviewStage(page).takeUnless { it == ProviderExportDetectorStage.Other } ?: waitingStage
                    if (step.canApproveAllInformation) {
                        requestAuthorized = false
                        review("Return to exports to choose the information you want to export.")
                    } else waitForChange(stage)
                }
                is GuidedExportStep.SetDates -> waitForChange(ProviderExportDetectorStage.Dates)
                is GuidedExportStep.AwaitArchive -> {
                    val freshReady = guide == AccountExportGuide.LinkedIn &&
                        (page.let { linkedInArchiveAction(it, Instant.now()) } as? LinkedInArchiveAction.Ready)
                            ?.archiveKey?.let { it != requestStartArchiveKey } == true
                    if (submissionMayExist() && (!step.ready || freshReady) && freshReceipt(page, freshReady)) {
                        phase = ExportRunPhase.AcceptRequest
                        if (acceptWhenConfirmed) {
                            diagnose(ProviderExportDetectorStage.Receipt, ProviderExportDetectorResult.Matched)
                            acceptWhenConfirmed = false
                            acceptRequest()
                            return@snapshot
                        }
                    } else waitForChange(if (submissionMayExist()) ProviderExportDetectorStage.Receipt else waitingStage)
                }
                is GuidedExportStep.Click -> {
                    if (phase == ExportRunPhase.Running) apply(page, step)
                }
            }
            schedule()
        }
    }

    private fun providerStep(page: PageSnapshot): GuidedExportStep {
        if (guide == AccountExportGuide.LinkedIn) return linkedInStep(page)
        if (guide == AccountExportGuide.Facebook && isFacebookExportProfileChooser(page)) {
            return metaGuidedExportStep(guide, accountName, page, allowAllInformation)
        }
        if (requestAuthorized && !submissionMayExist()) (metaNewExportRequest(page) ?: providerFallbackRequest(guide, page))?.let { control ->
            return GuidedExportStep.Click("meta-open-new-request", "Opening the provider’s new export form",
                AccountExportOption(control, setOf("Export your information")))
        }
        return if (metaReadyArchive(guide, accountName, page) != null)
            GuidedExportStep.AwaitArchive("Choose Ingest for this export in the list.", ready = true)
        else if (containsMetaReadyDownloads(page))
            GuidedExportStep.Review("A ready export is shown, but Mux couldn’t verify it for this account.")
        else metaGuidedExportStep(guide, accountName, page, allowAllInformation)
    }

    private fun submissionMayExist(): Boolean = if (guide == AccountExportGuide.LinkedIn) submitted.isNotEmpty()
        else "meta-submit" in submitted

    private fun freshReceipt(page: PageSnapshot, freshReady: Boolean): Boolean = when (guide) {
        AccountExportGuide.Facebook -> isNewFacebookExportReceipt(accountName, page, requestStartMetaReceipt)
        AccountExportGuide.Instagram -> metaRequestedDate(guide, accountName, page)
            ?.let { receipt -> requestStartMetaReceipt?.let { receipt.isAfter(it) } ?: true } == true
        AccountExportGuide.LinkedIn -> freshReady || linkedInArchiveAction(page, Instant.now()) == LinkedInArchiveAction.Pending
    }

    private fun linkedInStep(page: PageSnapshot): GuidedExportStep {
        if (!hasLinkedInBrowserSession()) return GuidedExportStep.SignIn
        if (requestAuthorized && !submissionMayExist()) linkedInReplacementRequest(page)?.let { control ->
            val listing = scanProviderExports(guide, accountName, page)
            val key = listing.requestKey ?: return GuidedExportStep.Review("The replacement export couldn’t be identified. Check the provider page.")
            return GuidedExportStep.Click("linkedin-replace:$key", "Opening a replacement export request",
                AccountExportOption(control, emptySet()), submit = true)
        }
        when (val action = linkedInArchiveAction(page, Instant.now())) {
            is LinkedInArchiveAction.Ready -> return GuidedExportStep.AwaitArchive(
                if (action.partial) "The first LinkedIn archive is ready."
                else "Ready to import.", ready = true,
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
            val key = if (linkedInReplacementActivated) "linkedin-replacement-larger" else "linkedin-larger"
            return GuidedExportStep.Click(key, "Selecting the larger archive", it)
        }
        linkedInRequestOption(page)?.let {
            val key = if (linkedInReplacementActivated) "linkedin-replacement:${requestStartArchiveKey}:submit"
                else "linkedin-first:submit"
            if (accountName.isNotBlank()) return GuidedExportStep.Click(key, "Requesting the archive", it, submit = true)
        }
        return GuidedExportStep.Review("Review and complete the archive request on LinkedIn.")
    }

    private fun snapshot(onDone: () -> Unit = {}, onPage: (PageSnapshot?) -> Unit) {
        val expectedRun = run
        val expectedNavigation = pageNavigation()
        wizardScope.launch {
            try {
                val raw = try { web.evaluateProviderPage(ExportBrowser.snapshotScript(policy)) }
                catch (error: CancellationException) { throw error }
                catch (_: Exception) { "null" }
                if (!valid(expectedRun, expectedNavigation)) {
                    if (!closed && expectedRun == run && phase == ExportRunPhase.Saving) onPage(null)
                    return@launch
                }
                onPage(decodeAccountExportPage(raw))
            } finally {
                onDone()
            }
        }
    }

    private var profileSelectedAt: Int? = null
    private var profileSelectingAt: Int? = null
    private var rejectedProfilePage: PageSnapshot? = null

    /** Selects the verified profile once per page navigation. Never submits. */
    private fun selectProfile(page: PageSnapshot, step: GuidedExportStep.Click) {
        val navigation = pageNavigation()
        val expectedRun = run
        if (profileSelectedAt == navigation || profileSelectingAt == navigation || rejectedProfilePage == page) return
        profileSelectingAt = navigation
        val script = ExportBrowser.clickScript(policy, page, step.option.control, step.option.requiredLines, allowSubmit = false)
        wizardScope.launch {
            try {
                if (!valid(expectedRun, navigation) || !accountVerified()) return@launch
                val result = web.evaluateProviderPage(script)
                if (!valid(expectedRun, navigation)) return@launch
                diagnose(ProviderExportDetectorStage.Profile, detectorActionResult(result))
                if (result == "true" || result == "null") profileSelectedAt = navigation
                else rejectedProfilePage = page
                android.util.Log.i("MuxProviderExport", "${guide.network} verified profile " + if (result == "true") "selected" else "not_selected")
            } finally {
                if (profileSelectingAt == navigation) profileSelectingAt = null
            }
        }
    }

    private fun apply(page: PageSnapshot, step: GuidedExportStep.Click) {
        if (!requestAuthorized || applying) return
        val exactLinkedInReplacementForm = linkedInReplacementActivated && !requestUncertain &&
            submitted.size == 1 && (step.key == "linkedin-replacement-larger" ||
                step.key == "linkedin-replacement:${requestStartArchiveKey}:submit")
        if (submissionMayExist() && !exactLinkedInReplacementForm) {
            waitForChange(ProviderExportDetectorStage.Receipt)
            return
        }
        val seen = if (step.submit) submitted else chosen
        val detector = detectorStage(step.key)
        if (rejectedNavigation == (step.key to page) || step.key in seen) {
            waitForChange()
            return
        }
        val expectedRun = run
        val expectedNavigation = pageNavigation()
        val option = step.option
        fun mayClick() = valid(expectedRun, expectedNavigation) && phase == ExportRunPhase.Running &&
            requestAuthorized && accountVerified() && providerPrompt() == ProviderActionPrompt.None &&
            phaseWait?.expired(SystemClock.elapsedRealtime()) == false

        applying = true
        status = step.label
        diagnose(detector, ProviderExportDetectorResult.Matched)
        wizardScope.launch {
            try {
                if (!mayClick()) return@launch
                if (step.submit) {
                    val sameAccount = try { verifyRequestAccount() }
                    catch (error: CancellationException) { throw error }
                    catch (_: Exception) { false }
                    if (!sameAccount || !accountVerified()) {
                        if (expectedRun == run) {
                            requestAuthorized = false
                            review("The provider account changed. Sign in with the linked account before exporting.")
                        }
                        return@launch
                    }
                    if (!mayClick()) return@launch
                    if (guide == AccountExportGuide.LinkedIn) {
                        val claimed = try { claimRequest(step.key) }
                        catch (error: CancellationException) { throw error }
                        catch (_: Exception) { false }
                        if (!valid(expectedRun, expectedNavigation)) return@launch
                        if (!claimed) {
                            requestAuthorized = false
                            review("Check LinkedIn for the existing request before trying again.")
                            return@launch
                        }
                    }
                }
                if (!mayClick() || !seen.add(step.key)) return@launch
                if (step.metaAllInformation != null) submittedMetaScope = step.metaAllInformation
                val script = if (step.submit && guide == AccountExportGuide.LinkedIn) {
                    linkedInExactPageClickScript(page, option.control, allowSubmit = true, requiredControl = option.requiredControl)
                } else ExportBrowser.clickScript(policy, page, option.control, option.requiredLines,
                    allowSubmit = step.submit, requireNoDialog = step.requireNoDialog, requiredControl = option.requiredControl,
                    exactPage = step.submit || option.exactPage, requiredDates = option.requiredDates,
                    requiredChoices = option.requiredChoices)
                val result = web.evaluateProviderPage(script)
                if (closed || expectedRun != run) return@launch
                diagnose(detector, detectorActionResult(result))
                when (result) {
                    "true" -> {
                        if (step.key.startsWith("linkedin-replace:") && requestStartArchiveKey != null) {
                            linkedInReplacementActivated = true
                        }
                        phaseWait?.activated(SystemClock.elapsedRealtime())
                        waitingStage = when {
                            step.submit -> ProviderExportDetectorStage.Receipt
                            guide != AccountExportGuide.LinkedIn && detector == ProviderExportDetectorStage.Create ->
                                ProviderExportDetectorStage.Profile
                            detector == ProviderExportDetectorStage.Profile -> ProviderExportDetectorStage.Destination
                            else -> detector
                        }
                    }
                    "null" -> {
                        // An uncertain activation can advance only by evidence from the next page.
                        // In either case the same click key remains consumed.
                        if (step.submit) requestUncertain = true
                        waitForChange(if (step.submit) ProviderExportDetectorStage.Receipt else detector)
                    }
                    else -> if (step.submit) {
                        requestUncertain = true
                        requestAuthorized = false
                        val guidance = "Mux couldn’t confirm the request. Check the provider’s existing exports."
                        recoveryMessage = guidance
                        review(guidance)
                    } else {
                        seen.remove(step.key)
                        rejectedNavigation = step.key to page
                        waitForChange(detector)
                    }
                }
            } finally {
                if (expectedRun == run) {
                    applying = false
                    schedule()
                }
            }
        }
    }

    private fun valid(expectedRun: Int, expectedNavigation: Int): Boolean =
        !closed && canReadPage() && expectedRun == run && expectedNavigation == pageNavigation()

    private fun waitForChange(stage: ProviderExportDetectorStage = waitingStage) {
        waitingStage = stage
        val elapsed = SystemClock.elapsedRealtime()
        if (phaseWait?.expired(elapsed) == true) {
            requestUncertain = requestUncertain || submissionMayExist()
            requestAuthorized = false
            diagnose(stage, ProviderExportDetectorResult.NeedsReview)
            val guidance = when {
                requestUncertain -> "Mux couldn’t confirm the export. Check the provider’s existing exports."
                profileChoiceVisible -> FACEBOOK_PROFILE_SELECTION_GUIDANCE
                else -> "The provider didn’t show the verified export step. Return to exports to check the page."
            }
            recoveryMessage = guidance
            review(guidance)
        } else status = providerExportWaitingText(guide, stage)
    }

    private fun review(message: String) {
        resumableStep = false
        phase = ExportRunPhase.Review
        status = message
    }

    fun close() {
        closed = true
        work.cancel()
        busy?.release()
        busy = null
        run++
        main.removeCallbacks(poll)
    }
}

internal fun pausedExportInstruction(step: GuidedExportStep.Click): String = when {
    step.key == "meta-profile" -> "Choose Continue export to select the verified profile."
    step.key == "meta-device" -> "Choose Continue export to select Export to device."
    step.submit -> "Choose Continue export to request the export with the verified settings."
    else -> "Choose Continue export to resume setup."
}

private fun detectorStage(key: String): ProviderExportDetectorStage {
    val step = key.substringBefore(':')
    return when (step) {
        "meta-create", "meta-open-new-request" -> ProviderExportDetectorStage.Create
        "meta-profile" -> ProviderExportDetectorStage.Profile
        "meta-device" -> ProviderExportDetectorStage.Destination
        "meta-open-format", "meta-json", "meta-save-json" -> ProviderExportDetectorStage.Format
        "meta-open-date", "meta-date", "meta-save-date", "meta-custom-date", "meta-edit-custom-date",
        "meta-save-custom-date", "meta-save-date-editor" -> ProviderExportDetectorStage.Dates
        "meta-open-information", "meta-select-information", "meta-save-information", "meta-clear-information" ->
            ProviderExportDetectorStage.Information
        "meta-submit" -> ProviderExportDetectorStage.Review
        else -> ProviderExportDetectorStage.Other
    }
}

private fun detectorActionResult(raw: String?): ProviderExportDetectorResult = when (raw) {
    "true" -> ProviderExportDetectorResult.Activated
    "null", null -> ProviderExportDetectorResult.Uncertain
    else -> ProviderExportDetectorResult.Rejected
}

private fun reviewStage(page: PageSnapshot): ProviderExportDetectorStage {
    val headings = page.text.lineSequence().map(String::trim).toSet()
    return when {
        isFacebookExportProfileChooser(page) || "Choose a profile" in headings -> ProviderExportDetectorStage.Profile
        "Choose where to export" in headings -> ProviderExportDetectorStage.Destination
        "Choose specific info to export" in headings -> ProviderExportDetectorStage.Information
        "Format" in headings -> ProviderExportDetectorStage.Format
        "Date range" in headings -> ProviderExportDetectorStage.Dates
        "Confirm your export" in headings -> ProviderExportDetectorStage.Review
        else -> ProviderExportDetectorStage.Other
    }
}

internal fun decodeAccountExportPage(raw: String?): PageSnapshot? = runCatching {
    val text = (Json.parseToJsonElement(raw.orEmpty()) as JsonPrimitive).content
    MostJson.decodeFromString(PageSnapshot.serializer(), text)
}.getOrNull()

/** Classifies an exception that escaped a ready import into a fixed, user-explained issue. */
internal fun unexpectedImportIssue(error: Throwable): String = when (error) {
    is java.io.IOException -> "download"
    is CoreError -> "save"
    else -> "unexpected"
}
