package io.most.app

/** Presentation gates only. Enabled actions still require fresh account/export authorization. */
internal enum class ProviderActionAccount { Verified, SignedOut, WrongAccount, Verifying }
internal enum class ProviderActionPrompt { None, Password, Security }
internal enum class ProviderLocalImport { NotYetImported, Partial, Imported, Unknown }
internal enum class ProviderActionKind { Import, Continue, Reimport, RequestNewExport }
internal enum class ProviderActionRecovery { LoginOnProviderPage, UseLinkedAccount, CompleteProviderPrompt, Wait, ContinueActiveExport, ScanOfficialExportPage }
internal enum class ProviderActionBlockerCode {
    SignedOut, WrongAccount, VerifyingAccount, Password, Security, Busy, PinnedExport,
    Processing, Unavailable, UnknownExportList, NoExports, MissingImportControl, MissingRequestControl, ImportHistory,
}

internal data class ProviderActionBlocker(
    val code: ProviderActionBlockerCode,
    val reason: String,
    val recovery: ProviderActionRecovery,
    val nextActionLabel: String,
)

/** The owner resolves this receipt by its exact authorized binding, never by provider date. */
internal data class ProviderActionReceipt(
    val imported: Boolean = false,
    val partial: Boolean = false,
    val completedFiles: Int = 0,
    val totalFiles: Int = 0,
)

internal data class ProviderActionProgress(val completedFiles: Int, val totalFiles: Int)

internal data class ProviderActionContext(
    val account: ProviderActionAccount = ProviderActionAccount.Verifying,
    val prompt: ProviderActionPrompt = ProviderActionPrompt.None,
    val busy: Boolean = false,
    val pinnedExportKey: String? = null,
    val listingState: ProviderExportState = ProviderExportState.Unknown,
    /** A failed read is unknown history, not proof that this row was never imported. Raw errors are not displayed. */
    val localHistoryIssue: String? = null,
)

internal data class ProviderPresentedAction(
    val kind: ProviderActionKind,
    val label: String,
    val blocker: ProviderActionBlocker? = null,
) {
    val enabled: Boolean get() = blocker == null
}

internal data class ProviderExportRowPresentation(
    val availability: String,
    val localState: ProviderLocalImport,
    val localLabel: String,
    val progressLabel: String?,
    val action: ProviderPresentedAction?,
    val blocker: ProviderActionBlocker?,
)

private fun actionBlocker(
    code: ProviderActionBlockerCode, reason: String, recovery: ProviderActionRecovery, next: String,
) = ProviderActionBlocker(code, reason, recovery, next)

private fun contextBlocker(context: ProviderActionContext, rowKey: String?, requesting: Boolean): ProviderActionBlocker? {
    when (context.account) {
        ProviderActionAccount.SignedOut -> return actionBlocker(ProviderActionBlockerCode.SignedOut,
            "Log in on the provider page to use this import.", ProviderActionRecovery.LoginOnProviderPage, "Log in on provider page")
        ProviderActionAccount.WrongAccount -> return actionBlocker(ProviderActionBlockerCode.WrongAccount,
            "The provider account couldn’t be matched to the linked account. Use the account linked to this import.",
            ProviderActionRecovery.UseLinkedAccount, "Use linked account")
        else -> Unit
    }
    // A password prompt can be the reason account verification or an import is waiting.
    when (context.prompt) {
        ProviderActionPrompt.Password -> return actionBlocker(ProviderActionBlockerCode.Password,
            "Complete the password prompt on the provider page.", ProviderActionRecovery.CompleteProviderPrompt, "Continue on provider page")
        ProviderActionPrompt.Security -> return actionBlocker(ProviderActionBlockerCode.Security,
            "Complete the security check on the provider page.", ProviderActionRecovery.CompleteProviderPrompt, "Continue on provider page")
        ProviderActionPrompt.None -> Unit
    }
    if (context.account == ProviderActionAccount.Verifying) return actionBlocker(ProviderActionBlockerCode.VerifyingAccount,
        "Mux is verifying the exact linked account. Wait for verification to finish.", ProviderActionRecovery.Wait, "Wait for account verification")
    if (context.localHistoryIssue != null) return actionBlocker(ProviderActionBlockerCode.ImportHistory,
        "Saved import history couldn’t be checked. Scan the official export page to check again.",
        ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan")
    if (context.busy) return actionBlocker(ProviderActionBlockerCode.Busy,
        "An import or request is active. Wait for it to finish.", ProviderActionRecovery.Wait, "Wait for active operation")
    if (context.pinnedExportKey != null && (requesting || context.pinnedExportKey != rowKey)) return actionBlocker(
        ProviderActionBlockerCode.PinnedExport, "An export is already active. Continue that export before choosing another.",
        ProviderActionRecovery.ContinueActiveExport, "Continue active export")
    if (context.listingState in setOf(ProviderExportState.Unknown, ProviderExportState.Ambiguous)) return actionBlocker(
        ProviderActionBlockerCode.UnknownExportList, "The export list couldn’t be verified. Open the official export page and scan again.",
        ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan")
    return null
}

/**
 * The provider state and exact-bound receipt remain independent. A receipt never gives a
 * Processing/Unavailable row an import action. [canResume] means this exact partial has a safe
 * resumable pickup; a partial without that proof can only start a fresh bounded Import check.
 * [activeReimportCanContinue] describes a currently bound, incomplete authorized re-import,
 * not merely an old imported receipt. [activeProgress] is displayed separately from that receipt.
 * Re-import is a presentation choice, not a reusable authorization token.
 */
internal fun providerExportRowPresentation(
    rowKey: String,
    providerState: ProviderExportState,
    receipt: ProviderActionReceipt? = null,
    canResume: Boolean = false,
    activeReimportCanContinue: Boolean = false,
    activeProgress: ProviderActionProgress? = null,
    hasImportControl: Boolean = true,
    context: ProviderActionContext = ProviderActionContext(),
): ProviderExportRowPresentation {
    val completed = receipt?.completedFiles ?: 0
    val total = receipt?.totalFiles ?: 0
    val local = when {
        context.localHistoryIssue != null && receipt == null -> ProviderLocalImport.Unknown
        receipt?.imported == true -> ProviderLocalImport.Imported
        completed > 0 || receipt?.partial == true && total == 0 -> ProviderLocalImport.Partial
        else -> ProviderLocalImport.NotYetImported
    }
    val progressCompleted = activeProgress?.completedFiles ?: completed
    val progressTotal = activeProgress?.totalFiles ?: total
    val progress = when {
        progressTotal > 0 && progressCompleted in 0..progressTotal -> "$progressCompleted of $progressTotal files verified"
        progressTotal == 0 && progressCompleted > 0 -> "$progressCompleted files verified"
        else -> null
    }?.let { if (activeProgress != null) "Current attempt · $it" else it }
    val safeContinuation = local == ProviderLocalImport.Partial && canResume ||
        local == ProviderLocalImport.Imported && activeReimportCanContinue
    val localLabel = when (local) {
        ProviderLocalImport.NotYetImported -> "Not yet imported"
        ProviderLocalImport.Partial -> "Partial"
        ProviderLocalImport.Imported -> "Imported"
        ProviderLocalImport.Unknown -> "Import history unavailable"
    }
    val availability = when (providerState) {
        ProviderExportState.NoExports -> "No exports"
        ProviderExportState.Processing -> "Processing"
        ProviderExportState.Ready -> "Ready"
        ProviderExportState.Unavailable -> "Unavailable"
        ProviderExportState.Unknown -> "Unrecognized export"
        ProviderExportState.Ambiguous -> "Ambiguous export"
    }
    val providerBlocker = when (providerState) {
        ProviderExportState.Processing -> actionBlocker(ProviderActionBlockerCode.Processing,
            "The provider is preparing this export. Check the official export page and scan again when it is ready.",
            ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan")
        ProviderExportState.Unavailable -> actionBlocker(ProviderActionBlockerCode.Unavailable,
            "This export is unavailable. Check the official export page and scan again.",
            ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan")
        ProviderExportState.Unknown, ProviderExportState.Ambiguous -> actionBlocker(ProviderActionBlockerCode.UnknownExportList,
            "This export’s details couldn’t be verified. Open the official export page and scan again.",
            ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan")
        ProviderExportState.NoExports -> actionBlocker(ProviderActionBlockerCode.NoExports,
            "No exports are available. Check the official export page or choose Request new export.",
            ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan")
        ProviderExportState.Ready -> null
    }
    val blocker = contextBlocker(context, rowKey, requesting = false) ?: providerBlocker ?:
        if (!hasImportControl && !safeContinuation) actionBlocker(ProviderActionBlockerCode.MissingImportControl,
            "This export’s Download control couldn’t be verified. Open the official export page and scan again.",
            ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan") else null
    val action = if (providerState != ProviderExportState.Ready) null else {
        val kind = when {
            safeContinuation -> ProviderActionKind.Continue
            local == ProviderLocalImport.Imported -> ProviderActionKind.Reimport
            else -> ProviderActionKind.Import
        }
        ProviderPresentedAction(kind, when (kind) {
            ProviderActionKind.Import -> "Import"
            ProviderActionKind.Continue -> "Continue"
            ProviderActionKind.Reimport -> "Re-import"
            ProviderActionKind.RequestNewExport -> error("Row import action")
        }, blocker)
    }
    return ProviderExportRowPresentation(availability, local, localLabel, progress, action, blocker)
}

/** Always render this action outside a collapsible/scrollable row list; confirmation stays with the owner. */
internal fun providerRequestPresentation(
    context: ProviderActionContext,
    hasRequestControl: Boolean,
): ProviderPresentedAction {
    val blocker = contextBlocker(context, rowKey = null, requesting = true) ?: if (!hasRequestControl) actionBlocker(
        ProviderActionBlockerCode.MissingRequestControl,
        "The provider’s new-export control couldn’t be verified. Open the official export page and scan again.",
        ProviderActionRecovery.ScanOfficialExportPage, "Open export page and scan") else null
    return ProviderPresentedAction(ProviderActionKind.RequestNewExport, "Request new export", blocker)
}
