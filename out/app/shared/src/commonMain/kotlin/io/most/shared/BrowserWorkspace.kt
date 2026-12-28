package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

private const val MaxBrowserTabs = 8

internal data class BrowserLinkOpen(val url: String, val fallback: () -> Unit)

internal class BrowserTab(val id: String, val engine: BrowserEngine) {
    val page get() = engine.page.value
    val label get() = page.title.ifBlank { browserOrigin(page.url)?.substringAfter("https://") ?: "New tab" }
}

@Serializable
internal data class BrowserCommand(
    val action: String,
    @SerialName("tab_id") val tabId: String = "",
    val address: String = "",
    @SerialName("element_ref") val elementRef: String = "",
)

@Serializable
internal data class BrowserReportedTab(val id: String, val active: Boolean, val shared: Boolean, val title: String)

@Serializable
internal data class BrowserReportedTarget(val ref: String, val name: String, val kind: String)

@Serializable
internal data class BrowserCommandResult(
    val status: String,
    val tabs: List<BrowserReportedTab> = emptyList(),
    val origin: String = "",
    val title: String = "",
    val text: String = "",
    val targets: List<BrowserReportedTarget> = emptyList(),
)

private data class BrowserSnapshot(
    val tab: BrowserTab,
    val page: BrowserPage,
    val document: BrowserDocument,
    val refs: Map<String, Int>,
)

private data class BrowserShare(val tab: BrowserTab, val origin: String)

internal class BrowserWorkspace(factory: (() -> BrowserEngine)?) {
    var engineFactory by mutableStateOf(factory)
    var tabs by mutableStateOf<List<BrowserTab>>(emptyList())
        private set
    var selected by mutableStateOf<BrowserTab?>(null)
        private set
    var status by mutableStateOf<String?>(null)
        private set
    var sharingRevision by mutableStateOf(0L)
        private set
    private var share by mutableStateOf<BrowserShare?>(null)
    private var registeredShareRevision by mutableStateOf<Long?>(null)
    private var snapshot: BrowserSnapshot? = null
    var workingTurn by mutableStateOf<String?>(null)
        private set
    var publicTab by mutableStateOf<BrowserTab?>(null)
        private set
    var publicTurn by mutableStateOf<String?>(null)
        private set
    private var dismissedPublicTurn: String? = null
    private var nextTab = 0L
    private var nextSnapshot = 0L

    val supported get() = engineFactory != null
    val canAddTab get() = supported && tabs.count { it != publicTab } < MaxBrowserTabs
    val sharing get() = share != null
    val sharedTab get() = share?.tab
    val sharingReady get() = sharing && registeredShareRevision == sharingRevision
    fun isShared(tab: BrowserTab): Boolean {
        val current = share ?: return false
        return current.tab == tab && current.origin == browserOrigin(tab.page.url)
    }

    fun addTab(): BrowserTab? {
        if (!canAddTab) return null
        val engine = createEngine() ?: return null
        val tab = BrowserTab("tab${++nextTab}", engine)
        tabs = tabs + tab
        select(tab)
        return tab
    }

    private fun createEngine(): BrowserEngine? = try {
        engineFactory?.invoke()
    } catch (e: Exception) {
        e.rethrowCancellation()
        status = "Couldn’t open an isolated browser tab."
        null
    }

    fun showPublicPage(turnId: String, page: BrowserPublicPage) {
        if (turnId == dismissedPublicTurn || browserAddress(page.url) == null) return
        val tab = publicTab ?: BrowserTab("tab${++nextTab}", BrowserPublicSnapshot()).also {
            publicTab = it
            tabs = tabs + it
            if (selected == null) select(it)
        }
        val snapshot = tab.engine as BrowserPublicSnapshot
        if (publicTurn != turnId) snapshot.clearActivity()
        publicTurn = turnId
        snapshot.show(page)
    }

    fun takeOverPublicTab(tab: BrowserTab, source: String, turn: String?): Boolean {
        if (publicTab != tab || tab.page.url != source || (publicTurn != null && publicTurn != turn)) return false
        val live = BrowserTab(tab.id, createEngine() ?: return false)
        val index = tabs.indexOf(tab)
        if (index < 0) return false
        dismissedPublicTurn = turn
        publicTab = null
        publicTurn = null
        tabs = tabs.toMutableList().also { it[index] = live }
        if (selected == tab) selected = live
        tab.engine.close()
        return go(live, source)
    }

    fun select(tab: BrowserTab) {
        if (tab !in tabs || tab == selected) return
        selected = tab
        status = null
    }

    fun closeTab(tab: BrowserTab) {
        val index = tabs.indexOf(tab)
        if (index < 0) return
        if (sharedTab == tab) stopSharing()
        if (publicTab == tab) {
            dismissedPublicTurn = publicTurn
            publicTurn = null
            publicTab = null
        }
        tabs = tabs - tab
        if (selected == tab) selected = tabs.getOrNull(index.coerceAtMost(tabs.lastIndex).coerceAtLeast(0))
        tab.engine.close()
    }

    fun openLink(url: String): Boolean {
        val address = browserAddress(url) ?: return false
        val tab = addTab() ?: return false
        return go(tab, address)
    }

    fun go(tab: BrowserTab, text: String): Boolean {
        if (tab !in tabs || tab.engine is BrowserPublicSnapshot) return false
        val url = browserAddress(text)
        if (url == null) {
            status = "Enter an ordinary HTTPS web address."
            return false
        }
        if (sharedTab == tab) snapshot = null
        status = null
        tab.engine.load(url)
        return true
    }

    fun shareSelected(): Boolean {
        val tab = selected ?: return false
        if (tab.engine is BrowserPublicSnapshot) return false
        val origin = browserOrigin(tab.page.url) ?: return false
        if (tab.page.loading || tab.page.error != null) return false
        val next = BrowserShare(tab, origin)
        if (share == next) return true
        sharedTab?.engine?.retainShownViewport(false)
        tab.engine.retainShownViewport(true)
        share = next
        sharingRevision++
        snapshot = null
        workingTurn = null
        status = null
        return true
    }

    fun acknowledgeSharing(revision: Long) {
        if (sharing && sharingRevision == revision) registeredShareRevision = revision
    }

    fun stopSharing() {
        val tab = sharedTab ?: return
        share = null
        tab.engine.retainShownViewport(false)
        registeredShareRevision = null
        sharingRevision++
        snapshot = null
        workingTurn = null
        status = null
    }

    fun refreshSharedPage(refreshEngine: Boolean) {
        val tab = sharedTab ?: return
        if (refreshEngine) tab.engine.refreshPage()
        if (!tab.page.loading && !isShared(tab)) stopSharing()
    }

    fun finishTurn(turnId: String) {
        if (publicTurn == turnId) {
            publicTurn = null
            (publicTab?.engine as? BrowserPublicSnapshot)?.let {
                val page = it.page.value
                if (page.loading) it.show(BrowserPublicPage(page.url, page.title, error = "Browsing stopped."))
            }
        }
        if (workingTurn != turnId) return
        workingTurn = null
        snapshot = null
    }

    fun sharingUnavailable() {
        stopSharing()
        status = "Couldn’t share this tab with Mux AI. Check Mux AI’s read permission."
    }

    fun close() {
        stopSharing()
        val remaining = tabs
        tabs = emptyList()
        selected = null
        publicTurn = null
        publicTab = null
        remaining.forEach { it.engine.close() }
    }

    suspend fun execute(command: BrowserCommand, turnId: String, current: () -> Boolean): BrowserCommandResult {
        val revision = sharingRevision
        val tab = sharedTab ?: return BrowserCommandResult("stopped")
        if (!current()) return BrowserCommandResult("stopped")
        tab.engine.refreshPage()
        if (workingTurn != turnId) {
            snapshot = null
            workingTurn = turnId
        }
        fun active() = current() && workingTurn == turnId && sharingRevision == revision && isShared(tab)
        if (!active()) return BrowserCommandResult("share_tab")
        val outcome = when (command.action) {
            "tabs" -> report()
            "new_tab" -> if (addTab() != null) report() else BrowserCommandResult("tab_limit")
            "select_tab" -> if (tab.id == command.tabId) { select(tab); report() } else BrowserCommandResult("tab_unavailable")
            "close_tab" -> if (tab.id == command.tabId) { closeTab(tab); report() } else BrowserCommandResult("tab_unavailable")
            "navigate" -> if (go(tab, command.address)) report("loading") else BrowserCommandResult("address_unavailable")
            "back" -> if (tab.page.canBack) { snapshot = null; tab.engine.back(); report("loading") }
                else BrowserCommandResult("no_history")
            "forward" -> if (tab.page.canForward) { snapshot = null; tab.engine.forward(); report("loading") }
                else BrowserCommandResult("no_history")
            "reload" -> if (browserAddress(tab.page.url) != null) { snapshot = null; tab.engine.reload(); report("loading") }
                else BrowserCommandResult("no_page")
            "scroll_up", "scroll_down" -> if (!tab.page.loading) {
                snapshot = null
                tab.engine.scroll(if (command.action == "scroll_up") -1 else 1)
                report()
            } else BrowserCommandResult("share_tab")
            "read" -> read(tab, ::active)
            "click" -> activate(tab, command.elementRef, ::active)
            else -> BrowserCommandResult("unsupported")
        }
        if (current() && sharingRevision == revision && workingTurn == turnId) status = when (outcome.status) {
            "ok", "loading" -> when (command.action) {
                "read" -> "Mux AI read the visible page."
                "click" -> if (outcome.status == "ok") "Mux AI activated a page control." else "Mux AI followed a link."
                "navigate", "back", "forward", "reload" -> "Mux AI navigated the browser."
                "scroll_up", "scroll_down" -> "Mux AI scrolled the page."
                "new_tab", "select_tab", "close_tab" -> "Mux AI changed tabs."
                else -> null
            }
            "share_tab" -> "Share this tab to give Mux AI access to its page."
            "stale_document", "stale_reference" -> "The page changed. Mux AI needs a fresh view."
            else -> status
        }
        return outcome
    }

    private fun report(status: String = "ok") = BrowserCommandResult(status,
        tabs = listOfNotNull(sharedTab?.takeIf(::isShared)?.let {
            BrowserReportedTab(it.id, it == selected, true, it.label.take(160))
        }))

    private suspend fun read(tab: BrowserTab, active: () -> Boolean): BrowserCommandResult {
        snapshot = null
        val page = tab.page
        if (page.loading || page.error != null) return BrowserCommandResult("page_not_ready")
        val doc = decodeBrowserDocument(tab.engine.evaluate(BrowserDocumentScript))
        if (!active() || tab.page != page) return BrowserCommandResult("stale_document")
        if (doc == null) return BrowserCommandResult("page_unavailable")
        if (doc.url != page.url) return BrowserCommandResult("stale_document")
        val sequence = ++nextSnapshot
        val targets = doc.targets.mapIndexedNotNull { index, target ->
            if (target.available()) "element${sequence}_${index + 1}" to index else null
        }.toMap()
        snapshot = BrowserSnapshot(tab, page, doc, targets)
        return report().copy(origin = browserOrigin(page.url).orEmpty(), title = doc.title, text = doc.text,
            targets = targets.map { (ref, index) ->
                val target = doc.targets[index]
                BrowserReportedTarget(ref, target.name, target.kind)
            })
    }

    private suspend fun activate(tab: BrowserTab, ref: String, active: () -> Boolean): BrowserCommandResult {
        val captured = snapshot ?: return BrowserCommandResult("stale_reference")
        if (tab != captured.tab || tab.page != captured.page) {
            return BrowserCommandResult("stale_reference")
        }
        val index = captured.refs[ref] ?: return BrowserCommandResult("stale_reference")
        val target = captured.document.targets[index]
        snapshot = null
        if (target.kind != "link") {
            val result = tab.engine.evaluate(browserControlScript(captured.document, index, target))
            return if (active() && tab.page == captured.page && result == "{\"activated\":true}") report()
                else BrowserCommandResult("stale_document")
        }
        val doc = decodeBrowserDocument(tab.engine.evaluate(BrowserDocumentScript))
        if (!active() || tab.page != captured.page || doc != captured.document) {
            return BrowserCommandResult("stale_document")
        }
        val destination = if (target.newTab) addTab() ?: return BrowserCommandResult("tab_limit") else tab
        // Navigate to the visible link's exact address without executing page click handlers.
        return if (go(destination, target.url)) report("loading") else BrowserCommandResult("address_unavailable")
    }
}
