package io.most.app

import android.annotation.SuppressLint
import android.net.Uri
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.util.Log
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.URLUtil
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.LinearLayout
import androidx.activity.ComponentActivity
import androidx.activity.OnBackPressedCallback
import androidx.activity.enableEdgeToEdge
import androidx.compose.ui.platform.ComposeView
import io.most.shared.GPhotosPart
import io.most.shared.GPhotosStatus
import io.most.shared.MostJson
import io.most.shared.TakeoutPanelInput
import io.most.shared.takeoutCancelPrompt
import io.most.shared.takeoutPanel
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import java.util.concurrent.Executors

/**
 * The in-app browser for Takeout's download links (google-photos.md "The Takeout browser"): Google's
 * page under a guide panel. The user signs in on Google's own page and confirms the account in the
 * panel. When Google starts a part's download, the download listener hands the part's URL, name and
 * size, the browser's cookies for it and the user agent to the core, which downloads and reads it
 * as a stream; the web view itself downloads nothing. The next part's link is then loaded. When the
 * browser closes, its Google cookies are expired, so the browser keeps no sign-in. URLs and cookies
 * are never logged.
 */
class TakeoutBrowserActivity : ComponentActivity() {
    companion object {
        const val EXTRA_LINKS = "links"
        const val EXTRA_EXPORT = "export"
        /** Setting up an export on Takeout's start page: the panel lists the steps; nothing is downloaded. */
        const val EXTRA_SETUP = "setup"
        private const val TAG = "most"
        private val GOOGLE_HOSTS = listOf("https://google.com", "https://www.google.com", "https://accounts.google.com",
            "https://takeout.google.com", "https://takeout-download.usercontent.google.com", "https://usercontent.google.com")
    }

    private val worker = Executors.newSingleThreadExecutor()
    private lateinit var web: WebView
    private val main = Handler(Looper.getMainLooper())
    private var links: List<String> = emptyList()
    private var exportId = ""
    /** The export's Manage page, when that is what the email links: each Download button gives a part. */
    private var manage: String? = null
    private var next = 0
    /** Every part's link read from the export's page, by part index; after Confirm most opens each in turn. */
    private var queue: List<Pair<Int, String>> = emptyList()
    private var current: Pair<Int, String>? = null
    /** A download the user started before confirming the account: handed over on Confirm. */
    private var pendingDownload: (() -> Unit)? = null
    /** The number of parts the export's email lists, from the core's status. */
    private var emailParts = 0
    private val state = TakeoutBrowserState()

    private val poll = object : Runnable {
        override fun run() {
            refreshProgress()
            main.postDelayed(this, 2000)
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        links = intent.getStringArrayListExtra(EXTRA_LINKS).orEmpty().filter { Uri.parse(it).host == "takeout.google.com" }
        exportId = intent.getStringExtra(EXTRA_EXPORT).orEmpty()
        if (links.isEmpty()) {
            finish()
            return
        }
        manage = links.singleOrNull()?.takeIf { Uri.parse(it).path.orEmpty().startsWith("/manage/") }
        state.setup = intent.getBooleanExtra(EXTRA_SETUP, false)

        web = WebView(this)
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, true)
        web.webViewClient = object : WebViewClient() {
            override fun onPageFinished(view: WebView, url: String) = onPage(view, url)
        }
        web.setDownloadListener { url, userAgent, contentDisposition, mimeType, contentLength -> onDownload(url, userAgent, contentDisposition, mimeType, contentLength) }

        val panel = ComposeView(this).apply {
            setContent {
                TakeoutBrowserPanel(state, TakeoutPanelActions(
                    confirm = ::confirmAccount,
                    pickAnother = ::pickAnother,
                    continueInBackground = ::finish,
                    cancel = ::cancel,
                    stopAll = ::stopAll,
                    keepDownloading = ::finish,
                ))
            }
        }
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(panel, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            addView(web, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        }
        // Edge to edge: the panel draws under the status bar and pads itself; the sides, a cut-out,
        // the navigation bar and the keyboard pad the rest, so the password field stays above the
        // keyboard in any orientation. The keyboard being up collapses the panel to a slim bar.
        root.setOnApplyWindowInsetsListener { v, insets ->
            val c = androidx.core.view.WindowInsetsCompat.toWindowInsetsCompat(insets, v)
            val i = c.getInsets(androidx.core.view.WindowInsetsCompat.Type.systemBars() or androidx.core.view.WindowInsetsCompat.Type.displayCutout() or
                androidx.core.view.WindowInsetsCompat.Type.ime())
            v.setPadding(i.left, 0, i.right, i.bottom)
            state.topInsetPx = i.top
            val typing = c.isVisible(androidx.core.view.WindowInsetsCompat.Type.ime())
            if (typing != state.input.typing) state.update { it.copy(typing = typing) }
            insets
        }
        setContentView(root, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        onBackPressedDispatcher.addCallback(this, object : OnBackPressedCallback(true) {
            override fun handleOnBackPressed() {
                if (web.canGoBack()) web.goBack() else cancel()
            }
        })
        // The export belongs to one Google account: the user picks it first.
        web.loadUrl(chooser(links[0]))
        if (!state.setup) main.post(poll)
    }

    private fun onPage(view: WebView, url: String) {
        val uri = Uri.parse(url)
        val host = uri.host.orEmpty()
        if (url.contains("disallowed_useragent")) {
            state.update { it.copy(refused = true) }
            return
        }
        view.evaluateJavascript(
            "(function(){try{return document.body ? document.body.innerText.indexOf('browser or app may not be secure') >= 0 : false;}catch(e){return false;}})()"
        ) { if (it == "true") state.update { s -> s.copy(refused = true) } }
        if (state.setup) return
        // A password prompt while most is opening the parts: the panel says which part waits for it.
        val waiting = current?.takeIf { host == "accounts.google.com" }?.first ?: -1
        if (waiting != state.input.passwordPart) {
            state.update { it.copy(passwordPart = waiting) }
            ImportNotification.password = if (waiting >= 0) waiting to state.input.total else null
            ImportNotification.onChanged(this)
        }
        // The export's page in an account: signed in. Read the account and every part's link once.
        if (host == "takeout.google.com" && !state.input.signedIn) {
            state.update { it.copy(signedIn = true) }
            readAccount(view)
            if (uri.path.orEmpty().contains("/manage")) view.evaluateJavascript(PART_LINKS_JS) { raw -> onPartLinks(raw) }
        }
    }

    /** The part's index: the link's i parameter, else the name's "-001" counter, else the order. */
    private fun partIndex(url: String, name: String): Int {
        Uri.parse(url).getQueryParameter("i")?.toIntOrNull()?.let { return it }
        Regex("-(\\d{3})\\.(zip|tgz)$").find(name)?.groupValues?.get(1)?.toIntOrNull()?.let { return it - 1 }
        if (manage == null) Uri.parse(links.getOrNull(next) ?: "").getQueryParameter("i")?.toIntOrNull()?.let { return it }
        return next
    }

    /** Google's account chooser, continuing to [target]. */
    private fun chooser(target: String): String =
        "https://accounts.google.com/AccountChooser?continue=" + Uri.encode(target)

    /** The signed-in account index of the page: /u/N/ or authuser=N. */
    private fun authUser(url: String?): Int? {
        val u = url ?: return null
        Regex("/u/(\\d+)/").find(u)?.groupValues?.get(1)?.toIntOrNull()?.let { return it }
        return Uri.parse(u).getQueryParameter("authuser")?.toIntOrNull()
    }

    /** The account the page is signed in with, for the panel only (never logged). */
    private fun readAccount(view: WebView) {
        val user = authUser(view.url)
        view.evaluateJavascript(
            "(function(){try{var a=document.querySelector('[aria-label*=\"@\"]');return a?a.getAttribute('aria-label'):'';}catch(e){return '';}})()"
        ) { raw ->
            val label = raw?.trim('"')?.replace("\\n", " ")?.takeIf { it.isNotBlank() && it != "null" }
            state.update { it.copy(account = label ?: if (user != null) "Google account #${user + 1} signed in here" else "") }
        }
    }

    /**
     * One part's download, captured. Until the user confirms the Google account in the panel, the
     * download waits; only then are the browser's cookies handed to the core.
     */
    private fun onDownload(url: String, userAgent: String, contentDisposition: String?, mimeType: String?, length: Long) {
        if (state.setup) return
        val name = URLUtil.guessFileName(url, contentDisposition, mimeType)
        val index = current?.first ?: partIndex(url, name)
        if (index in state.input.handed) return
        if (!state.input.confirmed) {
            runOnUiThread {
                state.update { it.copy(signedIn = true) }
                pendingDownload = { handOver(url, userAgent, name, index, length) }
            }
            return
        }
        handOver(url, userAgent, name, index, length)
    }

    /** The links the export's page offers for its parts (google-photos.md step 5) [unverified against the live page]. */
    private val PART_LINKS_JS = "(function(){try{return JSON.stringify(Array.from(document.querySelectorAll('a[href]')).map(function(a){return a.href;})" +
        ".filter(function(h){return /^https:\\/\\/takeout\\.google\\.com\\/.*download.*[?&]j=/.test(h);}));}catch(e){return '[]';}})()"

    /** The part links read from the page: the panel's total, and after Confirm each is opened in turn. */
    private fun onPartLinks(raw: String?) {
        val json = raw?.let { runCatching { kotlinx.serialization.json.Json.parseToJsonElement(it) }.getOrNull() }
        val text = (json as? JsonPrimitive)?.content ?: return
        val list = runCatching { kotlinx.serialization.json.Json.parseToJsonElement(text) as? JsonArray }.getOrNull().orEmpty()
            .mapNotNull { (it as? JsonPrimitive)?.content }
        val byIndex = sortedMapOf<Int, String>()
        for ((n, link) in list.withIndex()) {
            val i = Uri.parse(link).getQueryParameter("i")?.toIntOrNull() ?: n
            byIndex.putIfAbsent(i, link)
        }
        if (byIndex.isEmpty()) return // No links on the page: the user taps Download on each part.
        queue = byIndex.entries.map { it.key to it.value }
        state.update { it.copy(total = maxOf(queue.size, emailParts)) }
        if (state.input.confirmed) openNextPart()
    }

    /** Confirm account: downloads may be handed over; the parts are opened in turn. */
    private fun confirmAccount() {
        state.update { it.copy(confirmed = true) }
        pendingDownload?.let { pendingDownload = null; it() }
        if (queue.isNotEmpty() && current == null) openNextPart()
    }

    /** Pick another: back to Google's account chooser. */
    private fun pickAnother() {
        pendingDownload = null
        state.update { it.copy(signedIn = false, account = "", confirmed = false) }
        web.loadUrl(chooser(manage ?: links.getOrElse(next) { links[0] }))
    }

    /** Opens the next part not yet handed over or read; the download listener hands it to the core. */
    private fun openNextPart() {
        val done = state.input.parts.filter { it.state == "done" }.map { it.index }.toSet()
        val nextPart = queue.firstOrNull { (i, _) -> i !in state.input.handed && i !in done }
        current = nextPart
        if (nextPart == null) {
            // Every part is handed over: back on the export's page, which the user may still look at.
            manage?.let { web.loadUrl(inAccount(it)) }
            return
        }
        web.loadUrl(inAccount(nextPart.second))
    }

    /** A link in the account the user confirmed. */
    private fun inAccount(link: String): String {
        val user = authUser(web.url) ?: return link
        return if (Uri.parse(link).getQueryParameter("authuser") != null) link
        else Uri.parse(link).buildUpon().appendQueryParameter("authuser", user.toString()).build().toString()
    }

    private fun handOver(url0: String, userAgent: String, name: String, index: Int, length: Long) {
        if (index in state.input.handed) return
        state.update { it.copy(handed = it.handed + index, passwordPart = -1) }
        if (ImportNotification.password != null) {
            ImportNotification.password = null
            ImportNotification.onChanged(this)
        }
        // The part's own Takeout link, which the core tries if the captured address stops working.
        val sourceUrl = current?.takeIf { it.first == index }?.second?.let(::inAccount)
        // The part comes from the account the user confirmed: its index rides on the download URL.
        val user = authUser(web.url)
        val url = if (user != null && Uri.parse(url0).getQueryParameter("authuser") == null && !url0.contains("/u/"))
            Uri.parse(url0).buildUpon().appendQueryParameter("authuser", user.toString()).build().toString() else url0
        val cm = CookieManager.getInstance()
        val cookies = buildMap {
            cm.getCookie(url)?.let { put(url, it) }
            for (h in GOOGLE_HOSTS) cm.getCookie(h)?.let { put(h, it) }
        }
        val app = applicationContext
        worker.execute {
            try {
                AndroidCore.ensureStarted(app)
                AndroidCore.callBlocking("gphotos.download", buildJsonObject {
                    put("url", url)
                    sourceUrl?.let { put("source_url", it) }
                    put("name", name)
                    put("size", length)
                    put("export_id", exportId)
                    put("index", index)
                    user?.let { put("authuser", it) }
                    put("user_agent", userAgent)
                    putJsonObject("cookies") { for ((k, v) in cookies) put(k, v) }
                })
            } catch (e: Exception) {
                Log.w(TAG, "Handing a Takeout part to the core failed: ${e.javaClass.simpleName}")
            }
            refreshProgress()
        }
        next++
        runOnUiThread {
            // Opening the parts on their own after Confirm: the next one, with no tap.
            if (queue.isNotEmpty()) {
                openNextPart()
                return@runOnUiThread
            }
            val m = manage?.let(::inAccount)
            when {
                m != null -> web.loadUrl(m)
                next < links.size -> web.loadUrl(inAccount(links[next]))
            }
        }
    }

    /** This export's parts as the core reports them: the panel's progress and Details. */
    private fun refreshProgress() {
        worker.execute {
            val s = runCatching {
                MostJson.decodeFromJsonElement(GPhotosStatus.serializer(), AndroidCore.callBlocking("gphotos.status", JsonObject(emptyMap())))
            }.getOrNull() ?: return@execute
            val mine: List<GPhotosPart> = s.parts.filter { it.exportId == exportId }.sortedBy { it.index }
            val listed = s.exports.firstOrNull { it.id == exportId }?.parts ?: 0
            runOnUiThread {
                if (isFinishing) return@runOnUiThread
                emailParts = listed
                state.metered = s.metered && s.settings.wifiOnly
                state.update { it.copy(parts = mine, total = maxOf(it.total, queue.size, listed)) }
            }
        }
    }

    /** Cancel: closes at once when nothing was handed over, else asks first. */
    private fun cancel() {
        if (takeoutCancelPrompt(takeoutPanel(state.input)) == null) finish() else state.asking = true
    }

    /** Stop all: every part stops and the stored sign-in is deleted. */
    private fun stopAll() {
        ImportNotification.stopAll(this)
        finish()
    }

    override fun onDestroy() {
        main.removeCallbacks(poll)
        if (ImportNotification.password != null) {
            ImportNotification.password = null
            ImportNotification.onChanged(this)
        }
        if (::web.isInitialized) {
            web.stopLoading()
            web.destroy()
            expireGoogleCookies()
        }
        super.onDestroy()
    }

    /** Expires the browser's Google cookies, so the browser keeps no sign-in. */
    private fun expireGoogleCookies() {
        val cm = CookieManager.getInstance()
        for (h in GOOGLE_HOSTS) {
            val names = cm.getCookie(h)?.split(';')?.map { it.substringBefore('=').trim() }?.filter { it.isNotEmpty() }.orEmpty()
            val host = Uri.parse(h).host ?: continue
            for (n in names) {
                for (domain in listOf("", "; Domain=.google.com", "; Domain=$host")) {
                    cm.setCookie(h, "$n=; Max-Age=0; Path=/$domain; Secure")
                    cm.setCookie(h, "$n=; Max-Age=0; Path=/$domain")
                }
            }
        }
        cm.flush()
    }
}
