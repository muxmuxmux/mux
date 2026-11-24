package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

// One-time codes' source view, Not a code rules and recent detections (views.md "One-time codes").
// The code itself is never logged.

/** One Not a code rule the user may add for a message: "This sender (no-reply@example.com)". */
@Serializable
data class OtpChoice(val kind: String = "", val value: String = "", val label: String = "")

/** A stored Not a code rule. */
@Serializable
data class OtpRule(val id: Long = 0, val kind: String = "", val value: String = "", val label: String = "", val createdTs: Long = 0)

/** A code that was offered, with only a masked code. */
@Serializable
data class OtpDetection(
    val id: Long = 0, val itemId: Long = 0, val conversationId: Long = 0, val network: String = "",
    val sender: String = "", val senderName: String = "", val subject: String = "", val masked: String = "",
    val why: String = "", val score: Int = 0, val ts: Long = 0,
)

/** What the detector found in a message, whatever the score. */
@Serializable
data class OtpFound(
    val code: String = "", val display: String = "", val issuer: String = "", val expiresIn: Int = 0,
    val confidence: String = "", val score: Int = 0, val match: String = "", val keyword: String = "",
    val distance: Int = 0, val reasons: List<String> = emptyList(),
)

/** The source view of a message's code. */
@Serializable
data class OtpExplanation(
    val itemId: Long = 0, val conversationId: Long = 0, val title: String = "", val network: String = "",
    val email: Boolean = false, val sender: String = "", val senderName: String = "", val subject: String = "",
    val text: String = "", val ts: Long = 0, val code: OtpFound? = null, val why: String = "", val threshold: Int = 4,
    val ruled: OtpRule? = null, val choices: List<OtpChoice> = emptyList(),
)

suspend fun Api.otpExplain(itemId: Long): OtpExplanation =
    MostJson.decodeFromJsonElement(client.call("otp.explain", buildJsonObject { put("item_id", itemId) }) ?: JsonObject(emptyMap()))

suspend fun Api.otpRules(): List<OtpRule> = rulesOf(client.call("otp.rules"))

/** Adds a rule for a message: the core takes the value from the item. */
suspend fun Api.otpRuleAdd(kind: String, itemId: Long): List<OtpRule> =
    rulesOf(client.call("otp.rule_add", buildJsonObject { put("kind", kind); put("item_id", itemId) }))

suspend fun Api.otpRuleDelete(id: Long): List<OtpRule> = rulesOf(client.call("otp.rule_delete", buildJsonObject { put("id", id) }))

suspend fun Api.otpRecent(): List<OtpDetection> {
    val o = client.call("otp.recent") as? JsonObject ?: return emptyList()
    return o["detections"]?.let { runCatching { MostJson.decodeFromJsonElement<List<OtpDetection>>(it) }.getOrNull() }.orEmpty()
}

private fun rulesOf(e: kotlinx.serialization.json.JsonElement?): List<OtpRule> {
    val o = e as? JsonObject ?: return emptyList()
    return o["rules"]?.let { runCatching { MostJson.decodeFromJsonElement<List<OtpRule>>(it) }.getOrNull() }.orEmpty()
}

/** A rule as the settings list shows it: "Sender no-reply@example.com", "Subject “updated invitation”". */
fun otpRuleText(r: OtpRule): String = when (r.kind) {
    "sender" -> "Sender ${r.value}"
    "domain" -> "Domain ${r.value}"
    "subject" -> "Subject “${r.value}”"
    "chat" -> "Chat ${r.label.ifBlank { r.value }}"
    else -> r.value
}

/** What a Not a code choice confirms once stored: "No more codes from no-reply@example.com". */
fun otpRuledOutText(c: OtpChoice): String = when (c.kind) {
    "sender" -> "No more codes from ${c.value}"
    "domain" -> "No more codes from ${c.value}"
    "subject" -> "No more codes from emails starting “${c.value}”"
    "chat" -> "No more codes from this chat"
    else -> "Ruled out"
}

/**
 * Where the code stands in [text]: every place the message writes it ([match], "123-456"), or else
 * its value ("123456"). Character ranges, end exclusive.
 */
fun codeHighlights(text: String, match: String, value: String): List<IntRange> {
    for (needle in listOf(match, value).filter { it.isNotBlank() }.distinct()) {
        val out = mutableListOf<IntRange>()
        var from = 0
        while (true) {
            val i = text.indexOf(needle, from)
            if (i < 0) break
            val beforeOk = i == 0 || !text[i - 1].isLetterOrDigit()
            val afterOk = i + needle.length >= text.length || !text[i + needle.length].isLetterOrDigit()
            if (beforeOk && afterOk) out += i until i + needle.length
            from = i + needle.length
        }
        if (out.isNotEmpty()) return out
    }
    return emptyList()
}

private fun highlighted(text: String, ranges: List<IntRange>, style: SpanStyle): AnnotatedString = buildAnnotatedString {
    append(text)
    for (r in ranges) addStyle(style, r.first, r.last + 1)
}

/** The platform withdraws a code's notification; set by the app. */
object OneTimeCodeNotices {
    var withdraw: ((itemId: Long) -> Unit)? = null
}

/** Stores a Not a code rule and puts the code away everywhere it is shown. */
suspend fun ruleOutCode(api: Api, itemId: Long, choice: OtpChoice): Boolean = try {
    api.otpRuleAdd(choice.kind, itemId)
    OneTimeCodeState.handled(itemId)
    OneTimeCodeNotices.withdraw?.invoke(itemId)
    true
} catch (e: Exception) {
    e.rethrowCancellation()
    false
}

/** The **Not a code** button with its rule choices. */
@Composable
fun NotACodeButton(api: Api, itemId: Long, choices: List<OtpChoice>, startOpen: Boolean = false, onDone: (String) -> Unit) {
    var open by remember(itemId) { mutableStateOf(startOpen) }
    val scope = rememberCoroutineScope()
    Box {
        TextButton(onClick = { open = true }, enabled = choices.isNotEmpty()) { Text("Not a code") }
        DropdownMenu(expanded = open && choices.isNotEmpty(), onDismissRequest = { open = false }) {
            Text("Never show codes from…", style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 6.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
            for (c in choices) {
                DropdownMenuItem(text = { Text(c.label) }, onClick = {
                    open = false
                    scope.launch { onDone(if (ruleOutCode(api, itemId, c)) otpRuledOutText(c) else "Could not save the rule") }
                })
            }
        }
    }
}

/**
 * The code's source view (views.md "One-time codes", Why?): why it was found, the message with the
 * code highlighted (an email's subject and text full screen, or the chat message), Copy, View
 * message and Not a code.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun CodeSourceScreen(api: Api, itemId: Long, notACode: Boolean, onBack: () -> Unit, onOpenChat: (Long, String) -> Unit) {
    var ex by remember(itemId) { mutableStateOf<OtpExplanation?>(null) }
    var error by remember(itemId) { mutableStateOf<String?>(null) }
    var note by remember(itemId) { mutableStateOf<String?>(null) }
    LaunchedEffect(itemId) {
        try { ex = api.otpExplain(itemId) } catch (e: Exception) { e.rethrowCancellation(); error = e.message ?: "Could not open the message" }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Why this code?") }, navigationIcon = { BackIconButton(onBack) })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            val e = ex ?: return@Column
            val code = e.code
            Surface(shape = MaterialTheme.shapes.medium, color = MaterialTheme.colorScheme.secondaryContainer) {
                Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    if (code != null) {
                        Text(code.display.ifBlank { code.code }, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.Bold,
                            fontSize = 26.sp, letterSpacing = 2.sp)
                        Text(e.why, style = MaterialTheme.typography.bodyMedium)
                        if (code.reasons.isNotEmpty()) {
                            Text("Also: " + code.reasons.joinToString(", "), style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSecondaryContainer)
                        }
                        Text(if (code.score >= e.threshold) "Offered at score ${e.threshold} or more" else "Below the threshold of ${e.threshold}: not offered",
                            style = MaterialTheme.typography.bodySmall)
                    } else {
                        Text("No code is found in this message now.", style = MaterialTheme.typography.bodyMedium)
                    }
                    e.ruled?.let { Text("Ruled out: ${otpRuleText(it)}", style = MaterialTheme.typography.bodySmall, fontWeight = FontWeight.Medium) }
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                val expiresAt = e.ts + (if ((code?.expiresIn ?: 0) > 0) code!!.expiresIn * 1000L else 10 * 60_000L)
                if (code != null && nowMillis() < expiresAt) {
                    TextButton(onClick = {
                        OneTimeCodeClipboard.copy?.invoke(code.code, code.issuer.ifBlank { "One-time code" })
                        OneTimeCodeState.handled(itemId)
                        OneTimeCodeNotices.withdraw?.invoke(itemId)
                    }) { Text("Copy") }
                }
                TextButton(onClick = { onOpenChat(e.conversationId, e.title) }) { Text("View message") }
                if (e.ruled == null) NotACodeButton(api, itemId, e.choices, startOpen = notACode) { note = it }
            }
            note?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.primary) }
            HorizontalDivider()
            val from = listOf(e.senderName, e.sender.takeIf { it != e.senderName }).filter { !it.isNullOrBlank() }.joinToString(" · ")
            Text(listOf(from, networkLabel(e.network), friendlyTime(e.ts)).filter { it.isNotBlank() }.joinToString(" · "),
                style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            val hl = SpanStyle(background = MaterialTheme.colorScheme.tertiaryContainer, color = MaterialTheme.colorScheme.onTertiaryContainer,
                fontWeight = FontWeight.Bold)
            SelectionContainer {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (e.email && e.subject.isNotBlank()) {
                        Text(highlighted(e.subject, codeHighlights(e.subject, code?.match.orEmpty(), code?.code.orEmpty()), hl),
                            style = MaterialTheme.typography.titleMedium)
                    }
                    Text(highlighted(e.text, codeHighlights(e.text, code?.match.orEmpty(), code?.code.orEmpty()), hl),
                        style = MaterialTheme.typography.bodyMedium)
                }
            }
        }
    }
}

/**
 * Settings → One-time codes (views.md "One-time codes"): the two switches, the Not a code rules with
 * delete, and the recent detections, each opening its source view.
 */
@Composable
fun OneTimeCodesPage(api: Api, onOpenSource: (Long) -> Unit) {
    IncognitoSync(api)
    val scope = rememberCoroutineScope()
    val p = IncognitoState.privacy
    var rules by remember { mutableStateOf<List<OtpRule>?>(null) }
    var recent by remember { mutableStateOf<List<OtpDetection>?>(null) }
    LaunchedEffect(api) {
        rules = try { api.otpRules() } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        recent = try { api.otpRecent() } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
    }
    fun setCodes(codes: Boolean? = null, autoCopy: Boolean? = null) {
        scope.launch {
            try { IncognitoState.privacy = api.setPrivacy(otpCodes = codes, otpAutoCopy = autoCopy) } catch (e: Exception) { e.rethrowCancellation() }
        }
    }
    Column {
        CodesRow("One-time codes", "Verification codes from texts, emails and chats, with a Copy button") {
            Switch(checked = p.otpCodes, onCheckedChange = { setCodes(codes = it) })
        }
        CodesRow("Copy codes automatically", if (p.otpCodes) "Only while the phone is unlocked; the copy is marked sensitive" else "Turn on One-time codes first") {
            Switch(checked = p.otpAutoCopy && p.otpCodes, enabled = p.otpCodes, onCheckedChange = { setCodes(autoCopy = it) })
        }
        CodesHeader("Never a code from")
        val rs = rules
        when {
            rs == null -> {}
            rs.isEmpty() -> CodesRow("No rules", "Tap Not a code on a code to stop codes from a sender, domain, subject or chat")
            else -> for (r in rs) {
                CodesRow(otpRuleText(r), "") {
                    CloseIconButton({ scope.launch { rules = try { api.otpRuleDelete(r.id) } catch (e: Exception) { e.rethrowCancellation(); rules } } },
                        description = "Delete rule")
                }
            }
        }
        CodesHeader("Recent detections")
        val ds = recent
        when {
            ds == null -> {}
            ds.isEmpty() -> CodesRow("None yet", "The last 20 codes offered show here, masked")
            else -> for (d in ds) {
                val who = d.senderName.ifBlank { d.sender }.ifBlank { networkLabel(d.network) }
                CodesRow("${d.masked} · $who · ${friendlyTime(d.ts)}", d.why, onClick = { onOpenSource(d.itemId) })
            }
        }
    }
}

@Composable
private fun CodesHeader(title: String) {
    Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 4.dp))
}

@Composable
private fun CodesRow(title: String, summary: String, onClick: (() -> Unit)? = null, trailing: @Composable (() -> Unit)? = null) {
    Row(Modifier.fillMaxWidth().let { if (onClick != null) it.clickable(onClick = onClick) else it }.padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(title)
            if (summary.isNotBlank()) Text(summary, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        trailing?.invoke()
    }
}
