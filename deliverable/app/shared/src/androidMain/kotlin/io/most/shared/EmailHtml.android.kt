package io.most.shared

import android.annotation.SuppressLint
import android.graphics.Color
import android.view.View
import android.view.ViewGroup
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.ui.Modifier
import androidx.compose.ui.viewinterop.AndroidView
import java.io.ByteArrayInputStream
import kotlin.math.ceil

/** What a pooled WebView currently shows and whom it reports to. */
private class EmailViewState {
    var document: String? = null
    var allowRemote = false
    var scale = 1f
    var onHeight: (Int) -> Unit = {}
    var onLink: (String) -> Unit = {}
}

/**
 * The email in a sandboxed WebView (email.md, Rendering): JavaScript, file and content access and
 * storage are off; network loads are blocked unless remote images were allowed; links are never
 * followed inside. Inline views report their content height and are reused by the list (onReset),
 * so a long thread keeps a handful of WebViews alive instead of one per email.
 */
@SuppressLint("SetJavaScriptEnabled")
@Composable
actual fun EmailWebView(
    document: String,
    allowRemote: Boolean,
    inline: Boolean,
    heightPx: Int,
    onHeight: (Int) -> Unit,
    onLink: (String) -> Unit,
    modifier: Modifier,
) {
    val heightCb = rememberUpdatedState(onHeight)
    val linkCb = rememberUpdatedState(onLink)
    AndroidView(
        modifier = modifier,
        factory = { ctx ->
            val state = EmailViewState()
            WebView(ctx).apply {
                tag = state
                setBackgroundColor(Color.WHITE)
                layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                isVerticalScrollBarEnabled = !inline
                isHorizontalScrollBarEnabled = false
                overScrollMode = View.OVER_SCROLL_NEVER
                settings.apply {
                    javaScriptEnabled = false
                    javaScriptCanOpenWindowsAutomatically = false
                    allowFileAccess = false
                    allowContentAccess = false
                    domStorageEnabled = false
                    setGeolocationEnabled(false)
                    // device-width viewport, scaled down when a newsletter is wider than the screen
                    useWideViewPort = true
                    loadWithOverviewMode = true
                    setSupportZoom(true)
                    builtInZoomControls = !inline // pinch zoom only in the full-screen view
                    displayZoomControls = false
                    textZoom = 100
                }
                state.scale = resources.displayMetrics.density
                webViewClient = object : WebViewClient() {
                    override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                        state.onLink(request.url.toString())
                        return true
                    }

                    override fun shouldInterceptRequest(view: WebView, request: WebResourceRequest): WebResourceResponse? {
                        // Defence in depth behind the CSP and blockNetworkLoads.
                        val scheme = request.url.scheme?.lowercase()
                        val tracker = request.url.host?.lowercase()?.let { h -> EmailSanitizer.trackerHosts.any { h == it || h.endsWith(".$it") } } == true
                        return if ((scheme == "http" || scheme == "https") && (!state.allowRemote || tracker)) {
                            WebResourceResponse("text/plain", "utf-8", ByteArrayInputStream(ByteArray(0)))
                        } else {
                            null
                        }
                    }

                    override fun onPageFinished(view: WebView, url: String?) {
                        measure(view, state)
                        // Images and fonts settle after the page: measure again shortly.
                        view.postDelayed({ measure(view, state) }, 300)
                        view.postDelayed({ measure(view, state) }, 1200)
                    }

                    override fun onScaleChanged(view: WebView, oldScale: Float, newScale: Float) {
                        state.scale = newScale
                        measure(view, state)
                    }
                }
            }
        },
        onReset = { view ->
            // Reused by the list for another email: forget the old one.
            val state = view.tag as EmailViewState
            state.document = null
            view.stopLoading()
        },
        onRelease = { view -> view.destroy() },
        update = { view ->
            val state = view.tag as EmailViewState
            state.onHeight = { heightCb.value(it) }
            state.onLink = { linkCb.value(it) }
            if (state.document != document || state.allowRemote != allowRemote) {
                state.document = document
                state.allowRemote = allowRemote
                view.settings.blockNetworkLoads = !allowRemote
                view.loadDataWithBaseURL(null, document, "text/html", "utf-8", null)
            }
        },
    )
}

private fun measure(view: WebView, state: EmailViewState) {
    val h = view.contentHeight
    if (h <= 0) return
    state.onHeight(ceil(h * state.scale).toInt())
}
