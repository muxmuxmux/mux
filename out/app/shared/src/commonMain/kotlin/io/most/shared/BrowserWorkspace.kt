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

internal class BrowserWorkspace(private val factory: (() -> BrowserEngine)?) {
    var tabs by mutableStateOf<List<BrowserTab>>(emptyList())
        private set
    var selected by mutableStateOf<BrowserTab?>(null)
        private set
    var status by mutableStateOf<String?>(null)
        private set
    var sharingRevision by mutableStateOf(0L)
        private set
    private var share by mutableStateOf<Pair<String, String>?>(null)
    private var registeredShareRevision by mutableStateOf<Long?>(null)
    private var snapshot: BrowserSnapshot? = null
    private var nextTab = 0L
    private var nextSnapshot = 0L

    val supported get() = factory != null
    val canAddTab get() = supported && tabs.size < MaxBrowserTabs
    val sharing get() = share != null
    val sharingReady get() = sharing && registeredShareRevision == sharingRevision
    fun isShared(tab: BrowserTab): Boolean = share?.first == tab.id && share?.second == browserOrigin(tab.page.url)

    fun addTab(): BrowserTab? {
        if (!canAddTab) return null
        val engine = try {
            factory?.invoke() ?: return null
        } catch (e: Exception) {
            e.rethrowCancellation()
            status = "Couldn’t open an isolated browser tab."
            return null
        }
        val tab = BrowserTab("tab${++nextTab}", engine)
        tabs = tabs + tab
        select(tab)
        return tab
    }

    fun select(tab: BrowserTab) {
        if (tab !in tabs || tab == selected) return
        selected = tab
        snapshot = null
        status = null
    }

    fun closeTab(tab: BrowserTab) {
        val index = tabs.indexOf(tab)
        if (index < 0) return
        if (share?.first == tab.id) stopSharing()
        tabs = tabs - tab
        if (selected == tab) selected = tabs.getOrNull(index.coerceAtMost(tabs.lastIndex).coerceAtLeast(0))
        snapshot = null
        tab.engine.close()
    }

    fun openLink(url: String): Boolean {
        val address = browserAddress(url) ?: return false
        val tab = addTab() ?: return false
        return go(tab, address)
    }

    fun go(tab: BrowserTab, text: String): Boolean {
        if (tab !in tabs) return false
        val url = browserAddress(text)
        if (url == null) {
            status = "Enter an ordinary HTTPS web address."
            return false
        }
        snapshot = null
        status = null
        tab.engine.load(url)
        return true
    }

    fun shareSelected(): Boolean {
        val tab = selected ?: return false
        val origin = browserOrigin(tab.page.url) ?: return false
        if (tab.page.loading || tab.page.error != null) return false
        val next = tab.id to origin
        if (share == next) return true
        share = next
        sharingRevision++
        snapshot = null
        status = null
        return true
    }

    fun acknowledgeSharing(revision: Long) {
        if (sharing && sharingRevision == revision) registeredShareRevision = revision
    }

    fun stopSharing() {
        if (share == null) return
        share = null
        registeredShareRevision = null
        sharingRevision++
        snapshot = null
        status = null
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
        remaining.forEach { it.engine.close() }
    }

    suspend fun execute(command: BrowserCommand, current: () -> Boolean): BrowserCommandResult {
        val revision = sharingRevision
        fun active() = current() && sharing && sharingRevision == revision
        if (!active()) return BrowserCommandResult("stopped")
        val tab = selected
        val outcome = when (command.action) {
            "tabs" -> report()
            "new_tab" -> if (addTab() != null) report() else BrowserCommandResult("tab_limit")
            "select_tab" -> tabs.firstOrNull { it.id == command.tabId }?.let { select(it); report() }
                ?: BrowserCommandResult("tab_unavailable")
            "close_tab" -> tabs.firstOrNull { it.id == command.tabId }?.let { closeTab(it); report() }
                ?: BrowserCommandResult("tab_unavailable")
            "navigate" -> if (tab != null && go(tab, command.address)) report("loading") else BrowserCommandResult("address_unavailable")
            "back" -> if (tab?.page?.canBack == true) { snapshot = null; tab.engine.back(); report("loading") }
                else BrowserCommandResult("no_history")
            "forward" -> if (tab?.page?.canForward == true) { snapshot = null; tab.engine.forward(); report("loading") }
                else BrowserCommandResult("no_history")
            "reload" -> if (tab != null && browserAddress(tab.page.url) != null) { snapshot = null; tab.engine.reload(); report("loading") }
                else BrowserCommandResult("no_page")
            "scroll_up", "scroll_down" -> if (tab != null && isShared(tab) && !tab.page.loading) {
                snapshot = null
                tab.engine.scroll(if (command.action == "scroll_up") -1 else 1)
                report()
            } else BrowserCommandResult("share_tab")
            "read" -> read(tab, ::active)
            "click" -> activate(tab, command.elementRef, ::active)
            else -> BrowserCommandResult("unsupported")
        }
        if (current()) status = when (outcome.status) {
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
        tabs = tabs.map { BrowserReportedTab(it.id, it == selected, isShared(it), it.label.take(160)) })

    private suspend fun read(tab: BrowserTab?, active: () -> Boolean): BrowserCommandResult {
        snapshot = null
        if (tab == null || !isShared(tab)) return BrowserCommandResult("share_tab")
        val page = tab.page
        if (page.loading || page.error != null) return BrowserCommandResult("page_not_ready")
        val doc = decodeBrowserDocument(tab.engine.evaluate(BrowserDocumentScript))
        if (!active() || selected != tab || tab.page != page) return BrowserCommandResult("stale_document")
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

    private suspend fun activate(tab: BrowserTab?, ref: String, active: () -> Boolean): BrowserCommandResult {
        val captured = snapshot ?: return BrowserCommandResult("stale_reference")
        if (tab == null || !isShared(tab) || tab != captured.tab || tab.page != captured.page) {
            return BrowserCommandResult("stale_reference")
        }
        val index = captured.refs[ref] ?: return BrowserCommandResult("stale_reference")
        val target = captured.document.targets[index]
        snapshot = null
        if (target.kind != "link") {
            val result = tab.engine.evaluate(browserControlScript(captured.document, index, target))
            return if (active() && selected == tab && tab.page == captured.page && result == "{\"activated\":true}") report()
                else BrowserCommandResult("stale_document")
        }
        val doc = decodeBrowserDocument(tab.engine.evaluate(BrowserDocumentScript))
        if (!active() || selected != tab || tab.page != captured.page || doc != captured.document) {
            return BrowserCommandResult("stale_document")
        }
        val destination = if (target.newTab) addTab() ?: return BrowserCommandResult("tab_limit") else tab
        // Navigate to the visible link's exact address without executing page click handlers.
        return if (go(destination, target.url)) report("loading") else BrowserCommandResult("address_unavailable")
    }
}
