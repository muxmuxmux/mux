package io.most.shared

import androidx.compose.foundation.layout.Column
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.graphics.Color
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Email rendering (email.md, Rendering): the core prepares the HTML (cid: images inlined, quoted
// history split off, the CSP to render under); the app sanitizes it and renders it in the platform's
// web engine with JavaScript, file and content access off.

/** The core's `email.html` answer (sources/gmail.Rendered). */
@Serializable
data class EmailRendered(
    val html: String = "",
    val quoted: String = "",
    val plain: Boolean = false,
    val text: String = "",
    val quotedText: String = "",
    val csp: String = "",
    val remoteImages: Boolean = false,
)

@Serializable
data class EmailRenderResponse(
    val rendered: EmailRendered = EmailRendered(),
    val remoteAllowed: Boolean = false,
    val alwaysRemote: Boolean = false,
)

suspend fun Api.emailRender(itemId: Long, allowRemote: Boolean): EmailRenderResponse =
    client.request("email.html", buildJsonObject { put("item_id", itemId); put("allow_remote", allowRemote) })

/** Approves (or withdraws) remote images for the people or senders of these emails. */
suspend fun Api.emailRemoteImages(itemIds: Collection<Long>, always: Boolean) {
    client.call("email.remote_images", buildJsonObject {
        put("item_ids", kotlinx.serialization.json.JsonArray(itemIds.map { kotlinx.serialization.json.JsonPrimitive(it) }))
        put("always", always)
    })
}

@Serializable
data class RemoteImagesStatus(val alwaysRemote: Boolean = false)

/** A person's remote-image approval, for the contact profile; [revoke] withdraws it. */
suspend fun Api.emailRemoteImagesPerson(personId: Long, revoke: Boolean = false): RemoteImagesStatus =
    client.request("email.remote_images_person", buildJsonObject { put("person_id", personId); put("revoke", revoke) })

/**
 * Sanitizes untrusted email HTML with the platform's sanitizer (OWASP Java HTML Sanitizer on the
 * JVM): scripts, forms, frames, event handlers and unsafe URLs go; layout tables and safe inline
 * styles stay; tracking pixels are removed.
 */
expect fun sanitizeEmailHtml(html: String): String

/**
 * One email in the platform web view. [inline] views fit their content to their width (scaling it by
 * [zoom], and reporting a better fit through [onZoom]), are as tall as their content (reported through
 * [onHeight] in pixels), take no gestures but taps, and call [onPinch] on a two-finger pinch; the
 * full-screen view scrolls and pinch-zooms. Links are never followed in the view: they go to [onLink].
 */
@Composable
expect fun EmailWebView(
    document: String,
    allowRemote: Boolean,
    inline: Boolean,
    heightPx: Int,
    onHeight: (Int) -> Unit,
    onLink: (String) -> Unit,
    modifier: Modifier,
    zoom: Float = 1f,
    onZoom: (Float) -> Unit = {},
    onPinch: () -> Unit = {},
)

/**
 * The document scaled by CSS zoom so content wider than the view fits its width (email.md, Fit to
 * width); sideways overflow left after scaling is clipped.
 */
fun withZoom(document: String, zoom: Float): String {
    if (zoom >= 0.999f) return document
    val z = ((zoom * 1000).toInt() / 1000.0).toString()
    val style = "<style>html{zoom:$z;}html,body{overflow-x:hidden;}</style>"
    val at = document.indexOf("</head>")
    return if (at < 0) style + document else document.substring(0, at) + style + document.substring(at)
}

/** Wraps sanitized HTML in a page with the core's CSP, the device-width viewport and a light card. */
fun buildEmailDocument(sanitizedBody: String, csp: String): String = buildString {
    append("<!doctype html><html><head><meta charset=\"utf-8\">")
    append("<meta http-equiv=\"Content-Security-Policy\" content=\"").append(escapeAttr(csp)).append("\">")
    append("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">")
    append("<meta name=\"color-scheme\" content=\"light\">")
    // Emails are designed for a light background: they render on a light card in both themes.
    // The page is as tall as its content, never as tall as the view (email.md, Measuring).
    append("<style>html,body{margin:0;padding:0;background:#ffffff;color:#202124;height:auto!important;min-height:0!important;}")
    append("body{padding:8px;font-family:sans-serif;font-size:15px;line-height:1.4;word-wrap:break-word;overflow-wrap:anywhere;}")
    // Fit the bubble's width: images shrink, long words and URLs wrap, even inside table cells.
    append("img{max-width:100%;height:auto;}pre{white-space:pre-wrap;}td,th,a{overflow-wrap:anywhere;word-break:break-word;}")
    append("blockquote{margin:0 0 0 8px;padding-left:8px;border-left:2px solid #ccc;}</style>")
    append("</head><body>").append(sanitizedBody).append("</body></html>")
}

private fun escapeAttr(s: String) = s.replace("&", "&amp;").replace("\"", "&quot;").replace("<", "&lt;")

/** A ready-to-render email: the documents for the body and the quoted history. */
data class PreparedEmail(val body: String, val quoted: String?, val response: EmailRenderResponse)

/**
 * Prepared emails by item and remote-image choice, so scrolling back to a bubble neither asks the core
 * again nor sanitizes again, and measured heights, so a recreated view starts at its real size.
 */
object EmailRenderCache {
    private const val MAX = 64
    private val prepared = LinkedHashMap<String, PreparedEmail>(16, 0.75f, true)
    private val heights = HashMap<String, Pair<Int, Int>>()
    private val zooms = HashMap<String, Pair<Int, Float>>()

    /** The zoom that fitted an email view to about this width this session. */
    fun zoom(key: String, widthDp: Int): Float? = zooms[key]?.takeIf { kotlin.math.abs(it.first - widthDp) <= 8 }?.second

    fun setZoom(key: String, widthDp: Int, zoom: Float) {
        zooms[key] = widthDp to zoom
    }

    fun get(key: String): PreparedEmail? = prepared[key]

    /** Forgets prepared emails after approvals changed, so they are fetched again. */
    fun clearPrepared() = prepared.clear()

    fun put(key: String, value: PreparedEmail) {
        prepared[key] = value
        while (prepared.size > MAX) prepared.remove(prepared.keys.first())
    }

    /** The settled height in dp of an email view at about this width, if one was measured this session. */
    fun height(key: String, widthDp: Int): Int? =
        heights[key]?.takeIf { kotlin.math.abs(it.first - widthDp) <= 24 }?.second

    fun setHeight(key: String, widthDp: Int, heightDp: Int) {
        heights[key] = widthDp to heightDp
    }
}

/** Fetches, sanitizes and wraps an email off the main thread. */
suspend fun prepareEmail(api: Api, itemId: Long, allowRemote: Boolean): PreparedEmail {
    val key = "$itemId/$allowRemote"
    EmailRenderCache.get(key)?.let { return it }
    val resp = api.emailRender(itemId, allowRemote)
    val r = resp.rendered
    val prepared = withContext(Dispatchers.Default) {
        if (r.plain) {
            PreparedEmail("", null, resp)
        } else {
            PreparedEmail(
                buildEmailDocument(sanitizeEmailHtml(r.html), r.csp),
                r.quoted.takeIf { it.isNotBlank() }?.let { buildEmailDocument(sanitizeEmailHtml(it), r.csp) },
                resp,
            )
        }
    }
    EmailRenderCache.put(key, prepared)
    return prepared
}

private val urlPattern = Regex("""(?i)\b((?:https?://|www\.)[^\s<>"'()]+[^\s<>"'().,;:!?])""")

/** Finds the URLs in plain text: (range, url to open). */
fun findLinks(text: String): List<Pair<IntRange, String>> = urlPattern.findAll(text).map { m ->
    val raw = m.value
    m.range to if (raw.startsWith("www.", ignoreCase = true)) "https://$raw" else raw
}.toList()

/** Plain text with its URLs as links that report to [onLink] instead of opening directly. */
fun linkify(text: String, onLink: (String) -> Unit): AnnotatedString = buildAnnotatedString {
    var at = 0
    val style = TextLinkStyles(SpanStyle(color = Color(0xFF1A73E8), textDecoration = TextDecoration.Underline))
    for ((range, url) in findLinks(text)) {
        append(text.substring(at, range.first))
        withLink(LinkAnnotation.Clickable(url, style) { onLink(url) }) { append(text.substring(range)) }
        at = range.last + 1
    }
    append(text.substring(at))
}

/** Shows a link's real address before opening it in the system browser (email.md, Rendering). */
@Composable
fun LinkConfirmDialog(url: String?, onDismiss: () -> Unit) {
    if (url == null) return
    val uriHandler = LocalUriHandler.current
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("Open link?") },
        text = { Column { Text(url, style = MaterialTheme.typography.bodyMedium) } },
        confirmButton = {
            TextButton(onClick = { onDismiss(); runCatching { uriHandler.openUri(url) } }) { Text("Open") }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text("Cancel") } },
    )
}

/** The version of the email height measurement; heights stored by an older one are measured again. */
const val VIEW_HEIGHT_VERSION = "v2"

/** The key a measured height is stored under for a part and remote-image choice. */
fun viewHeightKey(part: String, allowRemote: Boolean) = "$VIEW_HEIGHT_VERSION:$part/$allowRemote"

/** The tallest an inline HTML email shows (email.md, Maximum height): 60% of the screen, at most 480 dp. */
fun inlineEmailCapDp(screenHeightDp: Float): Float = minOf(480f, screenHeightDp * 0.6f).coerceAtLeast(160f)
