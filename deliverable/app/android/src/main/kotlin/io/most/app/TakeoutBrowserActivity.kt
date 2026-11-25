package io.most.app

import android.annotation.SuppressLint
import android.app.Activity
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.util.Log
import android.view.ViewGroup
import android.webkit.CookieManager
import android.webkit.URLUtil
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.LinearLayout
import android.widget.TextView
import kotlinx.serialization.json.buildJsonObject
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
        private const val TAG = "most"
        private val GOOGLE_HOSTS = listOf("https://google.com", "https://www.google.com", "https://accounts.google.com",
            "https://takeout.google.com", "https://takeout-download.usercontent.google.com", "https://usercontent.google.com")
    }

    private val worker = Executors.newSingleThreadExecutor()
    private lateinit var web: WebView
    private lateinit var status: TextView
    private var links: List<String> = emptyList()
    private var exportId = ""
    private var next = 0
    private val handed = HashSet<Int>()

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        links = intent.getStringArrayListExtra(EXTRA_LINKS).orEmpty().filter { Uri.parse(it).host == "takeout.google.com" }
        exportId = intent.getStringExtra(EXTRA_EXPORT).orEmpty()
        if (links.isEmpty()) {
            finish()
            return
        }
        status = TextView(this).apply {
            setPadding(32, 24, 32, 24)
            text = "Sign in to Google below. most then downloads each part and reads only the photos' details."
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
        web.webViewClient = object : WebViewClient() {
            override fun onPageFinished(view: WebView, url: String) {
                if (url.contains("disallowed_useragent")) {
                    status.setTextColor(Color.RED)
                    status.text = "Google won't sign in inside most's browser. Download the parts in your browser into a watched folder instead."
                }
            }
        }
        web.setDownloadListener { url, userAgent, contentDisposition, mimeType, contentLength -> onDownload(url, userAgent, contentDisposition, mimeType, contentLength) }
        setContentView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(bar)
            addView(web, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        })
        web.loadUrl(links[0])
    }

    /** One part's download, captured: everything goes to the core, which streams it. */
    private fun onDownload(url: String, userAgent: String, contentDisposition: String?, mimeType: String?, length: Long) {
        val index = Uri.parse(links.getOrNull(next) ?: "").getQueryParameter("i")?.toIntOrNull() ?: next
        if (!handed.add(index)) return
        val name = URLUtil.guessFileName(url, contentDisposition, mimeType)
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
            if (next < links.size) {
                status.text = "Part ${handed.size} of ${links.size} is downloading in most. Opening the next part…"
                web.loadUrl(links[next])
            } else {
                status.text = "All ${links.size} parts are downloading in most. You can close this; progress is in Settings → Google Photos."
            }
        }
    }

    override fun onDestroy() {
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
