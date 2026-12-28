package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ProviderImportEntryTest {
    @Test
    fun normalEntriesAlwaysInspectExistingExports() {
        val statuses = listOf(
            FileImportStatus(),
            FileImportStatus(exportState = "connected"),
            FileImportStatus(exportState = "waiting"),
            FileImportStatus(exportState = "complete", at = 42),
            FileImportStatus(exportIssue = "sign_in"),
            FileImportStatus(exportIssue = "error", exportDetail = "provider_error"),
            FileImportStatus(exportIssue = "error", exportDetail = "expired"),
            FileImportStatus(exportDetail = "reading"),
        )
        for (status in statuses) assertEquals(AccountExportMode.Check, providerImportEntryMode(status))
    }

    @Test
    fun passwordReturnReusesPendingProviderBrowser() {
        assertEquals(AccountExportMode.Resume,
            providerImportEntryMode(FileImportStatus(exportIssue = "reauth_required")))
    }

    @Test
    fun directBrowserUsesOnlyTheExactLinkedProviderOwner() {
        val linked = Account(id = "linkedin:fixture", network = "linkedin")
        assertEquals(AccountExportGuide.LinkedIn, linkedProviderExportGuide(linked, "linkedin"))
        assertEquals(AccountExportGuide.Facebook, linkedProviderExportGuide(linked.copy(network = "messenger"), "messenger"))
        assertEquals(AccountExportGuide.Instagram, linkedProviderExportGuide(linked.copy(network = "instagram"), "instagram"))
        assertNull(linkedProviderExportGuide(linked, "instagram"))
        assertNull(linkedProviderExportGuide(linked.copy(importedPlaceholder = true), "linkedin"))
        assertNull(linkedProviderExportGuide(linked.copy(peerDeviceId = "fixture-peer"), "linkedin"))
    }

    @Test
    fun aSingleEligibleImportAccountIsUsedWithoutAPicker() {
        val alice = Account(id = "instagram:alice", network = "instagram")
        val bob = Account(id = "instagram:bob", network = "instagram")
        assertEquals(alice, chosenImportAccount(listOf(alice), null))
        assertEquals(null, chosenImportAccount(listOf(alice, bob), null))
        assertEquals(bob, chosenImportAccount(listOf(alice, bob), bob.id))
        assertEquals(null, chosenImportAccount(emptyList(), null))
        // A stale choice from another profile does not override the only eligible account.
        assertEquals(alice, chosenImportAccount(listOf(alice), "instagram:carol"))
    }
}
