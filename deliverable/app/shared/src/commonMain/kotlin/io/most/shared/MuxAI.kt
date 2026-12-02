package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put

// The mux assistant in the app (mux-ai.md): its setup, its provider accounts, the cards of its conversation and
// the streaming reply. Core runs every turn; the app only shows and forwards the user's taps.

const val MuxAINetwork = "muxai"

/** The assistant's visible name: its contact, its chat and its network (mux-ai.md "Name"). */
const val MuxAIName = "mux"

/** The network's one account row, which holds the conversation (mux-ai.md "Accounts and providers"). */
const val MuxAIHostAccount = "muxai:assistant"

/** The Store kind of tool, approval, compaction, usage and rule cards. */
const val MuxAICardKind = "muxai_card"

/** One provider account behind the mux assistant contact: credentials, never a contact or account row. */
@Serializable
data class MuxAIProvider(
    val id: String = "",
    /** chatgpt or endpoint. */
    val kind: String = "",
    val label: String = "",
    val baseUrl: String = "",
    val model: String = "",
    val ready: Boolean = false,
    val createdTs: Long = 0,
)

@Serializable
data class MuxAISelection(val providerId: String = "", val model: String = "")

@Serializable
data class MuxAIProviders(
    val providers: List<MuxAIProvider> = emptyList(),
    val selected: MuxAISelection = MuxAISelection(),
) {
    val current: MuxAIProvider? get() = providers.firstOrNull { it.id == selected.providerId }
}

@Serializable
private data class MuxAIOpened(val conversationId: Long = 0)

@Serializable
private data class MuxAINewId(val id: String = "")

suspend fun Api.muxAIOpen(): Long = client.request<MuxAIOpened>("muxai.open").conversationId
suspend fun Api.muxAIProviders(): MuxAIProviders = client.request("muxai.providers")
suspend fun Api.muxAINewChatGpt(): String = client.request<MuxAINewId>("muxai.new_chatgpt").id
suspend fun Api.muxAIAddEndpoint(label: String, baseUrl: String, model: String, key: String): MuxAIProvider =
    client.request("muxai.add_endpoint", buildJsonObject {
        put("label", label); put("base_url", baseUrl); put("model", model); put("key", key)
    })
suspend fun Api.muxAIRemove(id: String) { client.call("muxai.remove", buildJsonObject { put("id", id) }) }
suspend fun Api.muxAISelect(id: String, model: String) {
    client.call("muxai.select", buildJsonObject { put("id", id); put("model", model) })
}
suspend fun Api.muxAIDecide(approvalId: String, approve: Boolean) {
    client.call("muxai.decide", buildJsonObject { put("approval_id", approvalId); put("decision", if (approve) "approve" else "decline") })
}
suspend fun Api.muxAICancel() { client.call("muxai.cancel") }

/** A provider-neutral history item, as Core stores it in the item payload's "muxai". */
@Serializable
data class MuxAIItem(
    val id: String = "",
    /** user, assistant, tool_call, tool_result, compaction or card. */
    val kind: String = "",
    val trust: String = "",
    val text: String = "",
    val callId: String = "",
    val tool: String = "",
    val args: JsonElement? = null,
    val result: JsonElement? = null,
    val isError: Boolean = false,
    val synthetic: Boolean = false,
    val accountId: String = "",
    val provider: String = "",
    val model: String = "",
    val modelWithheld: Boolean = false,
    val coversTo: String = "",
    val sources: List<String> = emptyList(),
    val invalid: Boolean = false,
    val hidden: Boolean = false,
    /** The token use of the model call that wrote this item, when the provider reported it. */
    val usage: MuxAIUsage? = null,
    /** A file, photo or location the user attached (mux-ai.md "Attachments"). */
    val attachment: MuxAIAttachment? = null,
)

/** Token use one model call reported. Cached and reasoning tokens are 0 when not reported. */
@Serializable
data class MuxAIUsage(
    val inputTokens: Long = 0,
    val outputTokens: Long = 0,
    val totalTokens: Long = 0,
    val cachedTokens: Long = 0,
    val reasoningTokens: Long = 0,
)

@Serializable
data class MuxAIAttachment(
    /** image, file or location. */
    val kind: String = "",
    val name: String = "",
    val mime: String = "",
    val size: Long = 0,
)

@Serializable
data class MuxAIProposal(
    val id: String = "",
    val summary: String = "",
    val detail: JsonElement? = null,
    /** The action group (mux-ai.md "Approval settings"), for the card's Always allow choice. */
    val group: String = "",
)

@Serializable
data class MuxAIApproval(
    val id: String = "",
    val tool: String = "",
    val action: String = "",
    val account: String = "",
    val args: JsonElement? = null,
    val proposal: MuxAIProposal? = null,
)

/** A card's result: which card it is, and for approvals the state and the exact approval. */
@Serializable
data class MuxAICardResult(
    /** approval, error, usage, sign_in, not_eligible, rule_run, unrequested or attachment_note. */
    val card: String = "",
    /** pending, approved, declined or expired. */
    val state: String = "",
    val approval: MuxAIApproval? = null,
    val ruleId: String = "",
    val revision: Int = 0,
)

/** The mux assistant history item of a stored item, or null for an item without one. */
fun Item.muxAI(): MuxAIItem? {
    val raw = (payload as? JsonObject)?.get("muxai") as? JsonObject ?: return null
    return runCatching { MostJson.decodeFromJsonElement<MuxAIItem>(raw) }.getOrNull()?.takeIf { it.kind.isNotEmpty() }
}

fun MuxAIItem.cardResult(): MuxAICardResult? =
    (result as? JsonObject)?.let { runCatching { MostJson.decodeFromJsonElement<MuxAICardResult>(it) }.getOrNull() }

/** Who wrote an item: its account label and model (mux-ai.md "Choosing a model"). */
fun muxAIAttribution(it: MuxAIItem, providers: List<MuxAIProvider> = emptyList()): String {
    val label = it.provider.ifBlank { providers.firstOrNull { p -> p.id == it.accountId }?.label.orEmpty() }
    val model = if (it.modelWithheld || it.model.isBlank()) "Model not reported" else it.model
    return listOf(label, model).filter { s -> s.isNotBlank() }.joinToString(" · ")
}

/** A token count with thousands separators: 12,345. */
fun muxAITokens(n: Long): String {
    val digits = kotlin.math.abs(n).toString()
    val grouped = digits.reversed().chunked(3).joinToString(",").reversed()
    return if (n < 0) "-$grouped" else grouped
}

/**
 * The mux assistant lines of a reply's long-press Info (mux-ai.md "Choosing a model"): the account,
 * the model and the token use. Empty for anything but an assistant reply.
 */
fun muxAIInfoLines(it: MuxAIItem, providers: List<MuxAIProvider> = emptyList()): List<String> {
    if (it.kind != "assistant") return emptyList()
    val account = it.provider.ifBlank { providers.firstOrNull { p -> p.id == it.accountId }?.label.orEmpty() }
        .ifBlank { it.accountId }
    val model = if (it.modelWithheld || it.model.isBlank()) "Model not reported" else it.model
    val u = it.usage
    return buildList {
        if (account.isNotBlank()) add("Account: $account")
        add("Model: $model")
        if (u == null || (u.inputTokens == 0L && u.outputTokens == 0L && u.totalTokens == 0L)) {
            add("Usage not reported")
        } else {
            val total = if (u.totalTokens > 0) u.totalTokens else u.inputTokens + u.outputTokens
            add("Tokens: ${muxAITokens(u.inputTokens)} in · ${muxAITokens(u.outputTokens)} out · ${muxAITokens(total)} total")
            if (u.cachedTokens > 0) add("Cached input: ${muxAITokens(u.cachedTokens)} tokens")
            if (u.reasoningTokens > 0) add("Reasoning: ${muxAITokens(u.reasoningTokens)} tokens")
        }
    }
}

/** What a card shows, decided from its stored item alone. */
sealed interface MuxAICardView {
    data class ToolCall(val tool: String, val callId: String, val args: List<Pair<String, String>>) : MuxAICardView
    /** A result shown on its own, when its call is not in view. */
    data class ToolResult(val tool: String, val callId: String, val failed: Boolean, val sources: List<String>) : MuxAICardView
    data object Compaction : MuxAICardView
    data class Approval(val state: String, val approval: MuxAIApproval, val text: String) : MuxAICardView {
        val summary: String get() = approval.proposal?.summary?.ifBlank { null } ?: approval.action.ifBlank { approval.tool }
        val detail: List<Pair<String, String>> get() = inertLines(approval.proposal?.detail ?: approval.args)
    }
    /** error, usage, sign_in or not_eligible. */
    data class Notice(val card: String, val text: String) : MuxAICardView
    data class RuleRun(val text: String, val attribution: String) : MuxAICardView
    /** The note under an attachment the model cannot read. */
    data class AttachmentNote(val text: String) : MuxAICardView
    data class Other(val text: String) : MuxAICardView
}

fun muxAICardView(it: MuxAIItem): MuxAICardView = when (it.kind) {
    "tool_call" -> MuxAICardView.ToolCall(it.tool, it.callId, inertLines(it.args))
    "tool_result" -> MuxAICardView.ToolResult(it.tool, it.callId, it.isError, toolResultSources(it.result))
    "compaction" -> MuxAICardView.Compaction
    else -> {
        val r = it.cardResult()
        when (r?.card) {
            "approval" -> MuxAICardView.Approval(r.state.ifBlank { "pending" }, r.approval ?: MuxAIApproval(), it.text)
            "error", "usage", "sign_in", "not_eligible" -> MuxAICardView.Notice(r.card, it.text)
            "rule_run" -> MuxAICardView.RuleRun(it.text, muxAIAttribution(it))
            "attachment_note" -> MuxAICardView.AttachmentNote(it.text)
            else -> MuxAICardView.Other(it.text)
        }
    }
}

/** A tool card's one collapsed line. */
fun muxAIToolLine(tool: String, failed: Boolean = false): String = if (failed) "$tool did not run" else "Used $tool"

/**
 * A JSON value as label and value lines, for showing as plain text: an object's keys at the top
 * level, everything nested as compact JSON. Nothing in it is ever a link or markup.
 */
fun inertLines(el: JsonElement?): List<Pair<String, String>> = when (el) {
    null, JsonNull -> emptyList()
    is JsonObject -> el.entries.map { (k, v) -> k to inertValue(v) }
    else -> listOf("" to inertValue(el))
}

private fun inertValue(v: JsonElement): String = when (v) {
    is JsonPrimitive -> if (v.isString) v.content else v.toString()
    else -> v.toString()
}

/**
 * Where a tool's result came from: one line per record (kind, network, sender, subject), else the
 * result's status or error. The record body is never shown here.
 */
fun toolResultSources(result: JsonElement?): List<String> {
    val obj = result as? JsonObject ?: return emptyList()
    fun JsonObject.s(key: String) = (this[key] as? JsonPrimitive)?.takeIf { it.isString }?.content.orEmpty()
    val records = obj["records"] as? JsonArray
    if (records != null && records.isNotEmpty()) return records.mapNotNull { r ->
        val rec = r as? JsonObject ?: return@mapNotNull null
        val sender = (rec["sender"] as? JsonObject)?.let { it.s("name").ifBlank { it.s("address") } }.orEmpty()
        listOf(rec.s("kind"), rec.s("network_id").let { if (it.isBlank()) "" else accountNetworkLabel(it) }, sender, rec.s("subject"))
            .filter { it.isNotBlank() }.joinToString(" · ").ifBlank { null }
    }
    (obj["error"] as? JsonObject)?.let { e -> return listOf(e.s("message").ifBlank { e.s("code") }.ifBlank { "Error" }) }
    obj.s("status").takeIf { it.isNotBlank() }?.let { return listOf("Status: $it") }
    return emptyList()
}

fun muxAIApprovalStateLabel(state: String): String = when (state) {
    "approved" -> "Approved"
    "declined" -> "Declined. Nothing was done."
    "expired" -> "Expired. Nothing was done."
    else -> ""
}

/** The reply streaming in and whether a turn runs, from the mux assistant's events (core-api.md "mux assistant"). */
data class MuxAIStream(val text: String = "", val running: Boolean = false) {
    /** The next state after [evt], for the mux assistant conversation [conversationId]. */
    fun after(evt: JsonObject, conversationId: Long): MuxAIStream {
        if (evt.long("conversation_id") != conversationId) return this
        return when (evt.type()) {
            "muxai.delta" -> copy(text = text + ((evt["text"] as? JsonPrimitive)?.content.orEmpty()), running = true)
            "muxai.turn" -> MuxAIStream()
            // The stored reply, or the tool call that follows its text, replaces the streamed text.
            "item.added" -> if ((evt["item"] as? JsonObject)?.get("from_me") == JsonPrimitive(true)) this else copy(text = "")
            else -> this
        }
    }
}

/** The mux assistant conversation's live state: the streamed reply, the running turn and the providers. */
@Stable
class MuxAIChatState {
    var stream by mutableStateOf(MuxAIStream())
    var providers by mutableStateOf<MuxAIProviders?>(null)
    var error by mutableStateOf<String?>(null)
    private val modelLists = mutableMapOf<String, MuxAIProviderModels>()

    /** Provider [id]'s model list, shared by the composer's model button and its model name. */
    fun models(id: String): MuxAIProviderModels = modelLists.getOrPut(id) { MuxAIProviderModels() }

    /** A turn starts when Core accepts the user's message or an approval tap. */
    fun started() { stream = stream.copy(running = true) }
}

@Composable
fun rememberMuxAIChat(api: Api, conversationId: Long): MuxAIChatState {
    val state = remember(conversationId) { MuxAIChatState() }
    LaunchedEffect(api, conversationId) {
        suspend fun load() {
            try { state.providers = api.muxAIProviders() } catch (e: Exception) { e.rethrowCancellation() }
        }
        load()
        api.client.events.collect { evt ->
            state.stream = state.stream.after(evt, conversationId)
            when (evt.type()) {
                "network.changed", "account.changed", "muxai.chatgpt.changed", "core.ready" -> load()
            }
        }
    }
    return state
}

/** The reply as it streams, before Core stores it. Plain text only. */
@Composable
fun MuxAIStreamingBubble(text: String) {
    Row(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
        Text(text, modifier = Modifier.widthIn(max = 520.dp).clip(RoundedCornerShape(16.dp))
            .background(MaterialTheme.colorScheme.surfaceVariant).padding(horizontal = 12.dp, vertical = 8.dp))
    }
}

/** A reply's account, model and usage, in its long-press Info. Nothing for other items. */
@Composable
fun MuxAIInfoLines(item: Item) {
    val mi = item.muxAI() ?: return
    for (line in muxAIInfoLines(mi)) Text(line)
}

/**
 * One mux assistant card in the timeline (mux-ai.md "The conversation"). [items] are the loaded items, so a
 * tool call shows its result's sources and a result whose call is shown draws nothing.
 */
@Composable
fun MuxAICard(api: Api, item: Item, items: List<Item>, chat: MuxAIChatState?, onSettings: () -> Unit) {
    val mi = item.muxAI() ?: return
    when (val v = muxAICardView(mi)) {
        is MuxAICardView.ToolCall -> {
            val result = remember(items, v.callId) {
                items.firstNotNullOfOrNull { other -> other.muxAI()?.takeIf { it.kind == "tool_result" && it.callId == v.callId } }
            }
            ToolCard(muxAIToolLine(v.tool, result?.isError == true), v.args, result?.let { toolResultSources(it.result) })
        }
        is MuxAICardView.ToolResult -> {
            val shown = items.any { other -> other.muxAI()?.let { it.kind == "tool_call" && it.callId == v.callId } == true }
            if (!shown) ToolCard(muxAIToolLine(v.tool, v.failed), emptyList(), v.sources)
        }
        MuxAICardView.Compaction -> CompactionDivider()
        is MuxAICardView.Approval -> ApprovalCard(api, v, chat)
        is MuxAICardView.Notice -> NoticeCard(v, onSettings)
        is MuxAICardView.RuleRun -> CardBox {
            Text("Rule run", style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
            if (v.text.isNotBlank()) Text(v.text)
            if (v.attribution.isNotBlank()) Text(v.attribution, style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        is MuxAICardView.AttachmentNote -> Text(v.text, style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 2.dp),
            textAlign = androidx.compose.ui.text.style.TextAlign.End)
        is MuxAICardView.Other -> if (v.text.isNotBlank()) CardBox { Text(v.text) }
    }
}

@Composable
private fun CardBox(content: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(vertical = 2.dp).widthIn(max = 560.dp)
        .border(1.dp, MaterialTheme.colorScheme.outlineVariant, RoundedCornerShape(12.dp))
        .padding(horizontal = 12.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) { content() }
}

@Composable
private fun InertLines(lines: List<Pair<String, String>>) {
    for ((k, v) in lines) {
        Text(if (k.isBlank()) v else "$k: $v", style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace)
    }
}

@Composable
private fun ToolCard(line: String, args: List<Pair<String, String>>, sources: List<String>?) {
    var open by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
        Text((if (open) "▾ " else "▸ ") + line, style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.clickable(onClickLabel = if (open) "Collapse" else "Show details") { open = !open }
                .padding(horizontal = 8.dp, vertical = 4.dp))
        if (open) Column(Modifier.padding(start = 20.dp, end = 8.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            if (args.isNotEmpty()) {
                Text("Arguments", style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold)
                InertLines(args)
            }
            if (sources != null) {
                Text("Sources", style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold)
                if (sources.isEmpty()) Text("None", style = MaterialTheme.typography.bodySmall)
                for (s in sources) Text(s, style = MaterialTheme.typography.bodySmall)
            }
        }
    }
}

@Composable
private fun CompactionDivider() {
    Row(Modifier.fillMaxWidth().padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
        HorizontalDivider(Modifier.weight(1f))
        Text("Earlier messages summarized for the model", style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 8.dp))
        HorizontalDivider(Modifier.weight(1f))
    }
}

@Composable
private fun ApprovalCard(api: Api, v: MuxAICardView.Approval, chat: MuxAIChatState?) {
    val scope = rememberCoroutineScope()
    var busy by remember(v.approval.id, v.state) { mutableStateOf(false) }
    var error by remember(v.approval.id) { mutableStateOf<String?>(null) }
    CardBox {
        Text(v.summary, fontWeight = FontWeight.SemiBold)
        InertLines(v.detail)
        if (v.state == "pending") {
            fun decide(approve: Boolean, alwaysGroup: String? = null) {
                busy = true
                scope.launch {
                    try {
                        // Always allow sets the group first, then approves this card.
                        if (alwaysGroup != null) api.setApprovalDecision(alwaysGroup, "allow")
                        api.muxAIDecide(v.approval.id, approve); error = null; chat?.started()
                    } catch (e: Exception) {
                        e.rethrowCancellation(); error = e.message
                    }
                    busy = false
                }
            }
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(enabled = !busy, onClick = { decide(true) }) { Text("Allow once") }
                OutlinedButton(enabled = !busy, onClick = { decide(false) }) { Text("Decline") }
            }
            val group = v.approval.proposal?.group.orEmpty()
            alwaysAllowLabel(group)?.let { label ->
                TextButton(enabled = !busy, onClick = { decide(true, alwaysGroup = group) }) { Text(label) }
            }
        } else {
            Text(muxAIApprovalStateLabel(v.state), style = MaterialTheme.typography.labelMedium,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
    }
}

@Composable
private fun NoticeCard(v: MuxAICardView.Notice, onSettings: () -> Unit) {
    CardBox {
        Text(when (v.card) {
            "usage" -> "Usage limit"
            "sign_in" -> "Sign in again"
            "not_eligible" -> "Not available for this account"
            else -> "mux stopped"
        }, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
            color = if (v.card == "usage") MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.error)
        if (v.text.isNotBlank()) Text(v.text)
        if (v.card == "sign_in" || v.card == "not_eligible") TextButton(onClick = onSettings) { Text("mux assistant accounts") }
    }
}

/**
 * Stop while a turn runs, and the chat's last error, above the field. The account and model are
 * chosen from the chat's ⋯ menu (mux-ai.md "Choosing a model").
 */
@Composable
fun MuxAIComposerBar(api: Api, chat: MuxAIChatState) {
    val scope = rememberCoroutineScope()
    if (chat.stream.running) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 10.dp), horizontalArrangement = Arrangement.End) {
            TextButton(onClick = {
                scope.launch {
                    try { api.muxAICancel() } catch (e: Exception) { e.rethrowCancellation(); chat.error = e.message }
                }
            }) { Text("Stop") }
        }
    }
    chat.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
        modifier = Modifier.padding(horizontal = 12.dp)) }
}

/** The ⋯ menu's Account dialog: the configured accounts, selecting one for the next turn. */
@Composable
fun MuxAIAccountDialog(api: Api, chat: MuxAIChatState, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val ps = chat.providers
    AlertDialog(onDismissRequest = onDismiss, title = { Text("Account") }, text = {
        Column {
            if (ps == null || ps.providers.isEmpty()) Text("No mux assistant accounts yet.")
            for (p in ps?.providers.orEmpty()) {
                val selected = p.id == ps?.selected?.providerId
                Row(Modifier.fillMaxWidth().selectable(selected = selected, enabled = p.ready, role = Role.RadioButton, onClick = {
                    scope.launch {
                        try {
                            if (!selected) api.muxAISelect(p.id, "")
                            chat.providers = api.muxAIProviders(); chat.error = null; onDismiss()
                        } catch (e: Exception) {
                            e.rethrowCancellation(); chat.error = e.message
                        }
                    }
                }).padding(vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
                    RadioButton(selected = selected, onClick = null, enabled = p.ready)
                    Spacer(Modifier.width(8.dp))
                    Column {
                        Text(muxAIAccountName(p))
                        Text(muxAIAccountDetail(p), style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
    }, confirmButton = { TextButton(onClick = onDismiss) { Text("Close") } })
}

/** The ⋯ menu's Model dialog: the selected account's model dropdown. */
@Composable
fun MuxAIModelDialog(api: Api, chat: MuxAIChatState, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val p = muxAIMenuAccount(chat.providers)
    AlertDialog(onDismissRequest = onDismiss, title = { Text("Model") }, text = {
        Column {
            if (p == null) {
                Text("Choose an account first.")
            } else {
                Text(muxAIAccountName(p), style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(bottom = 8.dp))
                MuxAIProviderModelPicker(api, p, eager = true, models = chat.models(p.id),
                    onChanged = {
                        scope.launch {
                            try { chat.providers = api.muxAIProviders(); chat.error = null } catch (e: Exception) { e.rethrowCancellation(); chat.error = e.message }
                        }
                    },
                    onError = { chat.error = it })
            }
        }
    }, confirmButton = { TextButton(onClick = onDismiss) { Text("Done") } })
}

/** An account's name in the Account dialog. */
fun muxAIAccountName(p: MuxAIProvider): String = p.label.ifBlank { muxAIKindLabel(p.kind) }

/** The Account dialog's second line: the account's model, its kind, or that it needs signing in. */
fun muxAIAccountDetail(p: MuxAIProvider): String =
    if (!p.ready) "Sign in again" else p.model.ifBlank { muxAIKindLabel(p.kind) }

fun muxAIKindLabel(kind: String): String = when (kind) {
    "chatgpt" -> "ChatGPT"
    "endpoint" -> "OpenAI-compatible endpoint"
    else -> kind
}

/** Shown in place of the composer while no provider account is left. */
@Composable
fun MuxAINoAccount(onAdd: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Button(onClick = onAdd) { Text("Add a mux assistant account") }
    }
}

private enum class MuxAISetupStep { Choose, ChatGpt, Endpoint }

/**
 * Accounts → Add account → mux (mux-ai.md "Accounts and providers"): Sign in with ChatGPT, or an
 * OpenAI-compatible endpoint. [onAdded] gets the mux assistant conversation once a provider is saved.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MuxAISetupSheet(api: Api, onDismiss: () -> Unit, onAdded: (Long) -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 24.dp).verticalScroll(rememberScrollState())) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                NetworkIcon(MuxAINetwork, 24)
                Spacer(Modifier.width(10.dp))
                Text("Add the mux assistant", style = MaterialTheme.typography.titleMedium)
            }
            MuxAISetup(api, onAdded)
        }
    }
}

/** The setup steps, also used from the mux assistant's settings to add another provider. */
@Composable
fun MuxAISetup(api: Api, onAdded: (Long) -> Unit) {
    val scope = rememberCoroutineScope()
    var step by remember { mutableStateOf(MuxAISetupStep.Choose) }
    var chatgptId by remember { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    fun opened() = scope.launch {
        try { onAdded(api.muxAIOpen()) } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
    }
    Text("Every message you send in the mux chat, every file, photo or location you attach there, and the " +
        "data its tools read for that turn go to the provider of the account you pick. Rule turns send the " +
        "matched message and their reads.",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(vertical = 8.dp))
    when (step) {
        MuxAISetupStep.Choose -> {
            SettingsRow("Sign in with ChatGPT", "Use your ChatGPT plan. Sign in in your browser.", onClick = {
                scope.launch {
                    try {
                        chatgptId = api.muxAINewChatGpt(); step = MuxAISetupStep.ChatGpt; error = null
                    } catch (e: Exception) {
                        e.rethrowCancellation(); error = e.message
                    }
                }
            })
            SettingsRow("OpenAI-compatible endpoint", "A base URL and an API key, then pick a model.",
                onClick = { step = MuxAISetupStep.Endpoint })
        }
        MuxAISetupStep.ChatGpt -> chatgptId?.let { id ->
            ChatGPTSignIn(api, id, onDone = { ok -> if (ok) opened() })
            TextButton(onClick = { step = MuxAISetupStep.Choose }) { Text("Back") }
        }
        MuxAISetupStep.Endpoint -> EndpointForm(api, onBack = { step = MuxAISetupStep.Choose }, onAdded = { opened() })
    }
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
}

/**
 * The endpoint form (mux-ai.md "Choosing a model"): once the base URL and key settle, the
 * provider's models fill the dropdown. The base URL that answered is the one saved.
 */
@Composable
private fun EndpointForm(api: Api, onBack: () -> Unit, onAdded: () -> Unit) {
    val scope = rememberCoroutineScope()
    var label by remember { mutableStateOf("") }
    var baseUrl by remember { mutableStateOf("") }
    var model by remember { mutableStateOf("") }
    var customModel by remember { mutableStateOf(false) }
    var key by remember { mutableStateOf("") }
    var models by remember { mutableStateOf<MuxAIModelsState>(MuxAIModelsState.Idle) }
    var listedBase by remember { mutableStateOf("") }
    var tries by remember { mutableIntStateOf(0) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(baseUrl, key, tries) {
        listedBase = ""
        if (!muxAIDiscoverable(baseUrl)) {
            models = models.after(MuxAIModelsEvent.Cleared)
            return@LaunchedEffect
        }
        delay(MuxAIDiscoverDebounceMs)
        models = models.after(MuxAIModelsEvent.Started)
        try {
            val list = api.muxAIDiscoverModels(baseUrl.trim(), key.trim())
            listedBase = list.baseUrl
            models = models.after(MuxAIModelsEvent.Listed(list.models))
            model = muxAIPickAfterList(models.listed, model, customModel)
        } catch (e: Exception) {
            e.rethrowCancellation()
            models = models.after(MuxAIModelsEvent.Failed(e.message))
        }
    }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        OutlinedTextField(label, { label = it }, label = { Text("Label") }, singleLine = true,
            supportingText = { Text("Optional. Shown under each reply.") }, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(baseUrl, { baseUrl = it.trim() }, label = { Text("Base URL") }, singleLine = true,
            placeholder = { Text("https://example.com/v1") },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri), modifier = Modifier.fillMaxWidth())
        OutlinedTextField(key, { key = it }, label = { Text("API key") }, supportingText = { Text("Leave empty for a local server such as Ollama or LM Studio") }, singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password), modifier = Modifier.fillMaxWidth())
        MuxAIModelDropdown(models, model, modifier = Modifier.fillMaxWidth(),
            idleHint = "Enter the base URL to list its models.",
            onSelect = { m -> customModel = models.listed.none { it.id == m }; model = m },
            onRetry = { tries++ })
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 4.dp)) {
            Button(enabled = !busy && baseUrl.isNotBlank() && model.isNotBlank(), onClick = {
                busy = true
                scope.launch {
                    try {
                        api.muxAIAddEndpoint(label.trim(), listedBase.ifBlank { baseUrl.trim() }, model.trim(), key.trim())
                        key = ""; error = null
                        onAdded()
                    } catch (e: Exception) {
                        e.rethrowCancellation(); error = e.message
                    }
                    busy = false
                }
            }) { Text(if (busy) "Adding…" else "Add") }
            TextButton(onClick = onBack) { Text("Back") }
        }
    }
}

/**
 * The mux assistant's settings on its account (mux-ai.md "Accounts and providers"): the provider accounts
 * with their health, the default, Remove, adding another, and the rules.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MuxAISettingsSection(api: Api, onRules: () -> Unit) {
    val scope = rememberCoroutineScope()
    var ps by remember { mutableStateOf<MuxAIProviders?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var adding by remember { mutableStateOf(false) }
    var signingIn by remember { mutableStateOf<String?>(null) }
    var removing by remember { mutableStateOf<MuxAIProvider?>(null) }
    LaunchedEffect(api) {
        suspend fun load() {
            try { ps = api.muxAIProviders(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
        }
        load()
        api.client.events.collect { evt ->
            if (evt.type() in setOf("network.changed", "account.changed", "muxai.chatgpt.changed")) load()
        }
    }
    fun act(block: suspend () -> Unit) = scope.launch {
        try { block(); ps = api.muxAIProviders(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
    }
    Column(Modifier.fillMaxWidth()) {
        val list = ps?.providers.orEmpty()
        if (ps != null && list.isEmpty()) Text("No mux assistant accounts yet.", modifier = Modifier.padding(16.dp))
        for (p in list) {
            val selected = p.id == ps?.selected?.providerId
            Row(Modifier.fillMaxWidth().selectable(selected = selected, enabled = p.ready, role = Role.RadioButton,
                onClick = { act { api.muxAISelect(p.id, "") } }).padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically) {
                RadioButton(selected = selected, onClick = null, enabled = p.ready)
                NetworkIcon(MuxAINetwork, 20)
                Spacer(Modifier.width(8.dp))
                Column(Modifier.weight(1f)) {
                    Text(p.label.ifBlank { muxAIKindLabel(p.kind) })
                    Text(listOf(muxAIKindLabel(p.kind), p.model, if (p.ready) "Ready" else "Sign in again")
                        .filter { it.isNotBlank() }.joinToString(" · "), style = MaterialTheme.typography.bodySmall,
                        color = if (p.ready) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error)
                }
                if (p.kind == "chatgpt" && !p.ready) TextButton(onClick = { signingIn = p.id }) { Text("Sign in again") }
                TextButton(onClick = { removing = p }) { Text("Remove") }
            }
            if (p.ready) MuxAIProviderModelPicker(api, p, onChanged = { act { } }, onError = { error = it },
                modifier = Modifier.fillMaxWidth().padding(start = 56.dp, end = 16.dp, bottom = 8.dp))
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.padding(horizontal = 16.dp)) }
        SettingsRow("Add another account", "Sign in with ChatGPT or an OpenAI-compatible endpoint", onClick = { adding = true })
        SettingsRow("Rules", "Rules and their run log, kept only on this device", onClick = onRules)
        AssistantApprovalSettings(api)
    }
    if (adding) MuxAISetupSheet(api, onDismiss = { adding = false }, onAdded = { adding = false; act { } })
    signingIn?.let { id ->
        ModalBottomSheet(onDismissRequest = { signingIn = null }) {
            Column(Modifier.padding(horizontal = 16.dp).padding(bottom = 24.dp)) {
                ChatGPTSignIn(api, id, onDone = { signingIn = null; act { } })
            }
        }
    }
    removing?.let { p ->
        AlertDialog(onDismissRequest = { removing = null },
            title = { Text("Remove ${p.label.ifBlank { "this account" }}?") },
            text = {
                Text("Its credentials are deleted from this device" +
                    (if (p.kind == "chatgpt") " and its sign-in is revoked at OpenAI" else "") +
                    ". The mux chat stays until you delete it.")
            },
            confirmButton = { TextButton(onClick = { removing = null; act { api.muxAIRemove(p.id) } }) { Text("Remove") } },
            dismissButton = { TextButton(onClick = { removing = null }) { Text("Cancel") } })
    }
}
