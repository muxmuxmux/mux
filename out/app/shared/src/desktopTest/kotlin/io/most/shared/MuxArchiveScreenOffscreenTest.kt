package io.most.shared

import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MuxArchiveScreenOffscreenTest {
    @AfterTest
    fun reset() { ArchiveTransferHook.host = null }

    @Test
    fun choosingAnArchiveAgainDropsTheLastReadError() {
        var unreadable = true
        ArchiveTransferHook.host = object : ArchiveTransferHost {
            override suspend fun chooseImport(): ArchiveInput? = if (unreadable) error("unreadable") else null
            override suspend fun export() = false
            override fun protectKey(on: Boolean) {}
            override suspend fun copyExportKey(key: String) = false
        }
        val core = FakeCore()
        MuxOffscreenPanel.test({ MuxArchiveScreen(core) {} }) { panel ->
            panel.click("Choose an archive and review its destination")
            assertTrue(panel.shows("Could not read the selected archive."))
            unreadable = false
            panel.click("Choose an archive and review its destination")
            assertFalse(panel.shows("Could not read the selected archive."))
        }
    }
}
