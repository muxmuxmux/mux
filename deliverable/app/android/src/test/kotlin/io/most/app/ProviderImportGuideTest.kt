package io.most.app

import io.most.shared.providerImportProblem
import org.junit.Assert.assertEquals
import org.junit.Test

class ProviderImportGuideTest {
    private val ready = ProviderActionContext(
        account = ProviderActionAccount.Verified,
        listingState = ProviderExportState.Ready,
    )

    @Test
    fun verifiedReadyListYieldsToPasswordAndPinnedFileGuidance() {
        fun guide(context: ProviderActionContext, phase: ExportRunPhase, issue: String? = null) =
            providerImportGuide(context, phase, "Checking the export", "Sign in on the provider page.",
                issue = issue, exportListObserved = true)

        assertEquals(ProviderImportGuide.Exports, guide(ready, ExportRunPhase.ImportReady))
        assertEquals(ProviderImportGuide.Instruction("Enter your password on the provider page."),
            guide(ready.copy(prompt = ProviderActionPrompt.Password, busy = true, pinnedExportKey = "row"), ExportRunPhase.Saving))
        val file = ready.copy(pinnedExportKey = "row", manualFileGuidance = "The provider hasn’t delivered file 1.")
        assertEquals(ProviderImportGuide.Instruction("The provider hasn’t delivered file 1.", ProviderGuideAction.BackToExports),
            guide(file, ExportRunPhase.AwaitDownload, issue = "link_timeout"))
    }

    @Test
    fun terminalRangeFailureHasOneReturnActionEvenWithBoundPartial() {
        val failure = "The provider couldn’t supply the requested parts of this archive"
        val context = ready.copy(pinnedExportKey = "row", manualFileGuidance = "The provider hasn’t delivered file 1.")
        assertEquals(ProviderImportGuide.Instruction(failure, ProviderGuideAction.BackToExports),
            providerImportGuide(context, ExportRunPhase.ImportReady, failure, "Sign in on the provider page.",
                issue = "ranges", exportListObserved = true))
    }

    @Test
    fun instagramHtmlFailureOffersOnlyBackToExports() {
        val issue = "instagram_archive_html"
        val context = ready.copy(pinnedExportKey = "row", manualFileGuidance = "Download file 1")
        assertEquals(
            ProviderImportGuide.Instruction(
                "Instagram returned a webpage instead of the archive",
                ProviderGuideAction.BackToExports,
            ),
            providerImportGuide(context, ExportRunPhase.ImportReady, providerImportProblem(issue),
                "Sign in on the provider page.", issue = issue, exportListObserved = true, mayRecheckFile = true),
        )
    }

    @Test
    fun completedDialogAndHistoryAreSeparateFromVerifiedList() {
        fun guide(context: ProviderActionContext) = providerImportGuide(
            context, ExportRunPhase.Waiting, "Imported", "Sign in", exportListObserved = true)

        assertEquals(ProviderImportGuide.Instruction("Imported. Close Download your files on the provider page."),
            guide(ready.copy(completedFilesDialogOpen = true)))
        assertEquals(ProviderImportGuide.Instruction("Import history couldn’t be checked.", ProviderGuideAction.RetryHistory),
            guide(ready.copy(localHistoryIssue = "failed")))
        assertEquals(ProviderImportGuide.Exports, guide(ready))
    }
}
