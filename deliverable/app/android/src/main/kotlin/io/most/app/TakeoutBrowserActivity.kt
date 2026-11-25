package io.most.app

import android.annotation.SuppressLint
import android.app.Activity
import android.graphics.Color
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
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonObject
import java.util.concurrent.Executors

/**
 * The in-app browser for Takeout's download links (google-photos.md "In the app"). The user signs in
 * on Google's own page. When Google starts a part's download, the download listener hands the part's
 * URL, name and size, the browser's cookies for it and the user agent to the core, which downloads
 * and reads it as a stream; the web view itself downloads nothing. The next part's link is then
 * loaded. When the browser closes, its Google cookies are expired, so the sign-in is not kept on the
 * phone. URLs and cookies are never logged.
 */
class TakeoutBrowserActivity : Activity() {
    companion object {
        const val EXTRA_LINKS = "links"
        const val EXTRA_EXPORT = "export"
        /** Setting up an export on Takeout's start page: the guide strip lists the steps; nothing is downloaded. */
        const val EXTRA_SETUP = "setup"
        private const val TAG = "most"
        private val GOOGLE_HOSTS = listOf("https://google.com", "https://www.google.com", "https://accounts.google.com",
            "https://takeout.google.com", "https://takeout-download.usercontent.google.com", "https://usercontent.google.com")
    }

    private val worker = Executors.newSingleThreadExecutor()
    private lateinit var web: WebView
    private lateinit var status: TextView
    private lateinit var progress: TextView
    private val main = Handler(Looper.getMainLooper())
    private var links: List<String> = emptyList()
    private var exportId = ""
    /** The export's Manage page, when that is what the email links: each Download button gives a part. */
    private var manage: String? = null
    private var next = 0
    private val handed = HashSet<Int>()
    /** Set once the user confirmed the Google account for this export; until then nothing is handed over. */
    private var confirmed = false
    private var asking = false
    /** Every part's link read from the export's page, by part index; after Confirm most opens each in turn. */
    private var queue: List<Pair<Int, String>> = emptyList()
    private var current: Pair<Int, String>? = null
    /** Parts of this export the core has read already, from its status. */
    @Volatile private var doneParts: Set<Int> = emptySet()
    private val poll = object : Runnable {
        override fun run() {
            refreshProgress()
            main.postDelayed(this, 2000)
        }
    }

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        links = intent.getStringArrayListExtra(EXTRA_LINKS).orEmpty().filter { Uri.parse(it).host == "takeout.google.com" }
        exportId = intent.getStringExtra(EXTRA_EXPORT).orEmpty()
        if (links.isEmpty()) {
            finish()
            return
        }
        manage = links.singleOrNull()?.takeIf { Uri.parse(it).path.orEmpty().startsWith("/manage/") }
        val setup = intent.getBooleanExtra(EXTRA_SETUP, false)
        status = TextView(this).apply {
            setPadding(32, 24, 32, 8)
            text = "Pick the Google account that made this export and sign in. " + (if (manage != null) "Then tap Download on each part; " +
                "Google may ask for your password again. " else "") + "most asks you to confirm the account before it downloads anything, " +
                "and reads only the photos' details."
        }
        progress = TextView(this).apply { setPadding(32, 0, 32, 16); textSize = 12f }
        if (setup) {
            // The guide strip (google-photos.md "Guided export setup"): the user does each step on Google's page.
            status.text = "Pick the account that holds your photos, then on Google's page:\n" +
                io.most.shared.TakeoutSetupSteps.mapIndexed { i, s -> "${i + 1}. $s" }.joinToString("\n") +
                "\nThen close this. Google emails you when the export is ready; most spots the email."
            status.maxLines = 3
            status.setOnClickListener { status.maxLines = if (status.maxLines == 3) 20 else 3 }
        }
        val close = Button(this).apply { text = "Close"; setOnClickListener { finish() } }
        val bar = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            addView(status, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            addView(close)
        }
        web = WebView(this)
        web.settings.javaScriptEnabled = true
        web.settings.domStorageEnabled = true
        CookieManager.getInstance().setAcceptThirdPartyCookies(web, true)
        web.webViewClient = object : WebViewClient() {
            override fun onPageFinished(view: WebView, url: String) {
                val host = Uri.parse(url).host.orEmpty()
                // A password prompt while most is opening the parts: say which part waits for it.
                current?.let { (i, _) ->
                    if (host == "accounts.google.com") {
                        status.text = "Google wants your password again to continue (part ${i + 1} of ${queue.size})."
                    }
                }
                // The export's page in the chosen account: read every part's link, then ask once.
                if (!confirmed && !asking && host == "takeout.google.com" && Uri.parse(url).path.orEmpty().contains("/manage")) {
                    view.evaluateJavascript(PART_LINKS_JS) { raw -> onPartLinks(raw) }
                }
                if (url.contains("disallowed_useragent")) {
                    status.setTextColor(Color.RED)
                    status.text = "Google won't sign in inside most's browser. Download the parts in your browser into a watched folder " +
                        "(Settings → People & contacts → Google Photos) instead."
                    return
                }
                view.evaluateJavascript(
                    "(function(){try{return document.body ? document.body.innerText.indexOf('browser or app may not be secure') >= 0 : false;}catch(e){return false;}})()"
                ) {
                    if (it == "true") {
                        status.setTextColor(Color.RED)
                        status.text = "Google won't sign in inside most's browser. Download the parts in your browser into a watched folder " +
                            "(Settings → People & contacts → Google Photos) instead."
                    }
                }
            }
        }
        web.setDownloadListener { url, userAgent, contentDisposition, mimeType, contentLength -> onDownload(url, userAgent, contentDisposition, mimeType, contentLength) }
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(bar)
            addView(progress)
            addView(web, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        }
        // Edge to edge: the system bars, a cut-out and the keyboard pad the page, so the password
        // field stays above the keyboard and the page fills the width in any orientation.
        root.setOnApplyWindowInsetsListener { v, insets ->
            if (android.os.Build.VERSION.SDK_INT >= 30) {
                val i = insets.getInsets(android.view.WindowInsets.Type.systemBars() or android.view.WindowInsets.Type.displayCutout() or
                    android.view.WindowInsets.Type.ime())
                v.setPadding(i.left, i.top, i.right, i.bottom)
            } else {
                @Suppress("DEPRECATION")
                v.setPadding(insets.systemWindowInsetLeft, insets.systemWindowInsetTop, insets.systemWindowInsetRight, insets.systemWindowInsetBottom)
            }
            insets
        }
        setContentView(root, ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        // The export belongs to one Google account: the user picks it first.
        web.loadUrl(chooser(links[0]))
        main.post(poll)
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

    /**
     * One part's download, captured. Before the first part, the user confirms the Google account it
     * is fetched with (or picks another); only then are the browser's cookies handed to the core.
     */
    private fun onDownload(url: String, userAgent: String, contentDisposition: String?, mimeType: String?, length: Long) {
        val name = URLUtil.guessFileName(url, contentDisposition, mimeType)
        val index = current?.first ?: partIndex(url, name)
        if (handed.contains(index)) {
            runOnUiThread { status.text = "Part ${index + 1} is already downloading in most." }
            return
        }
        if (!confirmed) {
            runOnUiThread { confirmAccount { handOver(url, userAgent, name, index, length) } }
            return
        }
        handOver(url, userAgent, name, index, length)
    }

    /** The links the export's page offers for its parts (google-photos.md step 5) [unverified against the live page]. */
    private val PART_LINKS_JS = "(function(){try{return JSON.stringify(Array.from(document.querySelectorAll('a[href]')).map(function(a){return a.href;})" +
        ".filter(function(h){return /^https:\\/\\/takeout\\.google\\.com\\/.*download.*[?&]j=/.test(h);}));}catch(e){return '[]';}})()"

    /** The part links read from the page: confirm once for all of them, then open each in turn. */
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
        confirmAccount(queue.size) { openNextPart() }
    }

    /** Opens the next part not yet handed over or read; the download listener hands it to the core. */
    private fun openNextPart() {
        val nextPart = queue.firstOrNull { (i, _) -> i !in handed && i !in doneParts }
        current = nextPart
        if (nextPart == null) {
            status.text = "All ${queue.size} parts are downloading in most. You can close this; progress is in the email's bar and in " +
                "Settings → People & contacts → Google Photos."
            return
        }
        status.text = "Opening part ${nextPart.first + 1} of ${queue.size}…"
        web.loadUrl(inAccount(nextPart.second))
    }

    /** A link in the account the user confirmed. */
    private fun inAccount(link: String): String {
        val user = authUser(web.url) ?: return link
        return if (Uri.parse(link).getQueryParameter("authuser") != null) link
        else Uri.parse(link).buildUpon().appendQueryParameter("authuser", user.toString()).build().toString()
    }

    /** Shows the account the page is signed in with; Confirm runs [then], Pick another goes back to the chooser. */
    private fun confirmAccount(then: () -> Unit) = confirmAccount(0, then)

    private fun confirmAccount(parts: Int, then: () -> Unit) {
        if (asking) return
        asking = true
        val user = authUser(web.url)
        web.evaluateJavascript(
            "(function(){try{var a=document.querySelector('[aria-label*=\"@\"]');return a?a.getAttribute('aria-label'):'';}catch(e){return '';}})()"
        ) { raw ->
            // Shown on screen only, never logged.
            val label = raw?.trim('"')?.replace("\\n", " ")?.takeIf { it.isNotBlank() && it != "null" }
            val who = label ?: if (user != null) "Google account #${user + 1} signed in here" else "the Google account signed in here"
            android.app.AlertDialog.Builder(this)
                .setTitle("Download with this Google account?")
                .setMessage("$who\n\n" + (if (parts > 0) "most will download all $parts parts of this export with this account. " else "") +
                    "It uses this account's sign-in only to download this export's parts, and only while they download.")
                .setPositiveButton("Confirm") { _, _ -> asking = false; confirmed = true; then() }
                .setNegativeButton("Cancel") { _, _ -> asking = false; status.text = "Nothing was downloaded. Tap Download again to continue, or Close." }
                .setNeutralButton("Pick another") { _, _ -> asking = false; web.loadUrl(chooser(manage ?: links.getOrElse(next) { links[0] })) }
                .setOnCancelListener { asking = false }
                .show()
        }
    }

    private fun handOver(url0: String, userAgent: String, name: String, index: Int, length: Long) {
        if (!handed.add(index)) return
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
                    put("user_agent", userAgent)
                    putJsonObject("cookies") { for ((k, v) in cookies) put(k, v) }
                })
            } catch (e: Exception) {
                Log.w(TAG, "Handing a Takeout part to the core failed: ${e.javaClass.simpleName}")
            }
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
                m != null -> {
                    status.text = "Part ${index + 1} is downloading in most (${handed.size} so far). Tap Download on the next part, or close this " +
                        "when all are handed over; progress is also in Settings → People & contacts → Google Photos."
                    web.loadUrl(m)
                }
                next < links.size -> {
                    status.text = "Part ${handed.size} of ${links.size} is downloading in most. Opening the next part…"
                    web.loadUrl(inAccount(links[next]))
                }
                else -> status.text = "All ${links.size} parts are downloading in most. You can close this; progress is in Settings → People & contacts → Google Photos."
            }
        }
    }

    /** This export's parts as the core reports them: state, bytes and photos read. */
    private fun refreshProgress() {
        val app = applicationContext
        worker.execute {
            val lines = runCatching {
                val st = AndroidCore.callBlocking("gphotos.status", buildJsonObject { }) as? JsonObject
                val mine = (st?.get("parts") as? JsonArray).orEmpty().mapNotNull { it as? JsonObject }
                    .filter { (it["export_id"] as? JsonPrimitive)?.content == exportId }
                doneParts = mine.filter { (it["state"] as? JsonPrimitive)?.content == "done" }
                    .mapNotNull { (it["index"] as? JsonPrimitive)?.intOrNull }.toSet()
                mine
                    .sortedBy { (it["index"] as? JsonPrimitive)?.intOrNull ?: 0 }
                    .map { pt ->
                        fun str(k: String) = (pt[k] as? JsonPrimitive)?.content.orEmpty()
                        fun num(k: String) = (pt[k] as? JsonPrimitive)?.longOrNull ?: 0L
                        val mb = num("bytes") / (1024 * 1024)
                        val of = if (num("size") > 0) " of ${num("size") / (1024 * 1024)} MB" else " MB"
                        val err = str("error").takeIf { it.isNotBlank() }?.let { " · $it" }.orEmpty()
                        "Part ${(num("index") + 1)}: ${str("state")} · $mb$of · ${num("sidecars")} photos$err"
                    }
            }.getOrDefault(emptyList())
            if (app != null) runOnUiThread { if (!isFinishing) progress.text = lines.joinToString("\n") }
        }
    }

    override fun onDestroy() {
        main.removeCallbacks(poll)
        if (::web.isInitialized) {
            web.stopLoading()
            web.destroy()
            expireGoogleCookies()
        }
        super.onDestroy()
    }

    /** Expires the browser's Google cookies, so the sign-in is not kept on the phone. */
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
