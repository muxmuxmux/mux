package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import kotlinx.serialization.Serializable

internal data class BrowserPage(
    val url: String = "",
    val title: String = "",
    val generation: Long = 0,
    val loading: Boolean = false,
    val canBack: Boolean = false,
    val canForward: Boolean = false,
    val error: String? = null,
)

internal interface BrowserEngine {
    val page: State<BrowserPage>
    fun load(url: String)
    fun back()
    fun forward()
    fun reload()
    fun scroll(direction: Int)
    fun stop()
    fun retainShownViewport(retain: Boolean) {}
    fun refreshPage() {}
    /** Runs an app-owned script. Returns its JSON string, without platform-specific wrapping. */
    suspend fun evaluate(script: String): String?
    fun close()
}

@Serializable
internal data class BrowserPublicPage(
    val url: String,
    val title: String,
    val text: String = "",
    val action: String = "",
    val loading: Boolean = false,
    val error: String? = null,
)

/** An assistant snapshot is data held by Browser, without a scripting or network engine. */
internal class BrowserPublicSnapshot : BrowserEngine {
    private val state = mutableStateOf(BrowserPage())
    val content = mutableStateOf("")
    val activity = mutableStateOf<List<String>>(emptyList())
    override val page: State<BrowserPage> get() = state

    fun show(snapshot: BrowserPublicPage) {
        val origin = browserOrigin(snapshot.url) ?: return
        val host = origin.removePrefix("https://")
        val current = state.value
        val label = when (snapshot.action) {
            "search_web" -> if (snapshot.loading) "Searching the web" else "Read web search results"
            "open_web" -> if (snapshot.loading) "Opening $host" else "Opened and read $host"
            "follow_web" -> if (snapshot.loading) "Following a link to $host" else "Followed a link and read $host"
            else -> null
        }
        val step = snapshot.error ?: label
        if (step != null) {
            val prior = if (current.loading && !snapshot.loading) activity.value.dropLast(1) else activity.value
            activity.value = (prior + step).takeLast(8)
        }
        state.value = BrowserPage(url = snapshot.url, title = snapshot.title, loading = snapshot.loading,
            error = snapshot.error, generation = state.value.generation + 1)
        content.value = snapshot.text
    }

    override fun load(url: String) {}
    override fun back() {}
    override fun forward() {}
    override fun reload() {}
    override fun scroll(direction: Int) {}
    override fun stop() {}
    override suspend fun evaluate(script: String): String? = null
    fun clearActivity() { activity.value = emptyList() }
    override fun close() {
        content.value = ""
        clearActivity()
    }
}

@Composable
internal expect fun rememberBrowserEngineFactory(): (() -> BrowserEngine)?

@Composable
internal expect fun BrowserEngineView(engine: BrowserEngine, modifier: Modifier)

private val webAddress = Regex("https://([a-zA-Z0-9-]+(?:\\.[a-zA-Z0-9-]+)+)(?::443)?(?:[/?#][^\\s\\\\]*)?", RegexOption.IGNORE_CASE)
private val publicSuffix = Regex("[a-z]{2,63}|xn--[a-z0-9-]{2,59}")
private val localSuffixes = setOf("local", "localhost", "internal", "lan", "home", "invalid", "test", "example", "onion")

internal fun browserAddress(raw: String): String? {
    val input = raw.trim()
    if (input.isEmpty() || input.length > 2048 || input.any { it.isISOControl() }) return null
    val url = if (input.startsWith("https://", ignoreCase = true)) input else "https://$input"
    val host = webAddress.matchEntire(url)?.groupValues?.get(1)?.lowercase() ?: return null
    val labels = host.split('.')
    val suffix = labels.last()
    if (host.length > 253 || suffix in localSuffixes || !publicSuffix.matches(suffix) ||
        labels.any { it.length > 63 || it.startsWith('-') || it.endsWith('-') }) return null
    return "https://" + url.substring(8)
}

internal fun browserOrigin(address: String): String? {
    val match = browserAddress(address)?.let(webAddress::matchEntire) ?: return null
    return "https://${match.groupValues[1].lowercase()}"
}
