package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// GitHub-flavoured markdown rendered natively (github.md "Rendering"): no web view, so nothing in a
// comment can run or load. Raw HTML tags are dropped with their text kept, images become their alt
// text with a link, and links open only after the user confirms.

/** One block of a markdown body. */
sealed class MdBlock {
    data class Paragraph(val text: String) : MdBlock()
    data class Heading(val level: Int, val text: String) : MdBlock()
    data class Code(val lang: String, val text: String) : MdBlock()
    data class Quote(val text: String) : MdBlock()
    /** A list item; [task] is null for a plain item, else whether its box is ticked. */
    data class ListItem(val ordered: Boolean, val number: Int, val text: String, val task: Boolean?, val depth: Int) : MdBlock()
    data object Rule : MdBlock()
}

private val htmlComment = Regex("(?s)<!--.*?-->")
private val headingRe = Regex("^(#{1,6})\\s+(.*?)\\s*#*\\s*$")
private val bulletRe = Regex("^(\\s*)([-*+])\\s+(.*)$")
private val orderedRe = Regex("^(\\s*)(\\d{1,9})[.)]\\s+(.*)$")
private val taskRe = Regex("^\\[([ xX])]\\s+(.*)$")
private val ruleRe = Regex("^\\s{0,3}([-*_])(\\s*\\1){2,}\\s*$")
private val tagRe = Regex("</?[a-zA-Z][^>]*>")

/** Splits a markdown body into blocks. */
fun parseMarkdown(body: String): List<MdBlock> {
    val out = mutableListOf<MdBlock>()
    val lines = body.replace("\r\n", "\n").replace(htmlComment, "").split("\n")
    var i = 0
    val para = StringBuilder()
    fun flush() {
        val t = para.toString().trim()
        if (t.isNotEmpty()) out += MdBlock.Paragraph(t)
        para.clear()
    }
    while (i < lines.size) {
        val line = lines[i]
        val t = line.trim()
        when {
            t.startsWith("```") || t.startsWith("~~~") -> {
                flush()
                val fence = t.take(3)
                val lang = t.drop(3).trim()
                val code = StringBuilder()
                i++
                while (i < lines.size && !lines[i].trim().startsWith(fence)) {
                    if (code.isNotEmpty()) code.append('\n')
                    code.append(lines[i])
                    i++
                }
                out += MdBlock.Code(lang, code.toString())
            }
            t.isEmpty() -> flush()
            headingRe.matches(t) -> {
                flush()
                val m = headingRe.find(t)!!
                out += MdBlock.Heading(m.groupValues[1].length, m.groupValues[2])
            }
            ruleRe.matches(line) -> { flush(); out += MdBlock.Rule }
            t.startsWith(">") -> {
                flush()
                val quote = StringBuilder()
                while (i < lines.size && lines[i].trim().startsWith(">")) {
                    if (quote.isNotEmpty()) quote.append('\n')
                    quote.append(lines[i].trim().removePrefix(">").removePrefix(" "))
                    i++
                }
                out += MdBlock.Quote(quote.toString())
                continue
            }
            bulletRe.matches(line) || orderedRe.matches(line) -> {
                flush()
                val b = bulletRe.find(line)
                val o = if (b == null) orderedRe.find(line) else null
                val indent = (b ?: o)!!.groupValues[1].length
                var text = (b ?: o)!!.groupValues[3]
                var task: Boolean? = null
                taskRe.find(text)?.let { task = it.groupValues[1] != " "; text = it.groupValues[2] }
                out += MdBlock.ListItem(ordered = o != null, number = o?.groupValues?.get(2)?.toIntOrNull() ?: 0, text = text,
                    task = task, depth = indent / 2)
            }
            else -> {
                if (para.isNotEmpty()) para.append('\n')
                para.append(t)
            }
        }
        i++
    }
    flush()
    return out
}

/** One run of inline text with its styles. */
data class MdSpan(val text: String, val bold: Boolean = false, val italic: Boolean = false, val code: Boolean = false,
    val strike: Boolean = false, val link: String? = null)

private val inlineRe = Regex(
    "(`+)(.+?)\\1" + // code
        "|!\\[([^\\]]*)]\\(([^)\\s]+)[^)]*\\)" + // image
        "|\\[([^\\]]+)]\\(([^)\\s]+)[^)]*\\)" + // link
        "|\\*\\*(.+?)\\*\\*|__(.+?)__" + // bold
        "|~~(.+?)~~" + // strike
        "|(?<![\\w*])\\*(?!\\s)(.+?)(?<!\\s)\\*(?![\\w*])|(?<!\\w)_(?!\\s)(.+?)(?<!\\s)_(?!\\w)" + // italic
        "|(https?://[^\\s<>()]+[^\\s<>().,;:!?'\"])" + // bare URL
        "|(?<![\\w/@])@([A-Za-z0-9](?:[A-Za-z0-9-]{0,38})(?:/[A-Za-z0-9_.-]+)?)" + // mention
        "|(?<![\\w&/#])#(\\d+)\\b", // issue reference
)

private fun safeUrl(url: String): String? =
    url.takeIf { it.startsWith("https://", ignoreCase = true) || it.startsWith("http://", ignoreCase = true) || it.startsWith("mailto:", ignoreCase = true) }

/**
 * Parses inline markdown into styled spans. [repo] ("owner/name") turns #123 into a link to that
 * repository's issue.
 */
fun parseInline(text: String, repo: String = "", base: MdSpan = MdSpan("")): List<MdSpan> {
    val out = mutableListOf<MdSpan>()
    fun plain(s: String) {
        val cleaned = s.replace(tagRe, "")
        if (cleaned.isNotEmpty()) out += base.copy(text = cleaned)
    }
    var at = 0
    for (m in inlineRe.findAll(text)) {
        plain(text.substring(at, m.range.first))
        val g = m.groupValues
        when {
            g[1].isNotEmpty() -> out += base.copy(text = g[2].trim(), code = true)
            g[4].isNotEmpty() -> out += base.copy(text = g[3].ifBlank { "image" }, italic = true, link = safeUrl(g[4]))
            g[6].isNotEmpty() -> out += parseInline(g[5], repo, base.copy(link = safeUrl(g[6]) ?: base.link))
            g[7].isNotEmpty() || g[8].isNotEmpty() -> out += parseInline(g[7].ifEmpty { g[8] }, repo, base.copy(bold = true))
            g[9].isNotEmpty() -> out += parseInline(g[9], repo, base.copy(strike = true))
            g[10].isNotEmpty() || g[11].isNotEmpty() -> out += parseInline(g[10].ifEmpty { g[11] }, repo, base.copy(italic = true))
            g[12].isNotEmpty() -> out += base.copy(text = g[12], link = base.link ?: g[12])
            g[13].isNotEmpty() -> out += base.copy(text = "@" + g[13], bold = true,
                link = base.link ?: ("https://github.com/" + if ('/' in g[13]) "orgs/" + g[13].replace("/", "/teams/") else g[13]))
            g[14].isNotEmpty() -> out += base.copy(text = "#" + g[14],
                link = base.link ?: repo.takeIf { it.isNotBlank() }?.let { "https://github.com/$it/issues/${g[14]}" })
        }
        at = m.range.last + 1
    }
    plain(text.substring(at))
    return out
}

private val LinkBlue = Color(0xFF1A73E8)

/** Styled spans as an AnnotatedString whose links report to [onLink] instead of opening. */
fun spansToAnnotated(spans: List<MdSpan>, codeBg: Color, onLink: (String) -> Unit): AnnotatedString = buildAnnotatedString {
    for (s in spans) {
        val style = SpanStyle(
            fontWeight = if (s.bold) FontWeight.SemiBold else null,
            fontStyle = if (s.italic) FontStyle.Italic else null,
            fontFamily = if (s.code) FontFamily.Monospace else null,
            background = if (s.code) codeBg else Color.Unspecified,
            textDecoration = if (s.strike) TextDecoration.LineThrough else null,
        )
        val link = s.link
        if (link != null) {
            withLink(LinkAnnotation.Clickable(link, TextLinkStyles(SpanStyle(color = LinkBlue))) { onLink(link) }) {
                withStyle(style) { append(s.text) }
            }
        } else withStyle(style) { append(s.text) }
    }
}

/** A markdown body as native blocks (github.md "Rendering"). */
@Composable
fun MarkdownView(body: String, repo: String, onLink: (String) -> Unit, modifier: Modifier = Modifier) {
    val blocks = remember(body) { parseMarkdown(body) }
    val codeBg = MaterialTheme.colorScheme.surfaceContainerHighest
    @Composable
    fun inline(text: String, style: androidx.compose.ui.text.TextStyle = MaterialTheme.typography.bodyMedium) {
        val annotated = remember(text, repo, codeBg) { spansToAnnotated(parseInline(text, repo), codeBg, onLink) }
        Text(annotated, style = style)
    }
    Column(modifier, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        for (b in blocks) when (b) {
            is MdBlock.Paragraph -> inline(b.text)
            is MdBlock.Heading -> inline(b.text, when (b.level) {
                1 -> MaterialTheme.typography.titleMedium
                2 -> MaterialTheme.typography.titleSmall
                else -> MaterialTheme.typography.labelLarge
            })
            is MdBlock.Code -> Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(6.dp)).background(codeBg)
                .horizontalScroll(rememberScrollState()).padding(8.dp)) {
                Text(b.text, fontFamily = FontFamily.Monospace, fontSize = 12.sp, lineHeight = 16.sp, softWrap = false)
            }
            is MdBlock.Quote -> Row {
                Box(Modifier.width(3.dp).height(20.dp).background(MaterialTheme.colorScheme.outlineVariant))
                Column(Modifier.padding(start = 8.dp)) {
                    MarkdownView(b.text, repo, onLink)
                }
            }
            is MdBlock.ListItem -> Row(Modifier.padding(start = (12 * b.depth).dp)) {
                val mark = when {
                    b.task == true -> "☑"
                    b.task == false -> "☐"
                    b.ordered -> "${b.number}."
                    else -> "•"
                }
                Text(mark, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.width(22.dp))
                inline(b.text)
            }
            MdBlock.Rule -> Box(Modifier.fillMaxWidth().height(1.dp).background(MaterialTheme.colorScheme.outlineVariant))
        }
    }
}
