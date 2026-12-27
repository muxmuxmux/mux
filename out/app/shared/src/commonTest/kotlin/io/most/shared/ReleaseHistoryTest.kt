package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ReleaseHistoryTest {
    @Test
    fun versionOrderIsNumericAndTheCatalogHasUniqueVersionedNotes() {
        val ordered = history("1.0.9", "1.0.10", "1.10.1", "2.0.0", "1.0.100")
        assertEquals(listOf("2.0.0", "1.10.1", "1.0.100", "1.0.10", "1.0.9"), ordered.entries.map { it.version.label })
        assertNull(ReleaseVersion.parse("1.0.018"))
        assertNull(ReleaseVersion.parse("1.0.99999999999"))
        assertNull(ReleaseVersion.parse("1.0.18-dev"))
        val catalog = muxReleaseHistory.entries
        assertEquals(catalog.size, catalog.distinctBy { it.version }.size)
        assertFalse(catalog.any { it.version.label == "1.0.37" })
        assertTrue(catalog.any { it.version.label == "1.0.41" && !it.archived })
        assertTrue(catalog.all { it.summaries.size <= 3 && it.summaries.all(String::isNotBlank) })
        assertTrue(catalog.all { it.date == null || releaseDateLabel(it.date) != null })
        assertEquals("Dec 18, 2026", releaseDateLabel(catalog.single { it.version.label == "1.0.96" }.date))
        assertEquals("Dec 12, 2026", releaseDateLabel(catalog.single { it.version.label == "1.0.78" }.date))
    }

    @Test
    fun firstOpenAndEmptyContentDoNotDeclareOldReleasesNewOrAdvanceTheMarker() {
        var saved: String? = null
        val progress = ReleaseHistoryProgress(read = { saved }, save = { saved = it })
        val notes = history("1.0.94", "1.0.92")
        assertNull(notes.dividerAfter(progress.readThrough))
        progress.recordDisplayed(history())
        assertNull(saved)
        progress.recordDisplayed(notes)
        assertEquals("1.0.94", saved)
        val reopened = ReleaseHistoryProgress(read = { saved }, save = { saved = it })
        assertNull(notes.dividerAfter(reopened.readThrough))
    }

    @Test
    fun anOpeningKeepsItsPriorBoundaryWhileTheMarkerAdvancesAfterDisplay() {
        var saved: String? = "1.0.93"
        val progress = ReleaseHistoryProgress(read = { saved }, save = { saved = it })
        val openingBoundary = progress.readThrough
        val upgrade = history("1.0.100", "1.0.95", "1.0.93", "1.0.92")
        assertEquals("1.0.95", upgrade.dividerAfter(openingBoundary)?.label)
        progress.recordDisplayed(upgrade)
        assertEquals("1.0.100", saved)
        assertEquals("1.0.95", upgrade.dividerAfter(openingBoundary)?.label)
        assertNull(upgrade.dividerAfter(progress.readThrough))
    }

    @Test
    fun rollbackAndAStaleWindowNeverWriteAnOlderVersion() {
        var saved: String? = "1.0.94"
        val writes = mutableListOf<String>()
        val progress = ReleaseHistoryProgress(read = { saved }, save = {
            saved = it
            writes += it
        })
        val older = history("1.0.93", "1.0.92")
        assertNull(older.dividerAfter(progress.readThrough))
        progress.recordDisplayed(older)
        saved = "1.0.105"
        progress.recordDisplayed(history("1.0.100"))
        assertTrue(writes.isEmpty())
        assertEquals("1.0.105", progress.readThrough)
        progress.recordDisplayed(history("1.0.106"))
        assertEquals(listOf("1.0.106"), writes)
    }

    @Test
    fun aNewDividerFollowsTheLastNewNoteEvenIfThePreviousVersionIsAbsent() {
        val notes = history("1.0.97", "1.0.95", "1.0.92")
        assertEquals("1.0.95", notes.dividerAfter("1.0.94")?.label)
        assertEquals("1.0.92", notes.dividerAfter("1.0.90")?.label)
        assertNull(notes.dividerAfter("1.0.97"))
        assertNull(notes.dividerAfter(null))
        assertNull(notes.dividerAfter("damaged marker"))
    }

    @Test
    fun calendarDatesAreStableAndAbsentDatesStayEmpty() {
        assertEquals("Feb 29, 2024", releaseDateLabel("2024-02-29"))
        assertNull(releaseDateLabel("2026-02-29"))
        assertNull(releaseDateLabel("2026-13-02"))
        assertNull(releaseDateLabel("2026-01-01T00:00:00Z"))
        assertNull(releaseDateLabel(null))
    }

    private fun history(vararg versions: String) = ReleaseHistory(versions.map {
        ReleaseNote(requireNotNull(ReleaseVersion.parse(it)), listOf("A fixture change"), archived = false)
    })
}
