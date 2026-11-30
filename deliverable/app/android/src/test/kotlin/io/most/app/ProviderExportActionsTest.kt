package io.most.app

import org.junit.Assert.*
import org.junit.Test

class ProviderExportActionsTest {
    private val verified = ProviderActionContext(account = ProviderActionAccount.Verified, listingState = ProviderExportState.Ready)
    private fun row(
        state: ProviderExportState = ProviderExportState.Ready,
        receipt: ProviderActionReceipt? = null,
        context: ProviderActionContext = verified,
        canResume: Boolean = false,
        hasControl: Boolean = true,
    ) = providerExportRowPresentation("export-a", state, receipt, canResume = canResume,
        hasImportControl = hasControl, context = context)

    @Test fun availabilityAndLocalImportAreIndependentAndReadyRowsKeepActions() {
        val fresh = row()
        assertEquals("Ready", fresh.availability)
        assertEquals("Not yet imported", fresh.localLabel)
        assertEquals("Import", fresh.action!!.label)
        assertTrue(fresh.action.enabled)
        val imported = row(receipt = ProviderActionReceipt(imported = true))
        assertEquals("Ready", imported.availability)
        assertEquals("Imported", imported.localLabel)
        assertEquals("Re-import", imported.action!!.label)
        assertTrue(imported.action.enabled)
    }

    @Test fun partialUsesContinueOnlyForTheExactResumablePickupAndKeepsProgressHonest() {
        val receipt = ProviderActionReceipt(partial = true, completedFiles = 2, totalFiles = 7)
        val detached = row(receipt = receipt)
        assertEquals(ProviderLocalImport.Partial, detached.localState)
        assertEquals("2 of 7 files verified", detached.progressLabel)
        assertEquals("Import", detached.action!!.label)
        val bound = row(receipt = receipt, canResume = true, hasControl = false)
        assertEquals("Continue", bound.action!!.label)
        assertTrue(bound.action.enabled)
        val zero = row(receipt = receipt.copy(completedFiles = 0))
        assertEquals("Not yet imported", zero.localLabel)
        assertEquals("0 of 7 files verified", zero.progressLabel)
        assertEquals("Import", zero.action!!.label)
        assertEquals("Import", row(canResume = true).action!!.label)
    }

    @Test fun incompleteBoundReimportCanContinueWithoutErasingTheOriginalImportedReceipt() {
        val presentation = providerExportRowPresentation("export-a", ProviderExportState.Ready,
            receipt = ProviderActionReceipt(imported = true, completedFiles = 7, totalFiles = 7),
            activeReimportCanContinue = true, activeProgress = ProviderActionProgress(2, 7),
            hasImportControl = false, context = verified.copy(pinnedExportKey = "export-a"))
        assertEquals("Imported", presentation.localLabel)
        assertEquals("Current attempt · 2 of 7 files verified", presentation.progressLabel)
        assertEquals("Continue", presentation.action!!.label)
        assertTrue(presentation.action.enabled)
        assertEquals("Re-import", row(receipt = ProviderActionReceipt(imported = true), canResume = true).action!!.label)
    }

    @Test fun processingAndUnavailableNeverGainImportActionsFromAnyReceipt() {
        for (state in listOf(ProviderExportState.Processing, ProviderExportState.Unavailable,
            ProviderExportState.Unknown, ProviderExportState.Ambiguous)) {
            val presentation = row(state, ProviderActionReceipt(imported = true))
            assertEquals("Imported", presentation.localLabel)
            assertNull(presentation.action)
            assertNotNull(presentation.blocker)
            assertTrue(presentation.blocker!!.reason.isNotBlank())
            assertTrue(presentation.blocker.nextActionLabel.isNotBlank())
        }
        assertEquals(ProviderActionBlockerCode.Unavailable, row(ProviderExportState.Unavailable).blocker!!.code)
    }

    @Test fun authenticationAndProviderPromptsExplainTheConcreteNextAction() {
        val cases = listOf(
            verified.copy(account = ProviderActionAccount.SignedOut) to ProviderActionBlockerCode.SignedOut,
            verified.copy(account = ProviderActionAccount.WrongAccount) to ProviderActionBlockerCode.WrongAccount,
            verified.copy(account = ProviderActionAccount.Verifying) to ProviderActionBlockerCode.VerifyingAccount,
            verified.copy(prompt = ProviderActionPrompt.Password, busy = true) to ProviderActionBlockerCode.Password,
            verified.copy(prompt = ProviderActionPrompt.Security, busy = true) to ProviderActionBlockerCode.Security,
        )
        for ((context, code) in cases) {
            val presentation = row(context = context)
            assertFalse(presentation.action!!.enabled)
            assertEquals(code, presentation.action.blocker!!.code)
            assertTrue(presentation.blocker!!.reason.isNotBlank())
            assertTrue(presentation.blocker.nextActionLabel.isNotBlank())
            assertEquals(code, providerRequestPresentation(context, true).blocker!!.code)
        }
        val waitingForPassword = row(context = verified.copy(account = ProviderActionAccount.Verifying,
            prompt = ProviderActionPrompt.Password, busy = true))
        assertEquals(ProviderActionBlockerCode.Password, waitingForPassword.blocker!!.code)
    }

    @Test fun activeAndPinnedOperationsStaySeparateFromParserAndControlFailures() {
        assertEquals(ProviderActionBlockerCode.Busy, row(context = verified.copy(busy = true)).blocker!!.code)
        assertEquals(ProviderActionBlockerCode.PinnedExport,
            row(context = verified.copy(pinnedExportKey = "export-b", busy = true)).blocker!!.code)
        assertTrue(row(context = verified.copy(pinnedExportKey = "export-a")).action!!.enabled)
        assertEquals(ProviderActionBlockerCode.UnknownExportList,
            row(context = verified.copy(listingState = ProviderExportState.Ambiguous)).blocker!!.code)
        assertEquals(ProviderActionBlockerCode.MissingImportControl, row(hasControl = false).blocker!!.code)
    }

    @Test fun requestIsAlwaysPresentedButOnlyVerifiedKnownNavigationCanEnableIt() {
        val enabled = providerRequestPresentation(verified, true)
        assertEquals("Request new export", enabled.label)
        assertTrue(enabled.enabled)
        val missing = providerRequestPresentation(verified, false)
        assertEquals("Request new export", missing.label)
        assertFalse(missing.enabled)
        assertEquals(ProviderActionBlockerCode.MissingRequestControl, missing.blocker!!.code)
        assertEquals(ProviderActionRecovery.ScanOfficialExportPage, missing.blocker.recovery)
        assertFalse(providerRequestPresentation(verified.copy(pinnedExportKey = "export-a"), true).enabled)
        assertEquals(ProviderActionBlockerCode.UnknownExportList,
            providerRequestPresentation(verified.copy(listingState = ProviderExportState.Unknown), true).blocker!!.code)
        assertTrue(providerRequestPresentation(verified.copy(listingState = ProviderExportState.NoExports), true).enabled)
    }
}
