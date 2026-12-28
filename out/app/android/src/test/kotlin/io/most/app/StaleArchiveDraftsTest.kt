package io.most.app

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class StaleArchiveDraftsTest {
    @get:Rule val cache = TemporaryFolder()

    private val processStart = 1_700_000_000_000L

    private fun aged(file: File, at: Long): File = file.also { assertTrue(it.setLastModified(at)) }

    @Test fun draftsOfAnEarlierProcessAreRemoved() {
        val schedule = cache.newFolder("archive-schedule-1")
        schedule.resolve("stage.mux").writeText("draft")
        val export = cache.newFolder("mux-export-1")
        val picked = cache.newFile("archive-1.tmp")
        val linkedIn = cache.newFile("linkedin-archive-1.zip")
        for (file in listOf(schedule, export, picked, linkedIn)) aged(file, processStart - 60_000)
        removeStaleArchiveDrafts(cache.root, processStart)
        assertFalse(schedule.exists())
        assertFalse(export.exists())
        assertFalse(picked.exists())
        assertFalse(linkedIn.exists())
    }

    @Test fun draftsInUseAndOtherCacheFilesStay() {
        val current = aged(cache.newFile("archive-2.tmp"), processStart + 1_000)
        val other = aged(cache.newFolder("tiles"), processStart - 60_000)
        val named = aged(cache.newFile("archive-notes.txt"), processStart - 60_000)
        removeStaleArchiveDrafts(cache.root, processStart)
        assertTrue(current.exists())
        assertTrue(other.exists())
        assertTrue(named.exists())
    }
}
