package io.most.shared

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import java.awt.Window
import kotlin.math.ceil
import kotlin.math.floor

private object MacBrowserNative {
    external fun create(): Long
    external fun attach(handle: Long, owner: Window, jawt: String): Boolean
    external fun place(handle: Long, x: Int, y: Int, width: Int, height: Int): Boolean
    external fun state(handle: Long): String?
    external fun command(handle: Long, operation: String, value: String)
    external fun startEvaluation(handle: Long, generation: Long, script: String): Long
    external fun takeEvaluation(handle: Long, evaluation: Long): String?
    external fun clearEvaluation(handle: Long, evaluation: Long)
    external fun close(handle: Long)
}

private data class BrowserFrame(val x: Int, val y: Int, val width: Int, val height: Int)

/** Leave the floating chat and its input on the Compose layer. */
internal fun macBrowserViewport(bounds: Rect, overlays: List<Rect>): Rect? {
    var free = listOf(bounds).filter { it.width > 0 && it.height > 0 }
    for (overlay in overlays) {
        free = free.flatMap { region ->
            val clash = region.intersect(overlay)
            if (clash.width <= 0 || clash.height <= 0) listOf(region) else listOf(
                Rect(region.left, region.top, clash.left, region.bottom),
                Rect(clash.right, region.top, region.right, region.bottom),
                Rect(region.left, region.top, region.right, clash.top),
                Rect(region.left, clash.bottom, region.right, region.bottom),
            ).filter { it.width > 0 && it.height > 0 }
        }
    }
    return free.maxByOrNull { it.width * it.height }
}

private fun Rect.frame(density: Float): BrowserFrame? {
    if (!listOf(left, top, right, bottom).all { it.isFinite() }) return null
    val x = ceil(left / density).toInt()
    val y = ceil(top / density).toInt()
    val width = floor(right / density).toInt() - x
    val height = floor(bottom / density).toInt() - y
    return BrowserFrame(x, y, width, height).takeIf { width > 0 && height > 0 }
}

private class MacBrowserEngine : BrowserEngine {
    private var handle = MacBrowserNative.create()
    private val current = mutableStateOf(BrowserPage(error = if (handle == 0L) "Browser is unavailable." else null))
    private var placed: BrowserFrame? = null
    private var binder: Any? = null
    private var attached: Window? = null
    override val page: State<BrowserPage> = current

    override fun refreshPage() {
        if (handle == 0L) return
        val state = MacBrowserNative.state(handle) ?: return
        runCatching {
            val decoded = Json.parseToJsonElement(state).jsonObject
            fun bool(name: String) = decoded[name]?.jsonPrimitive?.booleanOrNull == true
            fun text(name: String) = decoded[name]?.jsonPrimitive?.contentOrNull
            BrowserPage(url = text("url").orEmpty(), title = text("title").orEmpty(),
                generation = decoded["generation"]?.jsonPrimitive?.longOrNull ?: 0,
                loading = bool("loading"), canBack = bool("canBack"), canForward = bool("canForward"), error = text("error"))
        }.onSuccess { current.value = it }
    }

    fun show(binding: Any, owner: Window, frame: BrowserFrame?) {
        if (handle == 0L) return
        if (binder !== binding) {
            hide()
            binder = binding
        }
        if (frame == null) {
            hide()
            return
        }
        if (!owner.isDisplayable) {
            hide()
            attached = null
            return
        }
        if (attached !== owner) {
            hide()
            attached = owner.takeIf { MacBrowserNative.attach(handle, it, MacEmailNative.jawt) }
        }
        if (attached === owner && placed != frame) {
            placed = frame.takeIf { MacBrowserNative.place(handle, it.x, it.y, it.width, it.height) }
        }
    }

    private fun hide() {
        if (handle != 0L && placed != null) MacBrowserNative.place(handle, 0, 0, 0, 0)
        placed = null
    }

    fun hide(binding: Any) {
        if (binder !== binding) return
        hide()
        binder = null
    }

    private fun command(operation: String, value: String = "") {
        if (handle == 0L) return
        MacBrowserNative.command(handle, operation, value)
        refreshPage()
    }

    override fun load(url: String) = command("load", browserAddress(url).orEmpty())
    override fun back() = command("back")
    override fun forward() = command("forward")
    override fun reload() = command("reload")
    override fun scroll(direction: Int) = command(if (direction < 0) "scrollUp" else "scrollDown")
    override fun stop() = command("stop")
    override fun retainShownViewport(retain: Boolean) = command(if (retain) "retainViewport" else "releaseViewport")

    override suspend fun evaluate(script: String): String? {
        val open = handle.takeIf { it != 0L } ?: return null
        val evaluation = MacBrowserNative.startEvaluation(open, current.value.generation, script)
        if (evaluation == 0L) {
            refreshPage()
            return null
        }
        try {
            return withTimeoutOrNull(4_000) {
                var answered: String? = null
                while (open == handle && answered == null) {
                    answered = MacBrowserNative.takeEvaluation(open, evaluation)
                    if (answered == null) delay(20)
                }
                answered?.takeUnless { it.isEmpty() }
            }
        } finally {
            if (open == handle) MacBrowserNative.clearEvaluation(open, evaluation)
            refreshPage()
        }
    }

    override fun close() {
        val open = handle
        handle = 0
        placed = null
        binder = null
        attached = null
        if (open != 0L) MacBrowserNative.close(open)
    }
}

@Composable
internal actual fun rememberBrowserEngineFactory(): (() -> BrowserEngine)? =
    remember { if (MacEmailNative.available) ({ MacBrowserEngine() }) else null }

@Composable
internal actual fun BrowserEngineView(engine: BrowserEngine, modifier: Modifier) {
    val browser = engine as? MacBrowserEngine ?: return
    val owner = LocalMacEmailWindow.current
    val active = LocalScreenActive.current
    val footprint = LocalFloatingMuxAIFootprint.current
    val density = LocalDensity.current.density
    var geometry by remember(browser) { mutableStateOf<Rect?>(null) }
    val frame by rememberUpdatedState(geometry?.let {
        macBrowserViewport(it, listOfNotNull(footprint?.bubble, footprint?.panel))?.frame(density)
    })
    Box(modifier.onGloballyPositioned { geometry = it.boundsInWindow() })
    LaunchedEffect(browser, owner, active) {
        if (owner == null || !active) return@LaunchedEffect
        val binding = Any()
        try {
            launch { snapshotFlow { frame }.collect { browser.show(binding, owner, it) } }
            while (true) {
                browser.show(binding, owner, frame)
                browser.refreshPage()
                delay(if (browser.page.value.loading) 100 else 350)
            }
        } finally {
            browser.hide(binding)
        }
    }
}
