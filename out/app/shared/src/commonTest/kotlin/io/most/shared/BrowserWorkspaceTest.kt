package io.most.shared

import androidx.compose.runtime.mutableStateOf
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

class BrowserWorkspaceTest {
    @Test
    fun shareIsReadyOnlyAfterMatchingCoreAcknowledgement() {
        val browser = BrowserWorkspace { FixtureBrowser("https://example.com/page") }
        assertNotNull(browser.addTab())
        assertTrue(browser.shareSelected())
        val first = browser.sharingRevision
        assertFalse(browser.sharingReady)
        assertTrue(browser.shareSelected())
        assertEquals(first, browser.sharingRevision)
        browser.stopSharing()
        browser.acknowledgeSharing(first)
        assertFalse(browser.sharingReady)
        assertTrue(browser.shareSelected())
        browser.acknowledgeSharing(first)
        assertFalse(browser.sharingReady)
        browser.acknowledgeSharing(browser.sharingRevision)
        assertTrue(browser.sharingReady)
    }

    @Test
    fun openingAnOrdinaryAppLinkKeepsOtherTabsAndNeverSharesNewTab() {
        val browser = BrowserWorkspace { FixtureBrowser("https://example.com/first") }
        val original = assertNotNull(browser.addTab())
        assertTrue(browser.shareSelected())
        browser.acknowledgeSharing(browser.sharingRevision)
        assertTrue(browser.openLink("https://example.org/document"))
        val opened = assertNotNull(browser.selected)
        assertEquals("https://example.org/document", opened.page.url)
        assertEquals(2, browser.tabs.size)
        assertTrue(browser.isShared(original))
        assertFalse(browser.isShared(opened))
        assertFalse(BrowserWorkspace(null).openLink("https://example.com"))
    }

    @Test
    fun ordinaryAddressOnly() {
        assertEquals("https://example.com/folder", browserAddress("example.com/folder"))
        assertEquals("https://example.com", browserOrigin("HTTPS://EXAMPLE.COM:443/path?q=private"))
        for (bad in listOf("https://127.0.0.1", "https://[::1]", "http://example.com", "file:///secret",
            "https://guest@example.com", "https://example.com:444", "javascript:alert(1)", "https://router.local",
            "https://name.internal", "https://example.com\\@elsewhere.com")) {
            assertNull(browserAddress(bad), bad)
        }
    }

    @Test
    fun sharingPreservesCurrentTabAndInvalidatesOldReferences() = runTest {
        val first = "https://example.com/page"
        val engine = FixtureBrowser(first)
        val browser = BrowserWorkspace { engine }
        val tab = assertNotNull(browser.addTab())
        assertEquals("stopped", browser.execute(BrowserCommand("read")) { true }.status)
        assertTrue(browser.shareSelected())
        val read = browser.execute(BrowserCommand("read")) { true }
        assertEquals("ok", read.status)
        assertEquals("A short summary", read.text)
        assertEquals(listOf("disclosure", "link"), read.targets.map { it.kind })
        assertEquals("ok", browser.execute(BrowserCommand("click", elementRef = read.targets.first().ref)) { true }.status)
        assertTrue(engine.expanded)
        assertEquals(first, tab.page.url)
        assertEquals("stale_reference", browser.execute(BrowserCommand("click", elementRef = read.targets.first().ref)) { true }.status)
        val again = browser.execute(BrowserCommand("read")) { true }
        assertEquals("New visible details", again.text)
        engine.reload()
        assertEquals("stale_reference", browser.execute(BrowserCommand("click", elementRef = again.targets[1].ref)) { true }.status)
        browser.stopSharing()
        assertEquals("stopped", browser.execute(BrowserCommand("read")) { true }.status)
        browser.close()
        assertTrue(engine.closed)
    }

    @Test
    fun visibleCrossOriginLinkCanOpenANewTabButItsContentNeedsSharing() = runTest {
        val engines = mutableListOf<FixtureBrowser>()
        val browser = BrowserWorkspace { FixtureBrowser("https://example.com/page").also { engines += it } }
        val original = assertNotNull(browser.addTab())
        assertTrue(browser.shareSelected())
        val page = browser.execute(BrowserCommand("read")) { true }
        val result = browser.execute(BrowserCommand("click", elementRef = page.targets[1].ref)) { true }
        assertEquals("loading", result.status)
        assertEquals(2, engines.size)
        assertEquals("https://example.org/info", browser.selected?.page?.url)
        assertFalse(browser.isShared(assertNotNull(browser.selected)))
        assertEquals("share_tab", browser.execute(BrowserCommand("read")) { true }.status)
        assertEquals("ok", browser.execute(BrowserCommand("select_tab", tabId = original.id)) { true }.status)
        assertEquals("https://example.com/page", browser.selected?.page?.url)
    }
}

private class FixtureBrowser(site: String) : BrowserEngine {
    override val page = mutableStateOf(BrowserPage(url = site))
    var expanded = false
        private set
    var closed = false
        private set

    override fun load(url: String) { page.value = page.value.copy(url = url, generation = page.value.generation + 1) }
    override fun back() = Unit
    override fun forward() = Unit
    override fun reload() = load(page.value.url)
    override fun scroll(direction: Int) = Unit
    override fun stop() = Unit
    override fun close() { closed = true }

    override suspend fun evaluate(script: String): String {
        if (script != BrowserDocumentScript) {
            assertTrue(script.contains("activate();"))
            assertTrue(script.contains("page.doc.url"))
            expanded = true
            return "{\"activated\":true}"
        }
        return Json.encodeToString(BrowserDocument(page.value.url, "Example", if (expanded) "New visible details" else "A short summary", listOf(
            BrowserTarget("Details", "disclosure"), BrowserTarget("Information", "link", "https://example.org/info", true),
        )))
    }
}
