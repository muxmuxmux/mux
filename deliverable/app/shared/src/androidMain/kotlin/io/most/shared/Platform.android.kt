package io.most.shared

import android.annotation.SuppressLint
import android.graphics.BitmapFactory
import android.net.Uri
import android.text.format.DateUtils
import android.webkit.CookieManager
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import java.text.DateFormat
import java.util.Date

actual fun decodeImage(bytes: ByteArray): ImageBitmap? =
    BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()

actual fun loadImageFile(path: String, maxSize: Int): ImageBitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(path, bounds)
    if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
    var sample = 1
    while (maxOf(bounds.outWidth, bounds.outHeight) / (sample * 2) >= maxSize) sample *= 2
    val opts = BitmapFactory.Options().apply { inSampleSize = sample }
    return BitmapFactory.decodeFile(path, opts)?.asImageBitmap()
}

actual fun formatTime(ts: Long, withTime: Boolean): String {
    if (ts <= 0) return ""
    val date = Date(ts)
    return when {
        DateUtils.isToday(ts) -> DateFormat.getTimeInstance(DateFormat.SHORT).format(date)
        withTime -> DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT).format(date)
        else -> DateFormat.getDateInstance(DateFormat.SHORT).format(date)
    }
}

@Composable
actual fun PlatformBackHandler(enabled: Boolean, onBack: () -> Unit) {
    BackHandler(enabled = enabled, onBack = onBack)
}

/**
 * Collects the cookie (and local storage) fields of a bridgev2 cookies step. When every required
 * field is present and the URL matches wait_for_url_pattern, the values are submitted.
 * Request-header/body sources and extract_js promises are not supported yet.
 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
actual fun CookieLoginView(params: CookiesParams, onCookies: (Map<String, String>) -> Unit, onCancel: () -> Unit) {
    val submitted = remember(params.url) { booleanArrayOf(false) }
    Column(Modifier.fillMaxSize()) {
        Text("Log in below. most reads only the login cookies the network's bridge needs.", style = MaterialTheme.typography.bodySmall)
        AndroidView(
            modifier = Modifier.fillMaxWidth().weight(1f),
            factory = { ctx ->
                CookieManager.getInstance().setAcceptCookie(true)
                WebView(ctx).apply {
                    settings.javaScriptEnabled = true
                    settings.domStorageEnabled = true
                    // Bridges ask for a desktop user agent, so the page is laid out wide: fit it to the
                    // screen and allow pinch zoom, or its buttons end up off screen.
                    settings.useWideViewPort = true
                    settings.loadWithOverviewMode = true
                    settings.setSupportZoom(true)
                    settings.builtInZoomControls = true
                    settings.displayZoomControls = false
                    if (params.userAgent.isNotBlank()) settings.userAgentString = params.userAgent
                    CookieManager.getInstance().setAcceptThirdPartyCookies(this, true)
                    webViewClient = object : WebViewClient() {
                        override fun onPageFinished(view: WebView, url: String) {
                            if (submitted[0]) return
                            collect(view, url, params) { values ->
                                if (!submitted[0]) {
                                    submitted[0] = true
                                    onCookies(values)
                                }
                            }
                        }
                    }
                    loadUrl(params.url)
                }
            },
        )
        OutlinedButton(onClick = onCancel, modifier = Modifier.padding(top = 8.dp)) { Text("Cancel") }
    }
}

private fun collect(view: WebView, url: String, params: CookiesParams, done: (Map<String, String>) -> Unit) {
    if (params.waitForUrlPattern.isNotBlank() && !Regex(params.waitForUrlPattern).containsMatchIn(url)) return
    val values = mutableMapOf<String, String>()
    val pendingStorage = mutableListOf<Pair<String, String>>()
    for (field in params.fields) {
        for (src in field.sources) {
            when (src.type) {
                "cookie" -> {
                    val domain = src.cookieDomain.ifBlank { Uri.parse(params.url).host.orEmpty() }.trimStart('.')
                    val all = CookieManager.getInstance().getCookie("https://$domain/") ?: continue
                    all.split(';').map { it.trim() }.firstOrNull { it.startsWith(src.name + "=") }?.let {
                        values[field.id] = Uri.decode(it.substringAfter('='))
                    }
                }
                "local_storage" -> pendingStorage += field.id to src.name
            }
            if (values.containsKey(field.id)) break
        }
    }
    fun finish() {
        if (params.fields.filter { it.required }.all { !values[it.id].isNullOrEmpty() }) done(values)
    }
    if (pendingStorage.isEmpty()) {
        finish(); return
    }
    var remaining = pendingStorage.size
    for ((id, key) in pendingStorage) {
        view.evaluateJavascript("(function(){try{return localStorage.getItem(${quoteJs(key)});}catch(e){return null;}})()") { raw ->
            val v = raw?.takeIf { it != "null" }?.removeSurrounding("\"")
            if (!v.isNullOrEmpty() && !values.containsKey(id)) values[id] = v
            remaining--
            if (remaining == 0) finish()
        }
    }
}

private fun quoteJs(s: String) = "\"" + s.replace("\\", "\\\\").replace("\"", "\\\"") + "\""
