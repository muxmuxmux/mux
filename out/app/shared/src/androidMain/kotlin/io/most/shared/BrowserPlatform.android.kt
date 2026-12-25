package io.most.shared

import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Bitmap
import android.os.Message
import android.view.View
import android.view.ViewGroup
import android.webkit.GeolocationPermissions
import android.webkit.PermissionRequest
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.absoluteOffset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.unit.dp
import androidx.webkit.ProfileStore
import androidx.webkit.WebViewCompat
import androidx.webkit.WebViewFeature
import java.util.UUID
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonPrimitive
import kotlin.coroutines.resume

@Composable
internal actual fun rememberBrowserEngineFactory(): (() -> BrowserEngine)? {
    val context = LocalContext.current
    return remember(context) {
        if (WebViewFeature.isFeatureSupported(WebViewFeature.MULTI_PROFILE)) {
            { AndroidBrowserEngine(context) }
        } else null
    }
}

@Composable
internal actual fun BrowserEngineView(engine: BrowserEngine, modifier: Modifier) {
    val browser = engine as AndroidBrowserEngine
    val footprint = LocalFloatingMuxAIFootprint.current
    val density = LocalDensity.current
    var bounds by remember(engine) { mutableStateOf<Rect?>(null) }
    Box(modifier.onGloballyPositioned { bounds = it.boundsInWindow() }) {
        val area = bounds
        val viewport = area?.let {
            browserViewportOutsideOverlays(it, listOfNotNull(footprint?.bubble, footprint?.panel))
        }
        val placement = if (area != null && viewport != null) with(density) {
            Modifier.absoluteOffset((viewport.left - area.left).toDp(), (viewport.top - area.top).toDp())
                .size(viewport.width.toDp(), viewport.height.toDp())
        } else Modifier.size(0.dp)
        AndroidView(factory = {
            (browser.view.parent as? ViewGroup)?.removeView(browser.view)
            browser.view
        }, modifier = placement, update = {
            it.visibility = if (viewport != null) View.VISIBLE else View.INVISIBLE
        })
    }
}

private fun browserViewportOutsideOverlays(bounds: Rect, overlays: List<Rect>): Rect? {
    var visible = listOf(bounds).filter { it.width > 0 && it.height > 0 }
    for (overlay in overlays) {
        visible = visible.flatMap { region ->
            val covered = region.intersect(overlay)
            if (covered.width <= 0 || covered.height <= 0) listOf(region) else listOf(
                Rect(region.left, region.top, covered.left, region.bottom),
                Rect(covered.right, region.top, region.right, region.bottom),
                Rect(region.left, region.top, region.right, covered.top),
                Rect(region.left, covered.bottom, region.right, region.bottom),
            ).filter { it.width > 0 && it.height > 0 }
        }
    }
    return visible.maxByOrNull { it.width * it.height }
}

@SuppressLint("SetJavaScriptEnabled")
private class AndroidBrowserEngine(context: Context) : BrowserEngine {
    companion object {
        private val browserProfileName = Regex("^mux-browser-[a-f0-9-]{36}$")
        private var checkedProfiles = false

        private fun removeOrphanedBrowserProfiles() {
            if (checkedProfiles) return
            checkedProfiles = true
            runCatching {
                val store = ProfileStore.getInstance()
                for (name in store.allProfileNames.filter(browserProfileName::matches)) {
                    runCatching { store.deleteProfile(name) }
                }
            }
        }
    }

    override val page = mutableStateOf(BrowserPage())
    private val profile = "mux-browser-${UUID.randomUUID()}"
    private var closed = false
    private var rendererGone = false
    private var keepViewport = false
    private var shownViewport = IntSize.Zero
    val view = WebView(context)

    init {
        try {
            removeOrphanedBrowserProfiles()
            WebViewCompat.setProfile(view, profile)
        } catch (failure: Exception) {
            view.destroy()
            throw failure
        }
        view.layoutParams = ViewGroup.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT)
        view.addOnLayoutChangeListener { _, left, top, right, bottom, _, _, _, _ ->
            if (view.isShown && right > left && bottom > top) {
                val viewport = IntSize(right - left, bottom - top)
                if (shownViewport != IntSize.Zero && shownViewport != viewport) {
                    page.value = page.value.copy(generation = page.value.generation + 1)
                }
                shownViewport = viewport
            }
        }
        view.settings.apply {
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            javaScriptCanOpenWindowsAutomatically = false
            setSupportMultipleWindows(false)
            setGeolocationEnabled(false)
        }
        view.webChromeClient = object : WebChromeClient() {
            override fun onPermissionRequest(request: PermissionRequest) = request.deny()
            override fun onGeolocationPermissionsShowPrompt(origin: String, callback: GeolocationPermissions.Callback) {
                callback.invoke(origin, false, false)
            }
            override fun onReceivedTitle(view: WebView, title: String?) {
                if (!closed) page.value = page.value.copy(title = title.orEmpty())
            }
        }
        view.setDownloadListener { _, _, _, _, _ -> failure("Downloads aren’t available in Mux Browser.") }
        view.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest): Boolean {
                if (!request.isForMainFrame) return false
                val address = browserAddress(request.url.toString())
                if (address == null) {
                    failure("Only ordinary HTTPS pages can open here.")
                    return true
                }
                begin(address)
                return false
            }

            override fun onPageStarted(view: WebView, url: String, favicon: Bitmap?) {
                val address = browserAddress(url)
                if (address == null) {
                    view.stopLoading()
                    failure("Only ordinary HTTPS pages can open here.")
                    return
                }
                if (page.value.url != address || !page.value.loading) begin(address)
            }

            override fun doUpdateVisitedHistory(view: WebView, url: String, isReload: Boolean) {
                val address = browserAddress(url) ?: return
                if (!closed && page.value.url != address) {
                    page.value = page.value.copy(url = address, generation = page.value.generation + 1,
                        canBack = view.canGoBack(), canForward = view.canGoForward())
                }
            }

            override fun onPageFinished(view: WebView, url: String) {
                val address = browserAddress(url) ?: return
                if (closed || address != view.url || address != page.value.url) return
                page.value = page.value.copy(title = view.title.orEmpty(), loading = false,
                    canBack = view.canGoBack(), canForward = view.canGoForward())
            }

            override fun onFormResubmission(view: WebView, dontResend: Message, resend: Message) {
                dontResend.sendToTarget()
                failure("This page asked to resend a form. Open its address to continue.")
            }

            override fun onRenderProcessGone(view: WebView, detail: RenderProcessGoneDetail): Boolean {
                if (!closed && !rendererGone) {
                    rendererGone = true
                    disposeView()
                    page.value = BrowserPage(generation = page.value.generation + 1,
                        error = "This tab stopped responding. Open a new tab to continue.")
                }
                return true
            }

            override fun onReceivedError(view: WebView, request: WebResourceRequest, error: WebResourceError) {
                if (request.isForMainFrame && request.url.toString() == page.value.url) {
                    failure("Couldn’t load this page.")
                }
            }
        }
    }

    private fun begin(url: String) {
        if (!closed) page.value = page.value.copy(url = url, generation = page.value.generation + 1,
            loading = true, error = null)
    }

    private fun failure(message: String) {
        if (!closed) page.value = page.value.copy(loading = false, error = message,
            generation = page.value.generation + 1)
    }

    override fun load(url: String) {
        if (closed || rendererGone) return
        val address = browserAddress(url) ?: return
        begin(address)
        view.loadUrl(address)
    }

    override fun back() {
        if (!closed && !rendererGone && view.canGoBack()) {
            begin(page.value.url)
            view.goBack()
        }
    }

    override fun forward() {
        if (!closed && !rendererGone && view.canGoForward()) {
            begin(page.value.url)
            view.goForward()
        }
    }

    override fun reload() {
        if (!closed && !rendererGone && page.value.url.isNotEmpty()) {
            begin(page.value.url)
            view.reload()
        }
    }

    override fun scroll(direction: Int) {
        if (viewportReady()) view.scrollBy(0, direction * view.height * 3 / 4)
    }

    override fun retainShownViewport(retain: Boolean) { keepViewport = retain }

    private fun viewportReady(): Boolean {
        if (closed || rendererGone) return false
        if (view.isShown && view.width > 0 && view.height > 0) return true
        if (!keepViewport || view.isAttachedToWindow || shownViewport == IntSize.Zero) return false
        // Retain the last on-screen document viewport without keeping a window or input surface.
        val (width, height) = shownViewport
        if (view.width != width || view.height != height) {
            view.measure(View.MeasureSpec.makeMeasureSpec(width, View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(height, View.MeasureSpec.EXACTLY))
            view.layout(0, 0, width, height)
        }
        return true
    }

    override fun stop() {
        if (!closed && !rendererGone) {
            view.stopLoading()
            if (page.value.loading) failure("Page loading stopped.")
        }
    }

    override suspend fun evaluate(script: String): String? = suspendCancellableCoroutine { continuation ->
        if (!viewportReady() || page.value.loading || page.value.error != null) {
            continuation.resume(null)
        } else {
            view.evaluateJavascript(script) { raw ->
                if (continuation.isActive) {
                    val value = runCatching { Json.parseToJsonElement(raw.orEmpty()) as? JsonPrimitive }.getOrNull()
                    continuation.resume(value?.takeIf { it.isString }?.content)
                }
            }
        }
    }

    override fun close() {
        if (closed) return
        closed = true
        if (!rendererGone) {
            view.stopLoading()
            disposeView()
        }
    }

    private fun disposeView() {
        (view.parent as? ViewGroup)?.removeView(view)
        view.destroy()
        runCatching { ProfileStore.getInstance().deleteProfile(profile) }
    }
}
