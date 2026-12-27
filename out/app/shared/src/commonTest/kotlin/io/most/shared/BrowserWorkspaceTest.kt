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
    fun publicSnapshotsWorkBeforeTheNativeBrowserOpensAndKeepTheirTab() = runTest {
        val workspace = BrowserWorkspace(null)
        workspace.showPublicPage("public_turn", BrowserPublicPage("https://example.org", "Public source", loading = true))
        val tab = assertNotNull(workspace.selected)
        assertTrue(tab.page.loading)
        workspace.engineFactory = { FixtureBrowser("https://example.com") }
        workspace.showPublicPage("public_turn", BrowserPublicPage("https://example.org", "Public source", "<script>is text</script>"))
        assertEquals(tab, workspace.selected)
        val snapshot = tab.engine as BrowserPublicSnapshot
        assertEquals("<script>is text</script>", snapshot.content.value)
        assertNull(snapshot.evaluate("not executable"))
        assertFalse(workspace.shareSelected())
        assertFalse(workspace.go(tab, "https://example.com"))
        workspace.closeTab(tab)
        workspace.showPublicPage("public_turn", BrowserPublicPage("https://example.com", "Late source"))
        assertTrue(workspace.tabs.isEmpty())
        assertNotNull(workspace.addTab())
    }

    @Test
    fun takingOverKeepsTheTabAndRejectsLateAssistantSnapshots() {
        val workspace = BrowserWorkspace { FixtureBrowser("https://example.com") }
        val ordinary = assertNotNull(workspace.addTab())
        workspace.showPublicPage("public_turn", BrowserPublicPage("https://example.org", "Source", action = "open_web", loading = true))
        val public = assertNotNull(workspace.publicTab)
        workspace.showPublicPage("public_turn", BrowserPublicPage("https://example.org", "Source", "Page", "open_web"))
        val activity = (public.engine as BrowserPublicSnapshot).activity.value
        assertEquals(listOf("Opened and read example.org"), activity)
        assertEquals(ordinary, workspace.selected)
        workspace.select(public)
        assertFalse(workspace.takeOverPublicTab(public, "https://example.net", "public_turn"))
        assertTrue(workspace.takeOverPublicTab(public, "https://example.org", "public_turn"))
        val live = assertNotNull(workspace.selected)
        assertEquals(public.id, live.id)
        assertEquals("https://example.org", live.page.url)
        assertFalse(live.engine is BrowserPublicSnapshot)
        assertFalse(workspace.sharing)
        workspace.showPublicPage("public_turn", BrowserPublicPage("https://example.net", "Late update"))
        assertEquals(listOf(ordinary, live), workspace.tabs)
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
        assertEquals("stopped", browser.execute(BrowserCommand("read"), "turn_fixture") { true }.status)
        assertTrue(browser.shareSelected())
        val read = browser.execute(BrowserCommand("read"), "turn_fixture") { true }
        assertEquals("ok", read.status)
        assertEquals("A short summary", read.text)
        assertEquals(listOf("disclosure", "link"), read.targets.map { it.kind })
        assertEquals("ok", browser.execute(BrowserCommand("click", elementRef = read.targets.first().ref), "turn_fixture") { true }.status)
        assertTrue(engine.expanded)
        assertEquals(first, tab.page.url)
        assertEquals("stale_reference", browser.execute(BrowserCommand("click", elementRef = read.targets.first().ref), "turn_fixture") { true }.status)
        val again = browser.execute(BrowserCommand("read"), "turn_fixture") { true }
        assertEquals("New visible details", again.text)
        engine.reload()
        assertEquals("stale_reference", browser.execute(BrowserCommand("click", elementRef = again.targets[1].ref), "turn_fixture") { true }.status)
        browser.stopSharing()
        assertEquals("stopped", browser.execute(BrowserCommand("read"), "turn_fixture") { true }.status)
        browser.close()
        assertTrue(engine.closed)
    }

    @Test
    fun visibleCrossOriginLinkCanOpenANewTabButItsContentNeedsSharing() = runTest {
        val engines = mutableListOf<FixtureBrowser>()
        val browser = BrowserWorkspace { FixtureBrowser("https://example.com/page").also { engines += it } }
        val original = assertNotNull(browser.addTab())
        assertTrue(browser.shareSelected())
        val page = browser.execute(BrowserCommand("read"), "turn_fixture") { true }
        val result = browser.execute(BrowserCommand("click", elementRef = page.targets[1].ref), "turn_fixture") { true }
        assertEquals("loading", result.status)
        assertEquals(2, engines.size)
        assertEquals("https://example.org/info", browser.selected?.page?.url)
        val unshared = assertNotNull(browser.selected)
        assertFalse(browser.isShared(unshared))
        val stillShared = browser.execute(BrowserCommand("read"), "turn_fixture") { true }
        assertEquals("ok", stillShared.status)
        assertEquals(original.id, stillShared.tabs.single().id)
        assertEquals("tab_unavailable", browser.execute(BrowserCommand("select_tab", tabId = unshared.id), "turn_fixture") { true }.status)
        assertEquals("ok", browser.execute(BrowserCommand("select_tab", tabId = original.id), "turn_fixture") { true }.status)
        assertEquals("https://example.com/page", browser.selected?.page?.url)
    }

    @Test
    fun workingTurnCannotReusePriorTurnReferencesOrFollowAUserNavigation() = runTest {
        val browser = BrowserWorkspace { FixtureBrowser("https://example.com/page") }
        val tab = assertNotNull(browser.addTab())
        assertTrue(browser.shareSelected())
        val first = browser.execute(BrowserCommand("read"), "first") { true }
        browser.finishTurn("first")
        val click = BrowserCommand("click", elementRef = first.targets.first().ref)
        assertEquals("stale_reference", browser.execute(click, "second") { true }.status)
        val second = browser.execute(BrowserCommand("read"), "second") { true }
        assertTrue(browser.go(tab, "https://example.com/another-page"))
        val oldTarget = BrowserCommand("click", elementRef = second.targets.first().ref)
        assertEquals("stale_reference", browser.execute(oldTarget, "second") { true }.status)
        assertTrue(browser.go(tab, "https://example.org"))
        browser.refreshSharedPage(refreshEngine = false)
        assertFalse(browser.sharing)
        assertEquals("stopped", browser.execute(BrowserCommand("read"), "second") { true }.status)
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
