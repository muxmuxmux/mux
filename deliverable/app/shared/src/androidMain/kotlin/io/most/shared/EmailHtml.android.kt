package io.most.shared

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Color
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.viewinterop.AndroidView
import java.io.ByteArrayInputStream
import kotlin.math.ceil

/** What a pooled WebView currently shows and whom it reports to. */
private class EmailViewState {
    var document: String? = null
    var allowRemote = false
    var zoom = 1f
    var fitPasses = 0
    var scale = 1f
    var inline = true
    var onHeight: (Int) -> Unit = {}
    var onLink: (String) -> Unit = {}
    var onLinkLongPress: (String) -> Unit = {}
    var onZoom: (Float) -> Unit = {}
}

/** A WebView that tells how wide its content is, to fit it to the view (email.md, Fit to width). */
private class FitWebView(context: Context) : WebView(context) {
    fun contentWidthPx(): Int = computeHorizontalScrollRange()

    // Inline views never scroll: the page is fitted, and the timeline owns all drags.
    var noScroll = true

    override fun scrollTo(x: Int, y: Int) {
        if (noScroll) super.scrollTo(0, 0) else super.scrollTo(x, y)
    }

    override fun overScrollBy(
        deltaX: Int, deltaY: Int, scrollX: Int, scrollY: Int, scrollRangeX: Int, scrollRangeY: Int,
        maxOverScrollX: Int, maxOverScrollY: Int, isTouchEvent: Boolean,
    ): Boolean = if (noScroll) false else
        super.overScrollBy(deltaX, deltaY, scrollX, scrollY, scrollRangeX, scrollRangeY, maxOverScrollX, maxOverScrollY, isTouchEvent)
}

/**
 * The email in a sandboxed WebView (email.md, Rendering): JavaScript, file and content access and
 * storage are off; network loads are blocked unless remote images were allowed; links are never
 * followed inside. Inline views lay out at their own width, are scaled by CSS zoom when the content is
 * wider, report their height, take no touch of their own (a Compose layer above forwards taps and turns
 * a pinch into [onPinch], so drags always scroll the list), and are reused by the list (onReset).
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
    zoom: Float,
    onZoom: (Float) -> Unit,
    onPinch: () -> Unit,
    onLinkLongPress: (String) -> Unit,
) {
    val heightCb = rememberUpdatedState(onHeight)
    val linkCb = rememberUpdatedState(onLink)
    val longLinkCb = rememberUpdatedState(onLinkLongPress)
    val zoomCb = rememberUpdatedState(onZoom)
    val pinchCb = rememberUpdatedState(onPinch)
    var view by remember { mutableStateOf<FitWebView?>(null) }
    Box(modifier) {
        AndroidView(
            modifier = Modifier.matchParentSize(),
            factory = { ctx ->
                val state = EmailViewState().also { it.inline = inline }
                FitWebView(ctx).apply {
                    tag = state
                    noScroll = inline
                    setBackgroundColor(Color.WHITE)
                    layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
                    isVerticalScrollBarEnabled = !inline
                    isHorizontalScrollBarEnabled = !inline
                    overScrollMode = View.OVER_SCROLL_NEVER
                    if (inline) {
                        isFocusable = false
                        isFocusableInTouchMode = false
                    }
                    settings.apply {
                        javaScriptEnabled = false
                        javaScriptCanOpenWindowsAutomatically = false
                        allowFileAccess = false
                        allowContentAccess = false
                        domStorageEnabled = false
                        setGeolocationEnabled(false)
                        textZoom = 100
                        if (inline) {
                            // Lay out at the view's own width; CSS zoom fits wider content.
                            useWideViewPort = false
                            loadWithOverviewMode = false
                            setSupportZoom(false)
                            builtInZoomControls = false
                        } else {
                            useWideViewPort = true
                            loadWithOverviewMode = true
                            setSupportZoom(true)
                            builtInZoomControls = true
                            displayZoomControls = false
                        }
                    }
                    state.scale = resources.displayMetrics.density
                    // The full-screen view takes touches itself: a long-press on a link shows the link sheet.
                    if (!inline) setOnLongClickListener { v -> linkUnderTouch(v as WebView) { state.onLinkLongPress(it) } }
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
                            val v = view as FitWebView
                            v.postDelayed({
                                if (!state.inline || fit(v, state)) {
                                    measure(v, state)
                                    // Images and fonts settle after the page: measure again shortly.
                                    v.postDelayed({ measure(v, state) }, 300)
                                    v.postDelayed({ measure(v, state) }, 1200)
                                }
                            }, 60)
                        }

                        override fun onScaleChanged(view: WebView, oldScale: Float, newScale: Float) {
                            // Remember the scale only: a measure here could run before the fit to width
                            // and report the page's unscaled height (email.md, Measuring).
                            state.scale = newScale
                        }
                    }
                }
            },
            onReset = { v ->
                // Reused by the list for another email: forget the old one.
                val state = v.tag as EmailViewState
                state.document = null
                v.stopLoading()
            },
            onRelease = { v -> v.destroy() },
            update = { v ->
                view = v
                val state = v.tag as EmailViewState
                state.onHeight = { heightCb.value(it) }
                state.onLink = { linkCb.value(it) }
                state.onLinkLongPress = { longLinkCb.value(it) }
                state.onZoom = { zoomCb.value(it) }
                if (state.document != document || state.allowRemote != allowRemote || (inline && state.zoom != zoom)) {
                    state.document = document
                    state.allowRemote = allowRemote
                    state.zoom = zoom
                    state.fitPasses = 0
                    v.settings.blockNetworkLoads = !allowRemote
                    v.loadDataWithBaseURL(null, if (inline) withZoom(document, zoom) else document, "text/html", "utf-8", null)
                }
            },
        )
        if (inline) {
            // The inline web view takes no gestures: one-finger drags fall through to the timeline,
            // a tap is handed to the page (links), and a pinch opens the full-screen viewer.
            Box(
                Modifier.matchParentSize()
                    .pointerInput(Unit) {
                        detectTapGestures(
                            onTap = { at -> view?.let { tap(it, at.x, at.y) } },
                            onLongPress = { at -> view?.let { v -> longPress(v, at.x, at.y) { longLinkCb.value(it) } } },
                        )
                    }
                    .pointerInput(Unit) {
                        awaitEachGesture {
                            awaitFirstDown(requireUnconsumed = false)
                            var scale = 1f
                            while (true) {
                                val event = awaitPointerEvent()
                                if (event.changes.count { it.pressed } >= 2) {
                                    scale *= event.calculateZoom()
                                    if (scale > 1.08f || scale < 0.92f) {
                                        event.changes.forEach { it.consume() }
                                        pinchCb.value()
                                        break
                                    }
                                }
                                if (event.changes.none { it.pressed }) break
                            }
                        }
                    },
            )
        }
    }
}

/** Hands a tap to the page, so links work while the view itself takes no touches. */
private fun tap(v: WebView, x: Float, y: Float) {
    val t = SystemClock.uptimeMillis()
    val down = MotionEvent.obtain(t, t, MotionEvent.ACTION_DOWN, x, y, 0)
    val up = MotionEvent.obtain(t, t + 40, MotionEvent.ACTION_UP, x, y, 0)
    v.dispatchTouchEvent(down)
    v.dispatchTouchEvent(up)
    down.recycle()
    up.recycle()
}

/**
 * A long-press on the inline view: a touch is put down where the finger is, so the page reports the
 * link under it, then cancelled, so nothing opens.
 */
private fun longPress(v: WebView, x: Float, y: Float, onLink: (String) -> Unit) {
    val t = SystemClock.uptimeMillis()
    val down = MotionEvent.obtain(t, t, MotionEvent.ACTION_DOWN, x, y, 0)
    v.dispatchTouchEvent(down)
    down.recycle()
    v.postDelayed({
        linkUnderTouch(v, onLink)
        val now = SystemClock.uptimeMillis()
        val cancel = MotionEvent.obtain(t, now, MotionEvent.ACTION_CANCEL, x, y, 0)
        v.dispatchTouchEvent(cancel)
        cancel.recycle()
    }, 120)
}

/** Reports the link under the last touch, if any; true when there was one. */
private fun linkUnderTouch(v: WebView, onLink: (String) -> Unit): Boolean {
    val hit = v.hitTestResult
    return when (hit.type) {
        WebView.HitTestResult.SRC_ANCHOR_TYPE -> {
            hit.extra?.takeIf { it.isNotBlank() }?.let(onLink)
            hit.extra != null
        }
        WebView.HitTestResult.SRC_IMAGE_ANCHOR_TYPE -> {
            // The extra is the image; the link's address comes from the focused node.
            val msg = Handler(Looper.getMainLooper()) { m ->
                m.data.getString("url")?.takeIf { it.isNotBlank() }?.let(onLink)
                true
            }.obtainMessage()
            v.requestFocusNodeHref(msg)
            true
        }
        else -> false
    }
}

/**
 * Fits the page to the view's width: when the content is wider, the page reloads scaled by CSS zoom
 * (at most twice, the second pass correcting rounding). Returns true when it fits.
 */
private fun fit(v: FitWebView, state: EmailViewState): Boolean {
    val doc = state.document ?: return true
    val width = v.width
    val content = v.contentWidthPx()
    if (width <= 0 || content <= width + 1 || state.fitPasses >= 2) return true
    state.fitPasses++
    state.zoom = (state.zoom * width / content).coerceIn(0.2f, 1f)
    state.onZoom(state.zoom)
    v.loadDataWithBaseURL(null, withZoom(doc, state.zoom), "text/html", "utf-8", null)
    return false
}

private fun measure(view: WebView, state: EmailViewState) {
    val h = view.contentHeight
    if (h <= 0) return
    state.onHeight(ceil(h * state.scale).toInt())
}
