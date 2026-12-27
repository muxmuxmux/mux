package io.most.app

import io.most.shared.PageControl
import io.most.shared.PageSnapshot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ProviderExportSelectionTest {
    private val ready = ProviderExportEntry(
        key = "fictional-export",
        providerDate = "Dec 14, 2026",
        state = ProviderExportState.Ready,
        control = PageControl(1, "button", "Download"),
        sourcePage = PageSnapshot(),
        scopedPage = PageSnapshot(),
        cardText = "",
        section = "Available downloads",
        semantic = "fictional-ready",
        documentSignature = "fictional-current-list",
    )

    @Test
    fun browserBarShowsOnlyUniqueVerifiedCurrentArchives() {
        val second = ready.copy(key = "second-export")
        val listing = ProviderExportListing(ProviderExportState.Ready, listOf(
            ready,
            second,
            ready.copy(key = "old", state = ProviderExportState.Unavailable),
            ready.copy(key = "waiting", state = ProviderExportState.Processing),
            ready.copy(key = "unconfirmed", documentSignature = ""),
            ready.copy(key = "disabled", control = ready.control!!.copy(disabled = true)),
            ready.copy(key = "duplicate"),
            ready.copy(key = "duplicate", documentSignature = "older-page"),
        ))
        assertEquals(listOf(ready, second), listing.verifiedReadyArchives())
        assertTrue(listing.copy(state = ProviderExportState.Ambiguous).verifiedReadyArchives().isEmpty())
    }

    @Test
    fun importTapRequiresTheSameArchiveAndDocument() {
        val listing = ProviderExportListing(ProviderExportState.Ready, listOf(ready))
        assertEquals(ready, listing.currentImportSelection(ready))
        assertNull(listing.currentImportSelection(ready.copy(documentSignature = "changed-page")))
        assertNull(listing.currentImportSelection(ready.copy(key = "another-row")))
        assertNull(listing.copy(entries = listOf(ready, ready)).currentImportSelection(ready))
    }

    @Test
    fun waitingRequestKeepsReadyImportsAvailableWithoutAnotherRequest() {
        val listing = ProviderExportListing(ProviderExportState.Ready, listOf(
            ready, ready.copy(key = "preparing", state = ProviderExportState.Processing),
        ))
        assertTrue(listing.hasPendingRequest)
        assertEquals(listOf(ready), listing.verifiedReadyArchives())
        assertFalse(listing.copy(entries = listOf(ready)).hasPendingRequest)
    }
}
