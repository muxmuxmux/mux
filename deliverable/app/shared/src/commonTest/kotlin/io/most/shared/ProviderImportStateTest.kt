package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class ProviderImportStateTest {
    @Test
    fun partialCollectionRetainsFileProgressAndNeverOffersAnotherExportRequest() {
        val entry = MostJson.decodeFromString<ProviderArchiveEntry>(
            """{"key":"fixture-collection","state":"partial","part_count":7,"completed_parts":1,"imported_at":0}""")
        val status = FileImportStatus(exportState = "waiting", people = 3)
        assertEquals("Partial · 1 of 7 files verified", providerArchiveLabel(entry, status))
        assertEquals(ProviderImportAction.ImportReady, providerImportAction(status, listOf(entry)))
        assertEquals(ProviderImportAction.Retry, providerImportAction(status.copy(exportIssue = "error"), listOf(entry)))
    }

    @Test
    fun readyAndPendingExportsPreventAnotherRequest() {
        val status = FileImportStatus(exportState = "waiting")
        val expired = ProviderArchiveEntry("old", "expired")
        val ready = ProviderArchiveEntry("available", "ready")
        val pending = ProviderArchiveEntry("requested", "pending")
        assertEquals(ProviderImportAction.ImportReady, providerImportAction(status, listOf(expired, pending, ready)))
        assertEquals(ProviderImportAction.Check, providerImportAction(status, listOf(expired, pending)))
        assertEquals(ProviderImportAction.Request, providerImportAction(status, listOf(expired)))
    }

    @Test
    fun firstSignInAndProviderConfirmationUseSeparateBrowserActions() {
        assertEquals(ProviderImportAction.Check, providerImportAction(FileImportStatus(), null))
        assertEquals(ProviderImportAction.SignIn, providerImportAction(FileImportStatus(), emptyList()))
        val waiting = FileImportStatus(exportState = "waiting", exportIssue = "reauth_required", exportArchiveKey = "selected")
        val selected = ProviderArchiveEntry("selected", "ready")
        val another = ProviderArchiveEntry("another", "ready")
        assertEquals(ProviderImportAction.ConfirmPassword, providerImportAction(waiting, listOf(selected, another)))
        assertEquals("Ready · Waiting for password confirmation", providerArchiveLabel(selected, waiting))
        assertEquals("Ready", providerArchiveLabel(another, waiting))
    }

    @Test
    fun onlyDurableReceiptsShowImportedAndKeepProviderDatesOptional() {
        val history = MostJson.decodeFromString<List<ProviderArchiveEntry>>(
            """[{"key":"selected","state":"ready","ready":"Nov 20","imported_at":1764000000000,"messages":20}]""")
        val archive = history.single()
        assertEquals("Nov 20", archive.ready)
        assertNull(archive.expires)
        assertEquals("Imported", providerArchiveLabel(archive, FileImportStatus(exportState = "complete")))
        assertNull(FileImportStatus(exportState = "complete").progressLabel())
        assertEquals(ProviderImportAction.Retry, providerImportAction(FileImportStatus(exportIssue = "error"),
            listOf(archive.copy(importedAt = 0L))))
    }
}
