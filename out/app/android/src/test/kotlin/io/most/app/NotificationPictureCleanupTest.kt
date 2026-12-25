package io.most.app

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.File

class NotificationPictureCleanupTest {
    @get:Rule val folder = TemporaryFolder()

    private val hour = 60L * 60 * 1000
    private val start = 1_700_000_000_000L

    private fun picture(name: String, shownAt: Long): File =
        folder.newFile(name).also { assertTrue(it.setLastModified(shownAt)) }

    @Test fun picturesNotShownForTwoDaysAreDeleted() {
        val old = picture("old.jpg", start - 49 * hour)
        val recent = picture("recent.jpg", start - 47 * hour)
        NotificationPictureCleanup().prune(folder.root, start)
        assertFalse(old.exists())
        assertTrue(recent.exists())
    }

    @Test fun aLongRunningProcessKeepsCleaningUpOnceADay() {
        val cleanup = NotificationPictureCleanup()
        cleanup.prune(folder.root, start)
        val shown = picture("picture.jpg", start - 47 * hour)
        cleanup.prune(folder.root, start + 23 * hour)
        assertTrue(shown.exists())
        cleanup.prune(folder.root, start + 24 * hour)
        assertFalse(shown.exists())
    }

    @Test fun aClockSetBackDoesNotStopTheCleanup() {
        val cleanup = NotificationPictureCleanup()
        cleanup.prune(folder.root, start + 1_000 * hour)
        val old = picture("old.jpg", start - 49 * hour)
        cleanup.prune(folder.root, start)
        assertFalse(old.exists())
    }
}
