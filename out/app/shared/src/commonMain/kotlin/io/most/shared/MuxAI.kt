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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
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
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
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
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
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
    /** chatgpt, endpoint or granite. */
    val kind: String = "",
    val label: String = "",
    val baseUrl: String = "",
    val model: String = "",
    val ready: Boolean = false,
    val createdTs: Long = 0,
    val localState: String = "",
    val localError: String = "",
    val downloadSize: Long = 0,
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
private suspend fun Api.muxAIGraniteDownload() { client.call("muxai.granite.download") }
private suspend fun Api.muxAIGraniteCancel() { client.call("muxai.granite.cancel") }
suspend fun Api.muxAINewChatGpt(): String = client.request<MuxAINewId>("muxai.new_chatgpt").id
suspend fun Api.muxAIAddEndpoint(label: String, baseUrl: String, model: String, key: String): MuxAIProvider =
    muxAIAddEndpoint(label, baseUrl, model, key, null)

internal suspend fun Api.muxAIAddEndpoint(
    label: String, baseUrl: String, model: String, key: String, certificate: MuxAIEndpointCertificate?,
): MuxAIProvider =
    client.request("muxai.add_endpoint", buildJsonObject {
        put("label", label); put("base_url", baseUrl); put("model", model); put("key", key)
        putEndpointCertificate(certificate)
    })
internal enum class MuxAIEndpointKeyAction(val title: String, val id: String) {
    Keep("Keep API key", "keep"), Replace("Replace API key", "replace"), Remove("Remove API key", "remove"),
}

internal suspend fun Api.muxAIUpdateEndpoint(
    id: String,
    label: String,
    baseUrl: String,
    model: String,
    keyAction: MuxAIEndpointKeyAction,
    key: String,
): MuxAIProvider = muxAIUpdateEndpoint(id, label, baseUrl, model, keyAction, key, null)

internal suspend fun Api.muxAIUpdateEndpoint(
    id: String,
    label: String,
    baseUrl: String,
    model: String,
    keyAction: MuxAIEndpointKeyAction,
    key: String,
    certificate: MuxAIEndpointCertificate?,
): MuxAIProvider = client.request("muxai.update_endpoint", buildJsonObject {
    put("id", id)
    put("label", label)
    put("base_url", baseUrl)
    put("model", model)
    put("key_action", keyAction.id)
    if (keyAction == MuxAIEndpointKeyAction.Replace) put("key", key)
    putEndpointCertificate(certificate)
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
    val reason: String = "",
    val calendarEvent: MuxAICalendarEventReceipt? = null,
    val receiptSources: JsonArray? = null,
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
    /** A card that always shows, such as a feedback report's: it offers no Always allow. */
    @kotlinx.serialization.SerialName("always_card") val alwaysCard: Boolean = false,
    /** Why the card shows although its group is allowed (mux-ai.md "Tools and approvals"). */
    val reason: String = "",
)

/** The card's Always allow label, or null when the card offers none (mux-ai.md "Approval settings"). */
internal fun proposalAlwaysAllowLabel(p: MuxAIProposal?): String? =
    if (p == null || p.alwaysCard || p.reason.isNotBlank()) null else alwaysAllowLabel(p.group)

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
    /**
     * approval, error, usage, sign_in, not_eligible, rule_run, unrequested, attachment_note, or a
     * scheduled follow-up's followup, followup_due, followup_run, followup_skipped or needs_tap,
     * or a background send's auto_sent, auto_not_sent, auto_uncertain or auto_needs_tap.
     */
    val card: String = "",
    /** pending, approved, declined or expired. */
    val state: String = "",
    val approval: MuxAIApproval? = null,
    val ruleId: String = "",
    val revision: Int = 0,
    /** A background send's chat, from Core's own data. */
    val conversationId: Long = 0,
    /** The sent message's native ID in that chat, for Delete for everyone. */
    val nativeId: String = "",
    /** Whether the chat can delete the sent message for everyone. */
    val canDelete: Boolean = false,
    /** The background send's network ID. */
    val network: String = "",
    @SerialName("turn_id") val incomingTurnId: String = "",
    @SerialName("profile_id") val incomingProfile: String = "",
    @SerialName("input_count") val incomingInputCount: Int = 0,
    @SerialName("status") val incomingStatus: String = "",
    @SerialName("reason") val incomingReason: String = "",
    @SerialName("provider_status") val incomingProviderStatus: Int = 0,
)

/** The mux assistant history item of a stored item, or null for an item without one. */
fun Item.muxAI(): MuxAIItem? {
    val raw = (payload as? JsonObject)?.get("muxai") as? JsonObject ?: return null
    return runCatching { MostJson.decodeFromJsonElement<MuxAIItem>(raw) }.getOrNull()?.takeIf { it.kind.isNotEmpty() }
}

/**
 * Whether the stored mux assistant item has [kind] and belongs to tool call [callId]. It reads only
 * those two fields: every visible tool card asks this of every loaded item.
 */
internal fun Item.isMuxAIToolItem(kind: String, callId: String): Boolean {
    val raw = (payload as? JsonObject)?.get("muxai") as? JsonObject ?: return false
    fun text(name: String) = (raw[name] as? JsonPrimitive)?.contentOrNull.orEmpty()
    return text("kind") == kind && text("call_id") == callId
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
    data class ToolCall(
        val tool: String, val callId: String, val args: List<Pair<String, String>>, val reason: String = "",
    ) : MuxAICardView
    /** A result shown on its own, when its call is not in view. */
    data class ToolResult(
        val tool: String, val callId: String, val failed: Boolean, val sources: List<MuxAIToolSource>,
        val notice: MuxAIToolNotice?, val calendarEvent: MuxAICalendarEventReceipt? = null,
        val status: String = "",
        val followUp: MuxAIToolSource? = null,
        val tracking: MuxAIToolSource? = null,
    ) : MuxAICardView {
        val line: String get() = when {
            notice?.unconfirmed == true -> "Outcome unconfirmed · $tool"
            failed -> "Tool failed · $tool"
            calendarEvent != null -> "Calendar event created"
            followUp != null -> if (tool == "mux.create_matter") "Matter created" else "Matter updated"
            tracking != null -> "Tracking updated"
            else -> muxAIToolLine(tool)
        }
    }
    data object Compaction : MuxAICardView
    data class Approval(val state: String, val approval: MuxAIApproval, val text: String) : MuxAICardView {
        val summary: String get() = approval.proposal?.summary?.ifBlank { null } ?: approval.action.ifBlank { approval.tool }
        val detail: List<Pair<String, String>> get() = personalInstructionReviewLines(approval.tool, approval.proposal?.detail)
            ?: inertLines(approval.proposal?.detail ?: approval.args)
    }
    /** error, usage, sign_in or not_eligible. */
    data class Notice(val card: String, val text: String) : MuxAICardView
    /** A background run's result: a rule's, or a scheduled follow-up's under its own [title]. */
    data class RuleRun(val text: String, val attribution: String, val title: String = "Rule run") : MuxAICardView
    data class IncomingBatch(
        val turnId: String, val profile: String, val inputCount: Int, val text: String, val matters: List<MuxAIToolSource>,
        val status: String = "",
        val reason: String = "",
        val providerStatus: Int = 0,
    ) : MuxAICardView {
        val statusLabel: String get() = when (status) {
            "capped" -> "Reached the turn limit"
            "failed" -> "Couldn't finish processing"
            "cancelled" -> "Processing cancelled"
            "awaiting_approval" -> "Waiting for approval"
            else -> ""
        }

        val reasonLabel: String get() = when (reason) {
            "provider_auth" -> "Sign in to the selected provider again."
            "provider_usage_limit" -> "The selected provider reached its usage limit."
            "context_limit" -> "The batch exceeded the selected provider’s context limit."
            "provider_not_eligible" -> "The selected account can’t use this provider."
            "provider_rejected_request" -> "The selected provider rejected the request."
            "provider_model_unavailable" -> "The selected model is unavailable. Check the model in Mux AI settings."
            "provider_rejected_model" -> "The provider rejected the selected model. Check the model in Mux AI settings."
            "provider_rejected_tools" -> "The provider rejected the tool definitions for this run."
            "provider_rejected_input" -> "The provider rejected the input format for this run."
            "provider_rejected_option" -> "The provider rejected a request option for this run."
            "provider_rejected_stream" -> "The provider rejected the run after opening the response."
            "provider_incomplete_response" -> "The selected provider returned an incomplete response."
            "provider_unavailable" -> "The selected provider couldn’t complete the response."
            "output_limit" -> "The response exceeded the processing limit."
            "inference_deadline" -> "The response took too long."
            "provider_changed", "provider_read_blocked" -> "Provider approval or access changed during processing."
            "analyzer_access_changed", "active_profile_changed" -> "Access changed during processing."
            "incognito" -> "Incognito stopped this turn."
            "background_off" -> "Background processing was turned off during this turn."
            "provider_or_scope_stopped" -> "This run did not record a specific cause."
            else -> ""
        }.let { label ->
            if (label.isNotBlank() && providerStatus in 400..499) "$label (HTTP $providerStatus)" else label
        }
    }
    /** The note under an attachment the model cannot read. */
    data class AttachmentNote(val text: String) : MuxAICardView
    /**
     * A send a background turn made, or tried to make, without the user's tap (mux-ai.md "Sending
     * from background turns"). [deleteTarget] is the chat and message that **Delete for everyone**
     * removes, only on a sent card whose chat supports it.
     */
    data class AutoSend(
        val outcome: MuxAIAutoSendOutcome,
        val text: String,
        val deleteTarget: Pair<Long, String>?,
        val network: String = "",
    ) : MuxAICardView
    data class Other(val text: String) : MuxAICardView
}

fun muxAICardView(it: MuxAIItem): MuxAICardView = when (it.kind) {
    "tool_call" -> MuxAICardView.ToolCall(muxAIToolDisplayName(it.tool), it.callId, inertLines(it.args), it.reason)
    "tool_result" -> muxAIToolResultView(it)
    "compaction" -> MuxAICardView.Compaction
    else -> {
        val r = it.cardResult()
        when (r?.card) {
            "approval" -> MuxAICardView.Approval(r.state.ifBlank { "pending" }, r.approval ?: MuxAIApproval(), it.text)
            "error", "usage", "sign_in", "not_eligible" -> MuxAICardView.Notice(r.card, it.text)
            "rule_run" -> MuxAICardView.RuleRun(it.text, muxAIAttribution(it))
            "followup_run" -> MuxAICardView.RuleRun(it.text, muxAIAttribution(it), title = "Scheduled follow-up")
            "incoming_batch" -> MuxAICardView.IncomingBatch(
                r.incomingTurnId, r.incomingProfile, r.incomingInputCount, it.text,
                if (it.isError || it.synthetic) emptyList() else
                    it.receiptSources.orEmpty().mapNotNull { record -> matterReceiptSource(record, r.incomingProfile) }.distinctBy { it.link },
                r.incomingStatus, r.incomingReason, r.incomingProviderStatus,
            )
            "attachment_note" -> MuxAICardView.AttachmentNote(it.text)
            "auto_sent", "auto_not_sent", "auto_uncertain", "auto_needs_tap" -> muxAIAutoSendView(r, it.text)
            else -> MuxAICardView.Other(it.text)
        }
    }
}

/** What became of a background send. */
enum class MuxAIAutoSendOutcome(val title: String) {
    Sent("Sent automatically"),
    NotSent("Not sent"),
    Uncertain("May not have finished"),
    NeedsTap("Needs your tap"),
}

/** A background send's card, from its stored result. */
fun muxAIAutoSendView(r: MuxAICardResult, text: String): MuxAICardView.AutoSend {
    val outcome = when (r.card) {
        "auto_sent" -> MuxAIAutoSendOutcome.Sent
        "auto_uncertain" -> MuxAIAutoSendOutcome.Uncertain
        "auto_needs_tap" -> MuxAIAutoSendOutcome.NeedsTap
        else -> MuxAIAutoSendOutcome.NotSent
    }
    val target = if (outcome == MuxAIAutoSendOutcome.Sent && r.canDelete && r.conversationId > 0 && r.nativeId.isNotBlank())
        r.conversationId to r.nativeId else null
    return MuxAICardView.AutoSend(outcome, text, target, r.network)
}

/** A tool card's one collapsed line. */
data class MuxAIToolNotice(val text: String, val unconfirmed: Boolean = false)

data class MuxAIToolSource(val label: String, val link: String = "", val profile: String = "")

private fun receiptSource(value: JsonElement, kind: String, label: String, expectedProfile: String? = null): MuxAIToolSource? {
    val record = value as? JsonObject ?: return null
    if (record["kind"] != JsonPrimitive(kind)) return null
    val link = (record["local_link"] as? JsonPrimitive)?.content.orEmpty()
    val profile = (record["profile_id"] as? JsonPrimitive)?.content.orEmpty()
    if (!isMuxLocalLink(link) || profile.isBlank() || expectedProfile != null && profile != expectedProfile) return null
    return MuxAIToolSource(label, link, profile)
}

private fun matterReceiptSource(value: JsonElement, expectedProfile: String? = null): MuxAIToolSource? =
    receiptSource(value, "followup", "Open Matter", expectedProfile)

private val matterTools = setOf("mux.create_matter", "mux.update_matter", "mux.update_followup")

private fun muxAIToolResultView(it: MuxAIItem): MuxAICardView.ToolResult {
    val notice = muxAIToolNotice(it)
    val confirmed = notice == null && !it.isError && !it.synthetic
    val event = if (confirmed && it.tool == "mux.calendar_create") it.calendarEvent else null
    val (followUpReceipts, otherReceipts) = it.receiptSources.orEmpty().partition { (it as? JsonObject)?.get("kind") == JsonPrimitive("followup") }
    val followUp = if (confirmed && it.tool in matterTools) {
        followUpReceipts.singleOrNull()?.let { matterReceiptSource(it) }
    } else null
    val trackingTool = it.tool == "mux.update_matter_tracking"
    val tracking = if (confirmed && trackingTool) otherReceipts.mapNotNull { receiptSource(it, "tracking", "Open Tracking") }.singleOrNull() else null
    val sources = if (notice == null && it.tool !in matterTools && !trackingTool)
        toolResultSources(it.result, JsonArray(otherReceipts)) else emptyList()
    return MuxAICardView.ToolResult(muxAIToolDisplayName(it.tool), it.callId, it.isError,
        sources, notice, event,
        if (notice == null && event == null && followUp == null && tracking == null && !it.isError) toolResultStatus(it) else "",
        followUp, tracking)
}

private fun toolResultStatus(it: MuxAIItem): String {
    val result = (it.result as? JsonObject) ?: return ""
    if (result["sensitive"] == JsonPrimitive(true)) return "Completed. Private result."
    val data = result["data"] as? JsonObject ?: return ""
    if (!it.tool.startsWith("mux.") && !it.tool.startsWith("phone.")) return ""
    val operationResult = if (it.tool == "mux.get_operation") data["result"] as? JsonObject else null
    val status = operationResult?.get("status") ?: data["status"] ?: if (it.tool == "mux.get_operation") data["state"] else null
    return when ((status as? JsonPrimitive)?.content) {
        "queued" -> "Queued for delivery"
        "sent" -> "Sent"
        "delivered" -> "Delivered"
        "read" -> "Read"
        "created" -> "Created"
        "saved" -> "Saved"
        "done", "completed" -> "Completed"
        "requested" -> "Requested. Waiting for the provider to confirm."
        "pending", "waiting_for_user" -> "Waiting for review"
        "running" -> "In progress"
        "executed" -> "Dispatched"
        "declined" -> "Declined"
        "expired" -> "Expired"
        "stale" -> "The reviewed action changed."
        "skipped" -> "Skipped"
        "deleted" -> "Deleted"
        "cancelled" -> "Cancelled"
        "failed" -> "The action failed."
        else -> when {
            data["deleted"] == JsonPrimitive(true) -> "Deleted"
            data["updated"] == JsonPrimitive(true) -> "Updated"
            it.tool == "mux.save_draft" && data["draft_id"] is JsonPrimitive -> "Draft saved"
            else -> ""
        }
    }
}

private fun muxAIToolDisplayName(storedTool: String): String = when (storedTool) {
    "mux.calendar_create" -> "mux.calendar_event_create"
    "mux.calendar_create_local" -> "mux.calendar_create"
    else -> storedTool
}

private fun muxAIToolNotice(it: MuxAIItem): MuxAIToolNotice? {
    val result = it.result as? JsonObject
    fun JsonObject?.status() = (this?.get("status") as? JsonPrimitive)?.takeIf { it.isString }?.content
    val status = result.status()
    if ((result?.get("data") as? JsonObject).status() in setOf("unknown", "unconfirmed")) {
        val guidance = if (it.tool in setOf("mux.calendar_create", "mux.calendar_create_local"))
            "Check Calendar before trying again." else "Check the destination before trying again."
        return MuxAIToolNotice(guidance, unconfirmed = true)
    }
    if (!it.isError || status == "request_not_recognized") return null
    if (status == "unknown_outcome") return MuxAIToolNotice("The tool did not confirm what happened.", unconfirmed = true)
    val text = when (status) {
        "invalid_argument" -> "The tool rejected the arguments."
        "not_found" -> "The requested item isn’t available."
        "unsupported" -> "This action isn’t supported for the selected destination or device."
        "permission_missing" -> when (it.tool) {
            "mux.calendar_create" -> "Allow Calendar editing in Android before asking to add the event again."
            "mux.calendar_create_local" -> "Enable the phone calendar in Mux and allow Calendar editing in Android before asking again."
            else -> "The tool needs a device permission."
        }
        "foreground_required" -> "Open Mux to use this tool."
        "approval_required", "not_permitted", "unauthorized" -> "The tool didn’t have permission for this action."
        "denied" -> if (result?.get("reason") == JsonPrimitive("approval_policy"))
            "The approval setting for this action is Never." else "The action was denied."
        "declined" -> "The action was declined."
        "stale_review" -> "The reviewed action changed or expired. Review it again."
        "cancelled" -> "The tool call was cancelled."
        "rate_limited", "busy" -> "The tool is busy."
        "timeout" -> "The tool did not respond in time."
        "unavailable", "temporarily_unavailable" -> "The tool is currently unavailable."
        else -> "The tool reported an error."
    }
    return MuxAIToolNotice(text)
}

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
fun toolResultSources(result: JsonElement?, receiptSources: JsonArray? = null): List<MuxAIToolSource> {
    val obj = result as? JsonObject ?: JsonObject(emptyMap())
    fun JsonObject.s(key: String) = (this[key] as? JsonPrimitive)?.takeIf { it.isString }?.content.orEmpty()
    val records = (obj["records"] as? JsonArray).orEmpty() + receiptSources.orEmpty()
    if (records.isNotEmpty()) return records.mapNotNull { r ->
        val rec = r as? JsonObject ?: return@mapNotNull null
        val sender = (rec["sender"] as? JsonObject)?.let { it.s("name").ifBlank { it.s("address") } }.orEmpty()
        val label = listOf(rec.s("kind"), rec.s("network_id").let { if (it.isBlank()) "" else accountNetworkLabel(it) }, sender, rec.s("subject"))
            .filter { it.isNotBlank() }.joinToString(" · ")
        if (label.isBlank()) null else MuxAIToolSource(label,
            rec.s("local_link").takeIf(::isMuxLocalLink).orEmpty(), rec.s("profile_id"))
    }
    (obj["error"] as? JsonObject)?.let { e -> return listOf(MuxAIToolSource(e.s("message").ifBlank { e.s("code") }.ifBlank { "Error" })) }
    obj.s("status").takeIf { it.isNotBlank() }?.let { return listOf(MuxAIToolSource("Status: $it")) }
    return emptyList()
}

fun muxAIApprovalStateLabel(state: String): String = when (state) {
    "approved" -> "Approved"
    "declined" -> "Declined. Nothing was done."
    "expired" -> "Expired. Nothing was done."
    else -> ""
}

/** The live reply stays with the conversation while its full or floating view changes. */
@Stable
class MuxAIChatState {
    var stream by mutableStateOf(MuxAIStream())
    var providers by mutableStateOf<MuxAIProviders?>(null)
    var error by mutableStateOf<String?>(null)
    internal var conversationId = 0L
        private set
    internal var lastTurn = ""
        private set

    /** A turn starts when Core accepts the user's message or an approval tap. */
    fun started() { stream = stream.copy(running = true) }

    internal fun bind(id: Long) {
        if (conversationId == id) return
        conversationId = id
        lastTurn = ""
        stream = MuxAIStream()
        error = null
    }

    internal fun receive(event: JsonObject, profile: String? = null) {
        if (conversationId == 0L || event.long("conversation_id") != conversationId ||
            (profile != null && (event["profile_id"] as? JsonPrimitive)?.content != profile)) return
        when (event.type()) {
            "muxai.status", "muxai.delta", "muxai.reasoning", "muxai.turn" -> {
                lastTurn = (event["turn_id"] as? JsonPrimitive)?.content.orEmpty()
                stream = stream.after(event, conversationId)
            }
        }
    }
}

internal val LocalMuxAIChat = compositionLocalOf<MuxAIChatState?> { null }

@Composable
internal fun LoadMuxAIChatProviders(api: Api, state: MuxAIChatState) {
    LaunchedEffect(api, state) {
        suspend fun load() {
            try { state.providers = api.muxAIProviders() } catch (e: Exception) { e.rethrowCancellation() }
        }
        load()
        api.client.events.collect { evt ->
            when (evt.type()) {
                "network.changed", "account.changed", "muxai.chatgpt.changed", "core.ready" -> load()
            }
        }
    }
}

@Composable
fun rememberMuxAIChat(api: Api, conversationId: Long): MuxAIChatState {
    LocalMuxAIChat.current?.let { shared ->
        SideEffect { shared.bind(conversationId) }
        return shared
    }
    val state = remember(conversationId) { MuxAIChatState().apply { bind(conversationId) } }
    LoadMuxAIChatProviders(api, state)
    LaunchedEffect(api, state) { api.client.events.collect { state.receive(it) } }
    return state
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
fun MuxAICard(
    api: Api, item: Item, items: List<Item>, chat: MuxAIChatState?, onSettings: () -> Unit, onOpenResult: () -> Unit = {},
) {
    val mi = item.muxAI() ?: return
    val openSource = LocalOpenMuxAIToolSource.current
    val profiles = LocalProfiles.current
    val active = LocalScreenActive.current
    val profileNow by rememberUpdatedState(profiles?.active)
    val activeNow by rememberUpdatedState(active)
    val scope = rememberCoroutineScope()
    var sourceError by remember(item.id, profileNow) { mutableStateOf(false) }
    fun open(source: MuxAIToolSource, accepts: (MuxAILinkDestination) -> Boolean = { true }) {
        val state = profiles ?: return
        val profile = state.active
        val currentScope = state.scopeId ?: EverythingProfileId
        val targetProfile = source.profile.ifBlank { currentScope }
        if (openSource == null || !active) return
        if (targetProfile != profile && targetProfile != currentScope) {
            sourceError = true
            return
        }
        scope.launch {
            val destination = try { api.resolveMuxAILink(source.link, targetProfile).takeIf(accepts) }
            catch (e: Exception) { e.rethrowCancellation(); null }
            if (!activeNow || profileNow != profile || (destination?.followUpId ?: 0) > 0 && IncognitoState.on) return@launch
            sourceError = destination == null
            if (destination != null) {
                onOpenResult()
                openSource(source.link, destination, targetProfile)
            }
        }
    }
    val openLink: ((MuxAIToolSource) -> Unit)? = if (openSource != null && active) ({ source -> open(source) }) else null
    @Composable
    fun ExactWriteLinks(result: MuxAICardView.ToolResult?) {
        if (openLink == null || IncognitoState.on) return
        result?.followUp?.takeIf { it.profile == profileNow }?.let { source ->
            TextButton(onClick = { open(source) { it.followUpId > 0 && it.personId == 0L } }) { Text(source.label) }
        }
        result?.tracking?.takeIf { it.profile == profileNow }?.let { source ->
            TextButton(onClick = { open(source) { !IncognitoState.on && it.trackingSourceId > 0 && it.conversationId > 0 && it.item == null } }) {
                Text(source.label)
            }
        }
    }
    when (val v = muxAICardView(mi)) {
        is MuxAICardView.ToolCall -> {
            val result = remember(items, v.callId) {
                items.firstNotNullOfOrNull { other -> if (other.isMuxAIToolItem("tool_result", v.callId)) other.muxAI() else null }
                    ?.let(::muxAIToolResultView)
            }
            ToolCard(result?.line ?: muxAIToolLine(v.tool), v.args, result?.sources, v.reason, result?.notice,
                detailToolName = v.tool.takeIf { it != mi.tool }, status = result?.status.orEmpty(), onOpenSource = openLink)
            result?.calendarEvent?.let { MuxAICalendarReceiptCard(api, it, onOpenResult, showHeading = false) }
            ExactWriteLinks(result)
        }
        is MuxAICardView.ToolResult -> {
            val shown = remember(items, v.callId) {
                items.any { other -> other.isMuxAIToolItem("tool_call", v.callId) && other.muxAI() != null }
            }
            if (!shown) {
                ToolCard(v.line, emptyList(), v.sources, notice = v.notice, detailToolName = v.tool.takeIf { it != mi.tool },
                    status = v.status, onOpenSource = openLink)
                v.calendarEvent?.let { MuxAICalendarReceiptCard(api, it, onOpenResult, showHeading = false) }
                ExactWriteLinks(v)
            }
        }
        MuxAICardView.Compaction -> CompactionDivider(mi.id) {
            api.client.request<String?>("muxai.compaction_summary", buildJsonObject { put("id", mi.id) })
        }
        is MuxAICardView.Approval -> ApprovalCard(api, v, chat)
        is MuxAICardView.Notice -> NoticeCard(v, onSettings)
        is MuxAICardView.RuleRun -> CardBox {
            Text(v.title, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
            if (v.text.isNotBlank()) Text(v.text)
            if (v.attribution.isNotBlank()) Text(v.attribution, style = MaterialTheme.typography.labelSmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        is MuxAICardView.IncomingBatch -> if (active && canReadIncomingBatch(profiles?.takeIf { it.loaded }?.active, v.profile, IncognitoState.on)) {
            val input = rememberIncomingBatchInput(api, v)
            val verified = input?.takeIf { it.available }
            CardBox {
                Text("Incoming messages", style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
                if (v.text.isNotBlank() && (v.statusLabel.isBlank() || v.text != "Incoming processing did not finish")) Text(v.text)
                if (v.statusLabel.isNotBlank()) Text(v.statusLabel, style = MaterialTheme.typography.bodySmall)
                if (v.reasonLabel.isNotBlank()) Text(v.reasonLabel, style = MaterialTheme.typography.bodySmall)
                IncomingBatchSources(v, input, onSource = { source ->
                    open(MuxAIToolSource("Open source", source.link, v.profile)) {
                        !IncognitoState.on && it.conversationId == source.conversationId && it.item?.id == source.itemId
                    }
                }, enabled = openSource != null)
                if (openSource != null && verified != null) for ((index, matter) in v.matters.withIndex()) {
                    TextButton(onClick = { open(matter) { it.followUpId > 0 && it.personId == 0L } }) {
                        Text(if (v.matters.size == 1) matter.label else "${matter.label} ${index + 1}")
                    }
                }
            }
            if (verified != null) IncomingBatchTranscript(v.turnId, verified.activity)
        }
        is MuxAICardView.AttachmentNote -> Text(v.text, style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 2.dp),
            textAlign = androidx.compose.ui.text.style.TextAlign.End)
        is MuxAICardView.AutoSend -> AutoSendCard(api, v)
        is MuxAICardView.Other -> if (v.text.isNotBlank()) CardBox { Text(v.text) }
    }
    if (sourceError) Text(MuxAILinkUnavailable, style = MaterialTheme.typography.bodySmall)
}

/** A background send's log card, with Delete for everyone where the chat supports it. */
@Composable
private fun AutoSendCard(api: Api, v: MuxAICardView.AutoSend) {
    val scope = rememberCoroutineScope()
    var confirming by remember(v.deleteTarget) { mutableStateOf(false) }
    var deleted by remember(v.deleteTarget) { mutableStateOf(false) }
    var error by remember(v.deleteTarget) { mutableStateOf<String?>(null) }
    CardBox {
        Text(v.outcome.title, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold,
            color = if (v.outcome == MuxAIAutoSendOutcome.Sent) MaterialTheme.colorScheme.onSurface else MaterialTheme.colorScheme.error)
        if (v.text.isNotBlank()) Text(v.text)
        val target = v.deleteTarget
        if (target != null) {
            if (deleted) {
                Text("Deleted for everyone", style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant)
            } else {
                TextButton(onClick = { confirming = true }) { Text("Delete for everyone") }
            }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
    }
    val target = v.deleteTarget
    if (confirming && target != null) {
        AlertDialog(onDismissRequest = { confirming = false },
            title = { Text("Delete for everyone?") },
            text = { Text("The message is deleted on ${networkLabel(v.network)} for everyone in the chat.") },
            confirmButton = {
                TextButton(onClick = {
                    confirming = false
                    scope.launch {
                        try {
                            api.deleteForEveryone(target.first, target.second); deleted = true; error = null
                        } catch (e: Exception) {
                            e.rethrowCancellation(); error = e.message
                        }
                    }
                }) { Text("Delete") }
            },
            dismissButton = { TextButton(onClick = { confirming = false }) { Text("Cancel") } })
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
internal fun ToolCard(
    line: String, args: List<Pair<String, String>>, sources: List<MuxAIToolSource>?, reason: String = "",
    notice: MuxAIToolNotice? = null, detailToolName: String? = null, status: String = "",
    onOpenSource: ((MuxAIToolSource) -> Unit)? = null,
) {
    var open by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(vertical = 2.dp)) {
        Text((if (open) "▾ " else "▸ ") + line, style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.clickable(onClickLabel = if (open) "Collapse" else "Show details") { open = !open }
                .padding(horizontal = 8.dp, vertical = 4.dp))
        if (reason.isNotBlank()) Text(reason, style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = if (open) Int.MAX_VALUE else 2, overflow = TextOverflow.Ellipsis,
            modifier = Modifier.padding(start = 20.dp, end = 8.dp, bottom = 4.dp))
        if (notice != null) Text(notice.text, style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 20.dp, end = 8.dp, bottom = 4.dp))
        if (status.isNotBlank()) Text(status, style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 20.dp, end = 8.dp, bottom = 4.dp))
        if (open) Column(Modifier.padding(start = 20.dp, end = 8.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            if (detailToolName != null) InertLines(listOf("Tool" to detailToolName))
            if (args.isNotEmpty()) {
                Text("Arguments", style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold)
                InertLines(args)
            }
            if (sources != null && (notice == null || sources.isNotEmpty())) {
                Text("Sources", style = MaterialTheme.typography.labelSmall, fontWeight = FontWeight.SemiBold)
                if (sources.isEmpty()) Text("None", style = MaterialTheme.typography.bodySmall)
                for (source in sources) {
                    if (source.link.isNotBlank() && onOpenSource != null) {
                        Text(source.label, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.clickable(onClickLabel = "Open source") { onOpenSource(source) })
                    } else Text(source.label, style = MaterialTheme.typography.bodySmall)
                }
            }
        }
    }
}

@Composable
internal fun CompactionDivider(id: String, loadSummary: suspend () -> String?) {
    var open by remember(id) { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth().clickable(onClickLabel = "Read context summary", role = Role.Button) { open = true }
        .padding(vertical = 12.dp), verticalAlignment = Alignment.CenterVertically) {
        HorizontalDivider(Modifier.weight(1f))
        Text("Earlier messages summarized for the model", style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 8.dp))
        HorizontalDivider(Modifier.weight(1f))
    }
    if (open) {
        val summary by produceState<Result<String?>?>(null, id) {
            value = try {
                Result.success(loadSummary())
            } catch (error: Exception) {
                error.rethrowCancellation()
                Result.failure(error)
            }
        }
        AlertDialog(onDismissRequest = { open = false }, title = { Text("Context summary") }, text = {
            when {
                summary == null -> ContentLoadingIndicator("Loading context summary")
                summary?.getOrNull() == null -> Text("This summary is unavailable")
                else -> SelectionContainer {
                    Text(summary?.getOrNull().orEmpty(), Modifier.heightIn(max = 420.dp).verticalScroll(rememberScrollState()))
                }
            }
        }, confirmButton = { TextButton(onClick = { open = false }) { Text("Close") } })
    }
}

@Composable
internal fun ApprovalCard(
    api: Api, v: MuxAICardView.Approval, chat: MuxAIChatState?, allowPersistent: Boolean = true,
) {
    val scope = rememberCoroutineScope()
    var busy by remember(v.approval.id, v.state) { mutableStateOf(false) }
    var error by remember(v.approval.id) { mutableStateOf<String?>(null) }
    CardBox {
        Text(v.summary, fontWeight = FontWeight.SemiBold)
        v.approval.proposal?.reason?.takeIf { it.isNotBlank() }?.let {
            Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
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
            proposalAlwaysAllowLabel(v.approval.proposal)?.takeIf { allowPersistent }?.let { label ->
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
 * chosen in Settings → Mux AI (mux-ai.md "Settings").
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

/** An account's name: its label, else its kind. */
fun muxAIAccountName(p: MuxAIProvider): String = p.label.ifBlank { muxAIKindLabel(p.kind) }

fun muxAIKindLabel(kind: String): String = when (kind) {
    "chatgpt" -> "ChatGPT"
    "endpoint" -> "OpenAI-compatible endpoint"
    "granite" -> "On-device"
    else -> kind
}

/** Shown in place of the composer while no provider account is left. */
@Composable
fun MuxAINoAccount(onAdd: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(12.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Button(onClick = onAdd) { Text("Choose a Mux AI provider") }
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

/** The setup steps, also used from the mux profile to add another provider. */
@Composable
fun MuxAISetup(api: Api, onAdded: (Long) -> Unit) {
    val scope = rememberCoroutineScope()
    var step by remember { mutableStateOf(MuxAISetupStep.Choose) }
    var chatgptId by remember { mutableStateOf<String?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var providers by remember(api) { mutableStateOf<MuxAIProviders?>(null) }
    suspend fun refresh() {
        try { providers = api.muxAIProviders() }
        catch (e: Exception) { e.rethrowCancellation(); error = e.message }
    }
    LaunchedEffect(api, step) {
        if (step == MuxAISetupStep.Choose) {
            refresh()
            api.client.events.collect { if (it.type() == "network.changed") refresh() }
        }
    }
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
            SettingsRow("OpenAI-compatible endpoint", "An HTTP or HTTPS base URL, an API key if needed, and a model.",
                onClick = { step = MuxAISetupStep.Endpoint })
            providers?.providers?.firstOrNull { it.kind == "granite" }?.let { p ->
                MuxAIGraniteRow(p, selected = providers?.selected?.providerId == p.id) { action ->
                    scope.launch {
                        try {
                            api.runGraniteAction(p, action)
                            if (action == GraniteAction.Select) onAdded(api.muxAIOpen()) else refresh()
                        } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
                    }
                }
            }
        }
        MuxAISetupStep.ChatGpt -> chatgptId?.let { id ->
            ChatGPTSignIn(api, id, onDone = { ok -> if (ok) opened() })
            TextButton(onClick = { step = MuxAISetupStep.Choose }) { Text("Back") }
        }
        MuxAISetupStep.Endpoint -> EndpointForm(api, onBack = { step = MuxAISetupStep.Choose }, onAdded = { opened() })
    }
    error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
}

@Stable
private class MuxAIEndpointDraftActions {
    private var approved by mutableStateOf<MuxAIEndpointCertificate?>(null)
    var challenge by mutableStateOf<MuxAIEndpointCertificate?>(null)
        private set
    private var retry: (() -> Unit)? = null
    var tested by mutableStateOf<MuxAIModelList?>(null)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    var testing by mutableStateOf(false)
        private set
    var saving by mutableStateOf(false)
        private set
    val busy: Boolean get() = testing || saving

    fun test(scope: CoroutineScope, request: suspend (MuxAIEndpointCertificate?) -> MuxAIModelList, onListed: (MuxAIModelList) -> Unit) {
        if (busy) return
        tested = null
        error = null
        testing = true
        scope.launch {
            try {
                val list = request(approved)
                if (list.certificate != null) ask(list.certificate) { test(scope, request, onListed) }
                else {
                    tested = list
                    onListed(list)
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message ?: "Couldn't test the endpoint."
            } finally {
                testing = false
            }
        }
    }

    fun save(
        scope: CoroutineScope,
        check: suspend () -> MuxAIEndpointCertificate?,
        write: suspend (MuxAIEndpointCertificate?) -> Unit,
    ) {
        if (busy) return
        error = null
        saving = true
        scope.launch {
            try {
                val certificate = if (approved == null) check() else null
                if (certificate != null) ask(certificate) { save(scope, check, write) }
                else write(approved)
            } catch (e: Exception) {
                e.rethrowCancellation()
                error = e.message ?: "Couldn't save the endpoint."
            } finally {
                saving = false
            }
        }
    }

    private fun ask(certificate: MuxAIEndpointCertificate, action: () -> Unit) {
        challenge = certificate
        retry = action
    }

    fun allow(certificate: MuxAIEndpointCertificate) {
        if (certificate != challenge) return
        approved = certificate
        challenge = null
        val action = retry
        retry = null
        action?.invoke()
    }

    fun decline() {
        challenge = null
        retry = null
        error = "The HTTPS certificate wasn't allowed."
    }
}

@Composable
private fun MuxAIEndpointDraftStatus(actions: MuxAIEndpointDraftActions) {
    actions.tested?.let { result ->
        val count = result.models.size
        val unit = if (count == 1) "model" else "models"
        Text("Connection successful · $count $unit listed", style = MaterialTheme.typography.bodySmall)
    }
    actions.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
    actions.challenge?.let { certificate ->
        MuxAIEndpointCertificateDialog(certificate, { actions.allow(certificate) }, actions::decline)
    }
}

/** When discovery succeeds, the base URL that answered is the one saved. */
@Composable
private fun EndpointForm(api: Api, onBack: () -> Unit, onAdded: () -> Unit) {
    val scope = rememberCoroutineScope()
    var label by remember { mutableStateOf("") }
    var baseUrl by remember { mutableStateOf("") }
    var model by remember { mutableStateOf("") }
    var customModel by remember { mutableStateOf(false) }
    var key by remember { mutableStateOf("") }
    val actions = remember(api, baseUrl, key) { MuxAIEndpointDraftActions() }
    val models = if (actions.testing) MuxAIModelsState.Loading
    else actions.tested?.let { MuxAIModelsState.Loaded(it.models) } ?: MuxAIModelsState.Idle
    fun test() = actions.test(scope, { certificate ->
        api.muxAIDiscoverModels(baseUrl.trim(), key.trim(), certificate = certificate)
    }) { list ->
        model = muxAIPickAfterList(list.models, model, customModel)
    }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        OutlinedTextField(label, { label = it }, label = { Text("Label") }, singleLine = true, enabled = !actions.busy,
            supportingText = { Text("Optional. Shown under each reply.") }, modifier = Modifier.fillMaxWidth())
        OutlinedTextField(baseUrl, { baseUrl = it.trim() }, label = { Text("Base URL") }, singleLine = true,
            placeholder = { Text("https://example.com/v1") },
            supportingText = { Text("HTTP also works with a reachable IP address or host name.") },
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri), modifier = Modifier.fillMaxWidth(), enabled = !actions.busy)
        OutlinedTextField(key, { key = it }, label = { Text("API key") }, supportingText = { Text("Leave empty if your endpoint does not require a key.") }, singleLine = true,
            visualTransformation = PasswordVisualTransformation(),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password), modifier = Modifier.fillMaxWidth(), enabled = !actions.busy)
        MuxAIModelDropdown(models, model, modifier = Modifier.fillMaxWidth(),
            idleHint = "Optional. You can choose a model after adding the endpoint.",
            onSelect = { m -> customModel = models.listed.none { it.id == m }; model = m },
            onRetry = ::test, enabled = !actions.busy)
        TextButton(onClick = ::test, enabled = !actions.busy && muxAIDiscoverable(baseUrl)) {
            Text(if (actions.testing) "Testing…" else "Test")
        }
        MuxAIEndpointDraftStatus(actions)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 4.dp)) {
            Button(enabled = !actions.busy && baseUrl.isNotBlank(), onClick = {
                val base = actions.tested?.baseUrl?.ifBlank { null } ?: baseUrl.trim()
                actions.save(scope, { api.muxAIEndpointCertificate(base, "") }) { certificate ->
                    api.muxAIAddEndpoint(label.trim(), base, model.trim(), key.trim(), certificate)
                    key = ""
                    onAdded()
                }
            }) { Text(if (actions.saving) "Adding…" else "Add") }
            TextButton(onClick = onBack, enabled = !actions.busy) { Text("Back") }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun EndpointEditor(api: Api, provider: MuxAIProvider, onDismiss: () -> Unit, onSaved: () -> Unit) {
    val scope = rememberCoroutineScope()
    var label by remember(provider.id) { mutableStateOf(provider.label) }
    var baseUrl by remember(provider.id) { mutableStateOf(provider.baseUrl) }
    var model by remember(provider.id) { mutableStateOf(provider.model) }
    var keyAction by remember(provider.id) { mutableStateOf(MuxAIEndpointKeyAction.Keep) }
    var key by remember(provider.id) { mutableStateOf("") }
    val actions = remember(api, provider.id, baseUrl, keyAction, key) { MuxAIEndpointDraftActions() }
    val hasKey = keyAction != MuxAIEndpointKeyAction.Replace || key.isNotBlank()
    ModalBottomSheet(onDismissRequest = { if (!actions.busy) onDismiss() }) {
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 24.dp)
                .verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text("Edit endpoint", style = MaterialTheme.typography.titleMedium)
            OutlinedTextField(label, { label = it }, label = { Text("Label") }, enabled = !actions.busy,
                singleLine = true, modifier = Modifier.fillMaxWidth())
            OutlinedTextField(baseUrl, { baseUrl = it }, label = { Text("Base URL") }, enabled = !actions.busy,
                singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                modifier = Modifier.fillMaxWidth())
            OutlinedTextField(model, { model = it }, label = { Text("Model ID") }, enabled = !actions.busy,
                supportingText = { Text("Optional. Leave blank to keep the saved model.") },
                singleLine = true, modifier = Modifier.fillMaxWidth())
            Text("Keep applies the saved API key to the URL you save.",
                style = MaterialTheme.typography.bodySmall)
            for (action in MuxAIEndpointKeyAction.entries) {
                val selected = action == keyAction
                Row(
                    Modifier.fillMaxWidth().selectable(selected = selected, enabled = !actions.busy,
                        role = Role.RadioButton, onClick = { keyAction = action; key = "" }).padding(vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    RadioButton(selected = selected, onClick = null, enabled = !actions.busy)
                    Spacer(Modifier.width(8.dp))
                    Text(action.title)
                }
            }
            if (keyAction == MuxAIEndpointKeyAction.Replace) {
                OutlinedTextField(key, { key = it }, label = { Text("New API key") }, enabled = !actions.busy,
                    singleLine = true, visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password),
                    modifier = Modifier.fillMaxWidth())
            }
            TextButton(enabled = !actions.busy && hasKey && muxAIDiscoverable(baseUrl), onClick = {
                actions.test(scope, { certificate ->
                    api.muxAIDiscoverModels(baseUrl.trim(), key.trim(), provider.id, keyAction, certificate)
                }) {}
            }) { Text(if (actions.testing) "Testing…" else "Test") }
            MuxAIEndpointDraftStatus(actions)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(enabled = !actions.busy && hasKey && baseUrl.isNotBlank(), onClick = {
                    val base = actions.tested?.baseUrl?.ifBlank { null } ?: baseUrl.trim()
                    actions.save(scope, { api.muxAIEndpointCertificate(base, provider.id) }) { certificate ->
                        api.muxAIUpdateEndpoint(provider.id, label.trim(), base, model.trim(), keyAction, key.trim(), certificate)
                        key = ""
                        onSaved()
                    }
                }) { Text(if (actions.saving) "Saving…" else "Save") }
                TextButton(onClick = onDismiss, enabled = !actions.busy) { Text("Cancel") }
            }
        }
    }
}

/**
 * The mux profile's Accounts and models (mux-ai.md "Profile"): the provider accounts with their
 * health and model, the selected one, Sign in again, Remove and adding another.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MuxAISettingsSection(api: Api, onChanged: (MuxAIProviders) -> Unit = {}) {
    val scope = rememberCoroutineScope()
    var ps by remember { mutableStateOf<MuxAIProviders?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var adding by remember { mutableStateOf(false) }
    var signingIn by remember { mutableStateOf<String?>(null) }
    var removing by remember { mutableStateOf<MuxAIProvider?>(null) }
    var editing by remember(api) { mutableStateOf<MuxAIProvider?>(null) }
    LaunchedEffect(api) {
        suspend fun load() {
            try { ps = api.muxAIProviders(); error = null } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
        }
        load()
        api.client.events.collect { evt ->
            if (evt.type() in setOf("network.changed", "account.changed", "muxai.chatgpt.changed")) load()
        }
    }
    // [onChanged] gets the accounts after each change, so the profile's header follows the selection.
    fun act(block: suspend () -> Unit) = scope.launch {
        try {
            block()
            val now = api.muxAIProviders()
            ps = now; error = null; onChanged(now)
        } catch (e: Exception) {
            e.rethrowCancellation(); error = e.message
        }
    }
    Column(Modifier.fillMaxWidth()) {
        val list = ps?.providers.orEmpty()
        if (ps != null && list.isEmpty()) Text("No mux assistant accounts yet.", modifier = Modifier.padding(16.dp))
        for (p in list) {
            val selected = p.id == ps?.selected?.providerId
            if (p.kind == "granite") {
                MuxAIGraniteRow(p, selected) { action -> act { api.runGraniteAction(p, action) } }
                continue
            }
            Row(Modifier.fillMaxWidth().selectable(selected = selected, enabled = p.ready, role = Role.RadioButton,
                onClick = { act { api.muxAISelect(p.id, "") } }).padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically) {
                RadioButton(selected = selected, onClick = null, enabled = p.ready)
                NetworkIcon(MuxAINetwork, 20)
                Spacer(Modifier.width(8.dp))
                Column(Modifier.weight(1f)) {
                    Text(p.label.ifBlank { muxAIKindLabel(p.kind) })
                    val status = when {
                        !p.ready -> "Sign in again"
                        p.kind == "endpoint" && p.model.isBlank() -> "Choose a model"
                        else -> "Ready"
                    }
                    Text(listOf(muxAIKindLabel(p.kind), p.model, status)
                        .filter { it.isNotBlank() }.joinToString(" · "), style = MaterialTheme.typography.bodySmall,
                        color = if (p.ready) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.error)
                }
                if (p.kind == "chatgpt" && !p.ready) TextButton(onClick = { signingIn = p.id }) { Text("Sign in again") }
                if (p.kind == "endpoint") TextButton(onClick = { editing = p }) { Text("Edit") }
                TextButton(onClick = { removing = p }) { Text("Remove") }
            }
            if (p.ready) key(p.id, p.baseUrl) {
                MuxAIProviderModelPicker(api, p, onChanged = { act { } }, onError = { error = it },
                    eager = p.kind != "endpoint",
                    modifier = Modifier.fillMaxWidth().padding(start = 56.dp, end = 16.dp, bottom = 8.dp))
            }
        }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.padding(horizontal = 16.dp)) }
        SettingsRow("Add another account", "Sign in with ChatGPT or an OpenAI-compatible endpoint", onClick = { adding = true })
    }
    editing?.let { p ->
        EndpointEditor(api, p, onDismiss = { editing = null }, onSaved = { editing = null; act { } })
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

internal enum class GraniteAction(val label: String) { Download("Download"), Cancel("Cancel"), Select("Select") }

internal fun graniteActions(provider: MuxAIProvider, selected: Boolean): List<GraniteAction> = when (provider.localState) {
    "needs_download" -> listOf(GraniteAction.Download)
    "downloading" -> listOf(GraniteAction.Cancel)
    "downloaded", "ready" -> buildList {
        if (!selected && provider.ready) add(GraniteAction.Select)
        if (provider.localError.isNotBlank()) add(GraniteAction.Download)
    }
    else -> emptyList()
}

private suspend fun Api.runGraniteAction(provider: MuxAIProvider, action: GraniteAction) {
    when (action) {
        GraniteAction.Download -> muxAIGraniteDownload()
        GraniteAction.Cancel -> muxAIGraniteCancel()
        GraniteAction.Select -> muxAISelect(provider.id, "")
    }
}

@Composable
private fun MuxAIGraniteRow(provider: MuxAIProvider, selected: Boolean, onAction: (GraniteAction) -> Unit) {
    val status = when (provider.localState) {
        "needs_download" -> if (provider.downloadSize > 0) "1.55 GB download" else "Download required"
        "downloading" -> "Downloading…"
        "downloaded" -> if (selected) "Selected" else "Downloaded"
        "ready" -> if (selected) "Selected · Ready" else "Ready"
        else -> "Unavailable on this device"
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        RadioButton(selected = selected, onClick = null)
        NetworkIcon(MuxAINetwork, 20)
        Spacer(Modifier.width(8.dp))
        Column(Modifier.weight(1f)) {
            Text(muxAIAccountName(provider))
            Text("On-device text · $status", style = MaterialTheme.typography.bodySmall)
            if (provider.localError.isNotBlank()) Text(provider.localError, style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.error)
        }
        for (action in graniteActions(provider, selected)) {
            TextButton(onClick = { onAction(action) }) { Text(action.label) }
        }
    }
}
