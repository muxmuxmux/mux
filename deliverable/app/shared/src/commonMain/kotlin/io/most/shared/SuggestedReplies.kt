package io.most.shared

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Card
import androidx.compose.material3.FilterChip
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

// Suggested replies (suggested-replies.md): the settings, the chip row above the composer, the
// Settings page and what a notification's Reply action offers. Nothing here sends by itself: a
// chip's long-press and a notification choice's tap are the user's own send.

@Serializable
data class ReplySettings(
    val system: Boolean = true,
    // On by default (suggested-replies.md).
    val learned: Boolean = true,
    val chats: Boolean = true,
    val notifications: Boolean = true,
    val candidates: Int = 20,
    val halfLifeDays: Int = 60,
    /** The threshold in percent: a suggestion shows only when at least this sure. */
    val minConfidence: Int = 10,
    val builtTs: Long = 0,
    /** The optional language model (suggested-replies.md "Language model"), off by default. */
    val languageModel: Boolean = false,
)

@Serializable
data class ReplyVariant(val text: String = "", val uses: Int = 0)

@Serializable
data class ReplyGroup(
    val id: Long = 0,
    val text: String = "",
    val intent: String = "",
    val lang: String = "",
    val uses: Int = 0,
    val lastTs: Long = 0,
    val score: Double = 0.0,
    val pinned: Boolean = false,
    val deleted: Boolean = false,
    val state: String = "",
    val variants: List<ReplyVariant> = emptyList(),
)

@Serializable
data class ReplyStatus(
    val settings: ReplySettings = ReplySettings(),
    val running: Boolean = false,
    val scanned: Int = 0,
    val total: Int = 0,
    val builtTs: Long = 0,
    val groups: Int = 0,
    val candidates: Int = 0,
    val pinned: Int = 0,
    val deleted: Int = 0,
    /** How many of the user's messages the bank counted, and by network, largest first. */
    val learnedFrom: Int = 0,
    val learnedByNetwork: List<ReplyNetworkUses> = emptyList(),
    /** The incoming messages learned suggestions showed for in the last 7 days. */
    val shownWeek: Int = 0,
    val languageModel: LanguageModelStatus = LanguageModelStatus(),
)

/** The language model's state: off, waiting_wifi, downloading, preparing, ready or failed. */
@Serializable
data class LanguageModelStatus(
    val state: String = "off",
    val done: Long = 0,
    val total: Long = 0,
    val size: Long = 0,
    val error: String = "",
)

/** The Language model row's state line, or null while it is off. */
fun languageModelLine(m: LanguageModelStatus): String? = when (m.state) {
    "waiting_wifi" -> "Waiting for Wi-Fi"
    "downloading" -> if (m.total > 0) "Downloading… ${(m.done * 100 / m.total).toInt()}%" else "Downloading…"
    "preparing" -> "Preparing…"
    "ready" -> if (m.size > 0) "Ready · ${(m.size + 500_000) / 1_000_000} MB" else "Ready"
    "failed" -> "Download failed: " + m.error.ifBlank { "unknown error" }
    else -> null
}

@Serializable
data class ReplyNetworkUses(val network: String = "", val uses: Int = 0)

/**
 * What the Settings page shows to prove the model works (suggested-replies.md "Settings"): what it
 * learned from, how often it showed this week, and the threshold.
 */
fun replyDiagnosticLines(s: ReplyStatus): List<String> = buildList {
    val nets = s.learnedByNetwork.filter { it.uses > 0 }.joinToString(", ") { "${networkLabel(it.network)} ${it.uses}" }
    val replies = if (s.learnedFrom == 1) "1 of your replies" else "${s.learnedFrom} of your replies"
    add(if (nets.isEmpty()) "Learned from $replies" else "Learned from $replies across: $nets")
    add(if (s.shownWeek == 1) "Shown 1 time this week" else "Shown ${s.shownWeek} times this week")
    add("Showing suggestions at least ${s.settings.minConfidence}% sure")
}

@Serializable
data class ReplySuggestion(
    val text: String = "",
    val groupId: Long = 0,
    val intent: String = "",
    val why: List<String> = emptyList(),
    /** The estimated chance, 0 to 1, that the user would answer with it. */
    val confidence: Double = 0.0,
    /** Under the threshold: listed only by Try a message. */
    val hidden: Boolean = false,
    /** The message supports it (not shown on frequency alone), whatever the threshold. */
    val supported: Boolean = true,
)

@Serializable
data class ReplySuggestions(val suggestions: List<ReplySuggestion> = emptyList(), val lang: String = "")

suspend fun Api.replySettings(): ReplySettings = client.request("replies.settings")

suspend fun Api.setReplySettings(
    system: Boolean? = null, learned: Boolean? = null, chats: Boolean? = null, notifications: Boolean? = null,
    candidates: Int? = null, halfLifeDays: Int? = null, minConfidence: Int? = null, languageModel: Boolean? = null,
): ReplySettings = client.request("replies.set", buildJsonObject {
    system?.let { put("system", it) }
    learned?.let { put("learned", it) }
    chats?.let { put("chats", it) }
    notifications?.let { put("notifications", it) }
    candidates?.let { put("candidates", it) }
    halfLifeDays?.let { put("half_life_days", it) }
    minConfidence?.let { put("min_confidence", it) }
    languageModel?.let { put("language_model", it) }
})

suspend fun Api.replyStatus(): ReplyStatus = client.request("replies.status")

suspend fun Api.replyGroups(all: Boolean): List<ReplyGroup> = client.request("replies.list", buildJsonObject { put("all", all) })

suspend fun Api.suggestReplies(conversationId: Long): ReplySuggestions =
    client.request("replies.suggest", buildJsonObject { put("conversation_id", conversationId) })

private suspend fun Api.suggestPersonReplies(personId: Long, profileId: String): ReplySuggestions =
    client.request("replies.suggest", buildJsonObject {
        put("person_id", personId)
        put("profile_id", profileId)
    })

suspend fun Api.tryReplies(text: String): ReplySuggestions = client.request("replies.suggest", buildJsonObject { put("text", text) })

private suspend fun Api.replyEdit(method: String, groupId: Long = 0, text: String? = null) {
    client.call(method, buildJsonObject {
        if (groupId != 0L) put("group_id", groupId)
        text?.let { put("text", it) }
    })
}

suspend fun Api.pinReply(text: String) = replyEdit("replies.pin", text = text)
suspend fun Api.pinReplyGroup(groupId: Long) = replyEdit("replies.pin", groupId)
suspend fun Api.unpinReply(groupId: Long) = replyEdit("replies.unpin", groupId)
suspend fun Api.editPinnedReply(groupId: Long, text: String) = replyEdit("replies.edit_pin", groupId, text)
suspend fun Api.deleteReply(groupId: Long) = replyEdit("replies.delete", groupId)
suspend fun Api.restoreReply(groupId: Long) = replyEdit("replies.restore", groupId)
suspend fun Api.rebuildReplies() { client.call("replies.rebuild") }
suspend fun Api.clearReplies() { client.call("replies.clear") }

/** Kinds of conversation that never get reply chips: email, GitHub, calendar, Quick Share. */
private fun noChips(conv: Conversation?): Boolean =
    conv == null || conv.kind == "email_thread" || conv.kind == "event" || conv.network == "github" || conv.network == ArrivalsNetwork

/**
 * Whether the chip row shows above the composer (views.md "Composer"): learned suggestions on for
 * chats, the last message someone else's, and the composer idle (no text, no reply or edit).
 */
fun replyChipsShown(settings: ReplySettings?, conv: Conversation?, items: List<Item>, draft: String, replying: Boolean, editing: Boolean): Boolean {
    if (settings == null || !settings.learned || !settings.chats || noChips(conv)) return false
    if (draft.isNotBlank() || replying || editing) return false
    val last = items.lastOrNull { it.kind == "message" } ?: return false
    return !last.fromMe
}

/**
 * The conversation the chip row is for in a view with a Send dropdown (a merged group): the existing chat the dropdown targets, when the chips show for it. Only that chat's
 * messages count, so its last message decides, and the core ranks with its language and contact.
 * Null for a new chat, an email address, or when the chips don't show.
 */
fun replyChipsTarget(settings: ReplySettings?, target: ReplyTarget?, items: List<Item>, draft: String, replying: Boolean, editing: Boolean): Long? {
    val ch = (target as? ReplyTarget.Existing)?.channel ?: return null
    val conv = Conversation(id = ch.id, accountId = ch.accountId, network = ch.network, kind = ch.kind, title = ch.title)
    val own = items.filter { it.conversationId == ch.id }
    return ch.id.takeIf { replyChipsShown(settings, conv, own, draft, replying, editing) }
}

/**
 * The chip row for merged group views: ranked for the chat [target] names, asked for
 * when it changes or a new message arrives there. [onSend] sends to that chat.
 */
@Composable
fun TargetReplyChips(api: Api, target: ReplyTarget?, items: List<Item>, draft: String, replying: Boolean, editing: Boolean,
                     onPick: (String) -> Unit, onSend: (conversationId: Long, text: String) -> Unit) {
    val settings = rememberReplySettings(api)
    val conv = replyChipsTarget(settings, target, items, draft, replying, editing)
    val lastId = items.lastOrNull { it.conversationId == conv }?.id
    val list = rememberReplySuggestions(api, conv ?: 0L, lastId, conv != null)
    if (conv != null) SuggestedReplyChips(list.filter { !it.hidden }, onPick) { onSend(conv, it) }
}

internal fun latestPersonReplyItem(items: List<Item>): Item? =
    items.lastOrNull { it.kind == "message" }?.takeUnless { it.fromMe || it.redacted }

@Composable
internal fun PersonReplyChips(
    api: Api,
    personId: Long,
    profileId: String,
    items: List<Item>,
    draft: String,
    replying: Boolean,
    editing: Boolean,
    onPick: (String) -> Unit,
) {
    val settings = rememberReplySettings(api)
    val latest = latestPersonReplyItem(items)
    val enabled = settings?.let { it.learned && it.chats } == true && latest != null
    var list by remember(personId, profileId, latest, settings) { mutableStateOf(emptyList<ReplySuggestion>()) }
    LaunchedEffect(api, personId, profileId, latest, settings) {
        if (!enabled) return@LaunchedEffect
        suspend fun load() {
            list = try { api.suggestPersonReplies(personId, profileId).suggestions.filter { !it.hidden } }
            catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        }
        load()
        api.client.events.filter { it.type() in setOf("replies.changed", "people.changed", "profiles.changed") }.collect { load() }
    }
    if (enabled && draft.isBlank() && !replying && !editing) SuggestedReplyChips(list, onPick)
}

/** A state as the Settings page names it. */
fun replyStateLabel(state: String): String = when (state) {
    "candidate" -> "Suggested"
    "faded" -> "Faded"
    "single" -> "1 use"
    "pinned" -> "Pinned"
    "deleted" -> "Deleted"
    else -> state
}

/** A group's detail line: "12 uses · last used 3 days ago · score 4.2 · English · also: ok, k". */
fun replyGroupDetail(g: ReplyGroup, now: Long = nowMillis()): String = buildList {
    add(if (g.uses == 1) "1 use" else "${g.uses} uses")
    if (g.lastTs > 0) add("last used " + friendlyTime(g.lastTs, now).replaceFirstChar { it.lowercase() })
    if (g.uses > 0) add("score " + (kotlin.math.round(g.score * 10) / 10).toString())
    add(if (g.lang.isBlank()) "any language" else languageName(g.lang))
    val others = g.variants.map { it.text }.filter { it != g.text }
    if (others.isNotEmpty()) add("also: " + others.take(5).joinToString(", ") + if (others.size > 5) "…" else "")
}.joinToString(" · ")

/** The Rebuild row's line. */
fun replyProgressLabel(s: ReplyStatus): String = when {
    s.running && s.total > 0 -> "Reading your messages… ${s.scanned} of ${s.total}"
    s.running -> "Reading your messages…"
    s.builtTs > 0 -> "${s.groups} phrases tracked, ${s.candidates} suggested. Built ${friendlyTime(s.builtTs).replaceFirstChar { it.lowercase() }}"
    else -> "Reads your short sent messages of the last 2 years"
}

/** What a message notification's Reply action offers (apps.md "Android notifications"). */
data class NotificationReplySpec(val choices: List<String>, val allowGenerated: Boolean, val label: String)

/** The Reply action's choices, system flag and label, from the item.added event's reply fields. */
fun notificationReplySpec(evt: JsonObject): NotificationReplySpec {
    val choices = (evt["replies"] as? JsonArray).orEmpty()
        .mapNotNull { (it as? JsonPrimitive)?.content?.trim()?.takeIf { s -> s.isNotEmpty() } }
        .distinct().take(5)
    // The system's suggestions are on unless the core says they are off.
    val system = (evt["system_replies"] as? JsonPrimitive)?.content != "false"
    val note = (evt["reply_note"] as? JsonPrimitive)?.content.orEmpty()
    return NotificationReplySpec(choices, system, if (note.isBlank()) "Reply" else "Reply · $note")
}

/**
 * The chip row above the composer: tapping a chip puts its text in the field ([onPick]); a
 * long-press sends it at once ([onSend]), the user's explicit action.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun SuggestedReplyChips(suggestions: List<ReplySuggestion>, onPick: (String) -> Unit, onSend: ((String) -> Unit)? = null) {
    if (suggestions.isEmpty()) return
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 4.dp, vertical = 3.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp),
    ) {
        for (s in suggestions) {
            Surface(
                shape = RoundedCornerShape(16.dp),
                border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant),
                color = MaterialTheme.colorScheme.background,
                modifier = Modifier.combinedClickable(
                    onClick = { onPick(s.text) },
                    onLongClick = onSend?.let { send -> { send(s.text) } },
                    onLongClickLabel = onSend?.let { "Send" },
                ),
            ) {
                Text(s.text, style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp))
            }
        }
    }
}

/**
 * The chat's suggestions while [shown]: asked for when the chat opens and when a new message
 * arrives (the last item changes), never in a loop.
 */
@Composable
fun rememberReplySuggestions(api: Api, conversationId: Long, lastItemId: Long?, shown: Boolean): List<ReplySuggestion> {
    var list by remember(conversationId) { mutableStateOf<List<ReplySuggestion>>(emptyList()) }
    LaunchedEffect(conversationId, lastItemId, shown) {
        list = if (!shown) emptyList() else try { api.suggestReplies(conversationId).suggestions.filter { !it.hidden } } catch (e: Exception) {
            e.rethrowCancellation(); emptyList()
        }
    }
    return list
}

/** The chat's reply settings, re-read when they change. */
@Composable
fun rememberReplySettings(api: Api): ReplySettings? {
    var s by remember { mutableStateOf<ReplySettings?>(null) }
    LaunchedEffect(api) {
        s = try { api.replySettings() } catch (e: Exception) { e.rethrowCancellation(); null }
        api.client.events.filter { it.type() == "replies.changed" || it.type() == "replies.settings" }.collect {
            s = try { api.replySettings() } catch (e: Exception) { e.rethrowCancellation(); s }
        }
    }
    return s
}

/** The confidence threshold's range, in percent: Fewer is the strict end, More the loose one. */
const val ReplyConfidenceFewer = 80
const val ReplyConfidenceMore = 5

/** A confidence as the page shows it: "42%". */
fun confidenceLabel(c: Double): String = "${kotlin.math.round(c * 100).toInt()}%"

/** The slider's position (0 = Fewer, 1 = More) of a threshold, and back (in steps of 5 %). */
fun confidenceSliderPosition(minConfidence: Int): Float =
    (ReplyConfidenceFewer - minConfidence).toFloat() / (ReplyConfidenceFewer - ReplyConfidenceMore)

fun confidenceAtSlider(position: Float): Int {
    val raw = ReplyConfidenceFewer - position.coerceIn(0f, 1f) * (ReplyConfidenceFewer - ReplyConfidenceMore)
    return ((kotlin.math.round(raw / 5f) * 5).toInt()).coerceIn(ReplyConfidenceMore, ReplyConfidenceFewer)
}

/** The threshold's line: "Only when at least 40% sure". */
fun thresholdLabel(minConfidence: Int): String = "Only when at least $minConfidence% sure"

/** A Try a message row: "Yes · 62%", or "No · 12% · hidden" under the threshold. */
fun trialLine(x: ReplySuggestion): String = x.text + " · " + confidenceLabel(x.confidence) + if (x.hidden) " · hidden" else ""

/** The most chips at once, in chats and notifications; the confidence threshold keeps it lower. */
const val MaxReplyChips = 5

/** One of the live examples: a recent chat whose latest message is someone else's (replies.examples). */
@Serializable
data class ReplyExample(
    val conversationId: Long = 0,
    val network: String = "",
    val title: String = "",
    val text: String = "",
    /** Every candidate considered, best first, with no threshold applied. */
    val candidates: List<ReplySuggestion> = emptyList(),
)

suspend fun Api.replyExamples(limit: Int = 10): List<ReplyExample> =
    client.request("replies.examples", buildJsonObject { put("limit", limit) })

/**
 * The candidates of an example at a threshold (percent), each with whether it would show: the
 * message supports it, it clears the threshold, and at most [MaxReplyChips] show.
 */
fun exampleChips(candidates: List<ReplySuggestion>, thresholdPct: Int): List<Pair<ReplySuggestion, Boolean>> {
    var shown = 0
    return candidates.map { c ->
        val show = c.supported && c.confidence * 100 >= thresholdPct - 1e-9 && shown < MaxReplyChips
        if (show) shown++
        c to show
    }
}

/**
 * Live examples under the slider (suggested-replies.md "Settings → Suggested replies"): the user's
 * last chats whose latest message is someone else's, across networks, with the chips that would
 * show at [thresholdPct] and the hidden candidates greyed out with their confidence. Read once
 * while the page is open (and when the bank changes), off the main thread; the slider only
 * re-filters them. The user's own data, shown on his device; never logged.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ReplyExamples(api: Api, thresholdPct: Int) {
    var examples by remember { mutableStateOf<List<ReplyExample>?>(null) }
    LaunchedEffect(api) {
        suspend fun load() {
            examples = try { api.replyExamples() } catch (e: Exception) { e.rethrowCancellation(); emptyList() }
        }
        load()
        api.client.events.filter { it.type() == "replies.changed" }.collect { load() }
    }
    val list = examples
    Text("Your recent chats at this setting", style = MaterialTheme.typography.labelLarge)
    when {
        list == null -> Small("Reading your recent chats…")
        list.isEmpty() -> Small("No recent chat ends with a message from someone else.")
    }
    for (ex in list.orEmpty()) {
        Card(Modifier.fillMaxWidth()) {
            Column(Modifier.padding(horizontal = 12.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    NetworkIcon(ex.network, 14)
                    Text(" " + ex.title.ifBlank { networkLabel(ex.network) }, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                Text(ex.text.lineSequence().firstOrNull().orEmpty(), style = MaterialTheme.typography.bodySmall, maxLines = 1,
                    overflow = TextOverflow.Ellipsis)
                val chips = exampleChips(ex.candidates, thresholdPct)
                if (chips.none { it.second }) Small("No chips")
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    for ((c, show) in chips) {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            border = BorderStroke(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = if (show) 1f else 0.4f)),
                            color = MaterialTheme.colorScheme.background,
                        ) {
                            Text(if (show) c.text else "${c.text} · ${confidenceLabel(c.confidence)}",
                                style = MaterialTheme.typography.bodySmall,
                                color = if (show) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f),
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp))
                        }
                    }
                }
            }
        }
    }
}

/** "Only show confident suggestions": a slider from Fewer to More, with its value. [onLive] hears every move. */
@Composable
private fun ConfidenceSlider(minConfidence: Int, onLive: (Int) -> Unit, onChange: (Int) -> Unit) {
    var pos by remember(minConfidence) { mutableStateOf(confidenceSliderPosition(minConfidence)) }
    Column {
        Text("Only show confident suggestions", fontWeight = FontWeight.Medium)
        Small(thresholdLabel(confidenceAtSlider(pos)) + ". At most $MaxReplyChips at once.")
        Row(verticalAlignment = Alignment.CenterVertically) {
            Small("Fewer")
            androidx.compose.material3.Slider(value = pos, onValueChange = { pos = it; onLive(confidenceAtSlider(it)) },
                modifier = Modifier.weight(1f).padding(horizontal = 8.dp),
                onValueChangeFinished = { val v = confidenceAtSlider(pos); if (v != minConfidence) onChange(v) })
            Small("More")
        }
    }
}

/** The half-life choices, in days. */
val ReplyHalfLives = listOf(7, 14, 30, 60, 90, 180, 365)

/** Settings → Suggested replies (suggested-replies.md "Settings → Suggested replies"). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
fun SuggestedRepliesPage(api: Api) {
    val scope = rememberCoroutineScope()
    var status by remember { mutableStateOf<ReplyStatus?>(null) }
    var current by remember { mutableStateOf<List<ReplyGroup>>(emptyList()) }
    var all by remember { mutableStateOf<List<ReplyGroup>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    var showAll by remember { mutableStateOf(false) }
    var confirmClear by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf<ReplyGroup?>(null) }
    var revision by remember { mutableStateOf(0) }

    suspend fun reload() {
        try {
            status = api.replyStatus()
            current = api.replyGroups(all = false)
            all = api.replyGroups(all = true)
            error = null
        } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
    }
    LaunchedEffect(api, revision) { reload() }
    LaunchedEffect(api) {
        api.client.events.filter { it.type() == "replies.changed" || it.type() == "replies.progress" }.collect { evt ->
            if (evt.type() == "replies.progress") {
                val st = status ?: ReplyStatus()
                status = st.copy(running = (evt["running"] as? JsonPrimitive)?.content == "true",
                    scanned = evt.long("scanned")?.toInt() ?: st.scanned, total = evt.long("total")?.toInt() ?: st.total)
            } else reload()
        }
    }
    fun act(block: suspend () -> Unit) {
        scope.launch {
            try { block(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
            reload()
        }
    }
    fun set(system: Boolean? = null, learned: Boolean? = null, chats: Boolean? = null, notifications: Boolean? = null,
            candidates: Int? = null, halfLifeDays: Int? = null, minConfidence: Int? = null, languageModel: Boolean? = null) = act {
        api.setReplySettings(system, learned, chats, notifications, candidates, halfLifeDays, minConfidence, languageModel)
    }

    val st = status
    val s = st?.settings ?: ReplySettings()
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text("Everything here is learned and kept on this device. It never leaves it.",
            style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.primary)
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        if (s.learned && st != null) replyDiagnosticLines(st).forEach { Small(it) }
        SwitchRow("System suggestions in notifications",
            "Your phone's own smart replies and actions on message notifications, where the phone offers them", s.system) { set(system = it) }
        SwitchRow("Learned suggestions", "Short replies learned from what you send, in chats and notifications", s.learned) { set(learned = it) }
        if (s.learned) {
            SwitchRow("Show in chats", "Chips above the composer. Tap to edit, long-press to send.", s.chats) { set(chats = it) }
            SwitchRow("Show in notifications", "As choices on the Reply action. Tapping one sends it.", s.notifications) { set(notifications = it) }
            ChoiceRow("Candidates to consider", listOf(10, 20, 30), s.candidates, { "$it" }) { set(candidates = it) }
            // The slider moves the live examples below it at once; letting go saves it.
            var livePct by remember(s.minConfidence) { mutableStateOf(s.minConfidence) }
            ConfidenceSlider(s.minConfidence, onLive = { livePct = it }) { set(minConfidence = it) }
            ReplyExamples(api, livePct)
            ChoiceRow("Fading half-life", ReplyHalfLives, s.halfLifeDays, { "$it d" }) { set(halfLifeDays = it) }
            Small("A phrase you stop using fades out after a few half-lives; using it again brings it back.")
            SwitchRow("Language model",
                "Compares messages by meaning, in 100+ languages. Downloads 264 MB once on Wi-Fi and keeps 31 MB.",
                s.languageModel) { set(languageModel = it) }
            if (s.languageModel) st?.let { languageModelLine(it.languageModel) }?.let { Small(it) }
        }

        Heading("Rebuild")
        if (st != null) Small(replyProgressLabel(st))
        if (st?.running == true) {
            if (st.total > 0) LinearProgressIndicator(progress = { st.scanned.toFloat() / st.total }, modifier = Modifier.fillMaxWidth())
            else LinearProgressIndicator(Modifier.fillMaxWidth())
        }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(onClick = { act { api.rebuildReplies() } }, enabled = st?.running != true) { Text("Rebuild from my messages") }
            TextButton(onClick = { confirmClear = true }, enabled = st?.running != true) { Text("Clear all learned data") }
        }

        if (s.learned) {
            Heading("Try a message")
            var trial by remember { mutableStateOf("") }
            var trialResult by remember { mutableStateOf<ReplySuggestions?>(null) }
            OutlinedTextField(trial, { trial = it }, Modifier.fillMaxWidth(), placeholder = { Text("A message someone might send you") }, singleLine = true)
            LaunchedEffect(trial, s.minConfidence, s.candidates) {
                if (trial.isBlank()) { trialResult = null; return@LaunchedEffect }
                kotlinx.coroutines.delay(250)
                trialResult = try { api.tryReplies(trial) } catch (e: Exception) { e.rethrowCancellation(); null }
            }
            trialResult?.let { r ->
                if (r.suggestions.isEmpty()) Small("No suggestion fits yet.")
                else if (r.suggestions.none { !it.hidden }) Small("Nothing would show: no reply is confident enough.")
                for (x in r.suggestions) {
                    // Under the threshold: greyed out and marked hidden, so the slider can be tuned.
                    val dim = if (x.hidden) MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.6f) else MaterialTheme.colorScheme.onSurface
                    Column {
                        Text(trialLine(x), fontWeight = if (x.hidden) FontWeight.Normal else FontWeight.Medium, color = dim)
                        if (x.why.isNotEmpty()) Small(x.why.joinToString(" · "))
                    }
                }
                if (r.lang.isNotBlank()) Small("Read as ${languageName(r.lang)}. Nothing is sent.")
            }
        }

        Heading("Current suggestions")
        if (current.none { !it.pinned }) Small(if (s.learned) "None yet: a reply needs at least 2 uses." else "Turn on learned suggestions to build them.")
        for (g in current.filter { !it.pinned }) {
            GroupRow(g) {
                TextButton(onClick = { act { api.pinReplyGroup(g.id) } }) { Text("Pin") }
                TextButton(onClick = { act { api.deleteReply(g.id) } }) { Text("Delete") }
            }
        }

        Heading("Pinned replies")
        Small("Always suggested; they never fade.")
        for (g in all.filter { it.pinned }) {
            GroupRow(g, detail = false) {
                TextButton(onClick = { editing = g }) { Text("Edit") }
                TextButton(onClick = { act { api.unpinReply(g.id) } }) { Text("Remove") }
            }
        }
        var newPin by remember { mutableStateOf("") }
        Row(verticalAlignment = Alignment.CenterVertically) {
            OutlinedTextField(newPin, { newPin = it }, Modifier.weight(1f), placeholder = { Text("Add a reply") }, singleLine = true)
            TextButton(onClick = { val t = newPin.trim(); newPin = ""; act { api.pinReply(t) } }, enabled = newPin.isNotBlank()) { Text("Add") }
        }

        Heading("All tracked phrases")
        TextButton(onClick = { showAll = !showAll }) {
            Text(if (showAll) "Hide" else "Show all ${all.size} phrases, faded and single-use ones too")
        }
        if (showAll) {
            for (g in all) {
                GroupRow(g, state = true) {
                    if (g.deleted) TextButton(onClick = { act { api.restoreReply(g.id) } }) { Text("Restore") }
                    else TextButton(onClick = { act { api.deleteReply(g.id) } }) { Text("Delete") }
                }
            }
        }
    }

    if (confirmClear) {
        AlertDialog(
            onDismissRequest = { confirmClear = false },
            title = { Text("Clear all learned data?") },
            text = { Text("Deletes every tracked phrase, its counts, your deletions and your pinned replies from this device. The switches stay as they are.") },
            confirmButton = { TextButton(onClick = { confirmClear = false; act { api.clearReplies() } }) { Text("Clear") } },
            dismissButton = { TextButton(onClick = { confirmClear = false }) { Text("Cancel") } },
        )
    }
    editing?.let { g ->
        var text by remember(g.id) { mutableStateOf(g.text) }
        AlertDialog(
            onDismissRequest = { editing = null },
            title = { Text("Edit pinned reply") },
            text = { OutlinedTextField(text, { text = it }, singleLine = true) },
            confirmButton = {
                TextButton(onClick = { editing = null; val t = text.trim(); act { api.editPinnedReply(g.id, t) } }, enabled = text.isNotBlank()) { Text("Save") }
            },
            dismissButton = { TextButton(onClick = { editing = null }) { Text("Cancel") } },
        )
    }
}

@Composable
private fun Heading(text: String) {
    HorizontalDivider(Modifier.padding(top = 8.dp))
    Text(text, style = MaterialTheme.typography.titleSmall, modifier = Modifier.padding(top = 4.dp))
}

@Composable
private fun Small(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
}

@Composable
private fun SwitchRow(title: String, summary: String, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Column(Modifier.weight(1f)) {
            Text(title, fontWeight = FontWeight.Medium)
            Small(summary)
        }
        Switch(checked = checked, onCheckedChange = onChange)
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun <T> ChoiceRow(title: String, options: List<T>, selected: T, label: (T) -> String, onPick: (T) -> Unit) {
    Column {
        Text(title, fontWeight = FontWeight.Medium)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            for (o in options) FilterChip(selected = o == selected, onClick = { if (o != selected) onPick(o) }, label = { Text(label(o)) })
        }
    }
}

@Composable
private fun GroupRow(g: ReplyGroup, detail: Boolean = true, state: Boolean = false, actions: @Composable () -> Unit) {
    Card(Modifier.fillMaxWidth()) {
        Row(Modifier.padding(horizontal = 12.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                Text(g.text + if (state) "  ·  ${replyStateLabel(g.state)}" else "", fontWeight = FontWeight.Medium)
                if (detail) Small(replyGroupDetail(g))
            }
            actions()
        }
    }
}
