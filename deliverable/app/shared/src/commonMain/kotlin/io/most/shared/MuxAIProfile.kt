package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable

// The mux profile (mux-ai.md "Profile"): the assistant's avatar, name and selected account and model,
// then every one of its settings. The chat header and the mux account's settings open it.

/** The mux profile's sections, in the order they show. */
enum class MuxAIProfileSection(val title: String) {
    Accounts("Accounts and models"),
    Approvals("Approvals"),
    Rules("Rules"),
    Scheduled("Scheduled"),
    Background("Background AI"),
    Devices("Phone and Mac tools"),
    Conversation("Conversation"),
    Mcp("MCP server"),
}

/** The sections that show: Conversation only once the mux chat is known. */
fun muxAIProfileSections(hasConversation: Boolean): List<MuxAIProfileSection> =
    MuxAIProfileSection.entries.filter { it != MuxAIProfileSection.Conversation || hasConversation }

/** The header's line under the name: the selected account and its model, or what is missing. */
fun muxAIProfileSubtitle(ps: MuxAIProviders?): String {
    if (ps == null) return ""
    if (ps.providers.isEmpty()) return "No account yet"
    val p = ps.current ?: return "Choose an account"
    val name = muxAIAccountName(p)
    if (!p.ready) return "$name · Sign in again"
    return listOf(name, ps.selected.model.ifBlank { p.model }).filter { it.isNotBlank() }.joinToString(" · ")
}

/** The mux chat's totals (core-api.md "muxai.usage"). */
@Serializable
data class MuxAIStats(
    val replies: Int = 0,
    val modelCalls: Int = 0,
    val inputTokens: Long = 0,
    val outputTokens: Long = 0,
    val totalTokens: Long = 0,
    val cachedTokens: Long = 0,
    val reasoningTokens: Long = 0,
    val summaries: Int = 0,
    /** The latest valid summary's time in milliseconds, 0 when there is none. */
    val lastSummaryTs: Long = 0,
    val messagesAfterSummary: Int = 0,
)

suspend fun Api.muxAIUsage(): MuxAIStats = client.request("muxai.usage")

private fun muxAICount(n: Int, one: String, many: String): String = "${muxAITokens(n.toLong())} ${if (n == 1) one else many}"

/** The Conversation section's usage lines: replies, then the reported tokens. */
fun muxAIUsageLines(s: MuxAIStats): List<String> = buildList {
    if (s.replies == 0 && s.modelCalls == 0) {
        add("No replies yet")
        return@buildList
    }
    add(muxAICount(s.replies, "reply", "replies"))
    if (s.modelCalls == 0) {
        add("Usage not reported")
    } else {
        val total = if (s.totalTokens > 0) s.totalTokens else s.inputTokens + s.outputTokens
        add("Tokens: ${muxAITokens(s.inputTokens)} in · ${muxAITokens(s.outputTokens)} out · ${muxAITokens(total)} total")
        if (s.cachedTokens > 0) add("Cached input: ${muxAITokens(s.cachedTokens)} tokens")
        if (s.reasoningTokens > 0) add("Reasoning: ${muxAITokens(s.reasoningTokens)} tokens")
    }
}

/** The Conversation section's context line; [time] formats the summary's time. */
fun muxAIContextLine(s: MuxAIStats, time: (Long) -> String): String {
    val messages = muxAICount(s.messagesAfterSummary, "message", "messages")
    return if (s.summaries == 0 || s.lastSummaryTs <= 0) "Nothing summarized yet · $messages"
    else "Last summarized ${time(s.lastSummaryTs)} · $messages since"
}

// Background AI limits, as Core enforces them (core/muxrules/rule.go); not settings.
internal const val MuxAIRunMaxCalls = 3
internal const val MuxAIRunMaxTokens = 20_000L
internal const val MuxAIRunMaxMinutes = 2
internal const val MuxAIRuleDailyRuns = 20
internal const val MuxAIAccountDailyTokens = 200_000L

/** The Background AI section's read-only limits. */
fun muxAIBackgroundLimitLines(): List<String> = listOf(
    "Each run: up to $MuxAIRunMaxCalls model calls and ${muxAITokens(MuxAIRunMaxTokens)} tokens, stopped after $MuxAIRunMaxMinutes minutes",
    "Each rule or follow-up: up to $MuxAIRuleDailyRuns runs a day",
    "Each account: up to ${muxAITokens(MuxAIAccountDailyTokens)} tokens a day",
)

/** The MCP server row's state: On, Off, or nothing while unknown. */
fun muxAIMcpSummary(enabled: Boolean?): String = when (enabled) {
    true -> "On"
    false -> "Off"
    null -> ""
}

/** The one row a mux account's settings page shows in place of the assistant's settings. */
data class MuxAIAssistantRow(val title: String, val summary: String, val target: Screen)

/** The mux account's settings row, which opens the mux profile; null for other networks. */
fun muxAIAssistantSettingsRow(network: String): MuxAIAssistantRow? =
    if (network == MuxAINetwork) MuxAIAssistantRow("mux assistant", "Accounts, models, approvals and rules", Screen.MuxAssistantProfile)
    else null

/** Whether the chat header opens the mux profile; checked before any person or thread profile. */
internal fun Conversation.opensMuxProfile(): Boolean = network == MuxAINetwork

/**
 * The mux assistant's avatar: the mux conversation's [avatarUri] through the regular avatar, which
 * draws the letter while there is none. [badge] adds the network mark, as in chat headers; the
 * profile header has none, like a contact profile's. The one place to change its source.
 */
@Composable
fun MuxAssistantAvatar(api: Api?, avatarUri: String = "", size: Int = 44, badge: Boolean = true) {
    Avatar(MuxAIName, if (badge) MuxAINetwork else "", avatarUri, api, size = size)
}

/** The mux profile screen. [onDeleted] runs after Delete chat… removes the mux chat. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MuxAssistantProfileScreen(api: Api, onBack: () -> Unit, onMcpServer: () -> Unit, onDeleted: () -> Unit) {
    var providers by remember { mutableStateOf<MuxAIProviders?>(null) }
    var conv by remember { mutableStateOf<Conversation?>(null) }
    var stats by remember { mutableStateOf<MuxAIStats?>(null) }
    var mcpOn by remember { mutableStateOf<Boolean?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    val chatActions = rememberChatActions(api) { onDeleted() }
    val profileId = LocalProfiles.current?.scopeId
    LaunchedEffect(api) {
        suspend fun loadProviders() {
            try { providers = api.muxAIProviders() } catch (e: Exception) { e.rethrowCancellation(); error = e.message }
        }
        suspend fun loadChat() {
            try {
                val id = conv?.id ?: api.muxAIOpen()
                conv = api.conversation(id)
                stats = api.muxAIUsage()
            } catch (e: Exception) {
                e.rethrowCancellation(); error = e.message
            }
        }
        loadProviders()
        loadChat()
        mcpOn = try { api.mcpStatus().enabled } catch (e: Exception) { e.rethrowCancellation(); null }
        api.client.events.collect { evt ->
            when (evt.type()) {
                "network.changed", "account.changed", "muxai.chatgpt.changed", "core.ready" -> loadProviders()
                "muxai.turn" -> loadChat()
                "item.added", "item.changed" -> if (evt.long("conversation_id") == conv?.id) loadChat()
            }
        }
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("mux assistant") }, navigationIcon = { BackIconButton(onBack) })
    }) { padding ->
        // One column, edge to edge on a phone and at most 720 dp wide, centred, like a contact profile.
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()),
            horizontalAlignment = Alignment.CenterHorizontally) {
            Column(Modifier.widthIn(max = 720.dp).fillMaxWidth()) {
                MuxAIProfileHeader(api, conv?.avatar.orEmpty(), muxAIProfileSubtitle(providers))
                (error ?: chatActions.error)?.let {
                    Text(it, color = MaterialTheme.colorScheme.error, modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
                }
                for (section in muxAIProfileSections(conv != null)) {
                    MuxAIProfileCard(section) {
                        when (section) {
                            MuxAIProfileSection.Accounts -> MuxAISettingsSection(api, onChanged = { providers = it })
                            MuxAIProfileSection.Approvals -> AssistantApprovalSettings(api)
                            MuxAIProfileSection.Rules -> MuxAIRulesPanel(api, profileId, titled = false)
                            MuxAIProfileSection.Scheduled -> MuxAIScheduledPanel(api, profileId)
                            MuxAIProfileSection.Background -> {
                                MuxAIProfileNote("Rules can run mux on a matched message, and scheduled follow-ups at their time. " +
                                    "A run posts a card in the mux chat or leaves a draft; it never sends, changes a rule or " +
                                    "asks for approval.")
                                for (line in muxAIBackgroundLimitLines()) MuxAIProfileLine(line)
                                MuxAIProfileNote("These limits are fixed. A rule's own approved limits can only be lower.")
                            }
                            MuxAIProfileSection.Devices -> {
                                MuxAIProfileNote("Phone and Mac tools run only in a chat turn whose message asks for a device " +
                                    "action, never in a rule's background run. Each use asks on the device's own card, which " +
                                    "names the provider and model that will receive the value.")
                                MuxAIProfileNote("Whether they ask is the Phone tools row in Approvals.")
                            }
                            MuxAIProfileSection.Conversation -> conv?.let { c ->
                                ProfileSubheading("Usage")
                                val s = stats
                                val usage = if (s == null) listOf("Loading…") else muxAIUsageLines(s)
                                for (line in usage) MuxAIProfileLine(line)
                                ProfileSubheading("Context")
                                if (s != null) MuxAIProfileLine(muxAIContextLine(s) { friendlyTime(it) })
                                ProfileCardDivider()
                                SettingsRow("Delete chat…", "Removes the mux chat and its history from this device",
                                    onClick = { chatActions.confirmDelete(c.id, c.title.ifBlank { MuxAIName }) })
                            }
                            MuxAIProfileSection.Mcp -> SettingsRow("MCP server settings",
                                "Clients that use your mux data. Also in the inbox's ⋯ menu.",
                                onClick = onMcpServer, value = muxAIMcpSummary(mcpOn).ifBlank { null })
                        }
                    }
                }
            }
        }
    }
    chatActions.Dialogs()
}

/** The header, like a contact profile's: picture, name and the selected account and model. */
@Composable
private fun MuxAIProfileHeader(api: Api, avatar: String, subtitle: String) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        MuxAssistantAvatar(api, avatar, size = 88, badge = false)
        Spacer(Modifier.height(10.dp))
        Text(MuxAIName, style = MaterialTheme.typography.headlineSmall)
        if (subtitle.isNotBlank()) {
            Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(top = 2.dp))
        }
        Spacer(Modifier.height(14.dp))
    }
}

/** One titled, collapsible section card, drawn like the contact profile's. */
@Composable
private fun MuxAIProfileCard(section: MuxAIProfileSection, content: @Composable () -> Unit) {
    var collapsed by rememberSaveable(section) { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth().padding(horizontal = 12.dp).padding(bottom = 12.dp)
        .clip(RoundedCornerShape(16.dp)).background(MaterialTheme.colorScheme.surfaceContainerLow)) {
        Row(Modifier.fillMaxWidth().clickable(onClickLabel = if (collapsed) "Expand" else "Collapse") { collapsed = !collapsed }
            .padding(start = 16.dp, end = 8.dp, top = 6.dp, bottom = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(section.title, style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.weight(1f).padding(vertical = 8.dp))
            Icon(Glyphs.ArrowDown, contentDescription = null, tint = MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.padding(8.dp).size(18.dp).rotate(if (collapsed) 0f else 180f))
        }
        if (!collapsed) Column(Modifier.fillMaxWidth().padding(bottom = 8.dp)) { content() }
    }
}

@Composable
private fun MuxAIProfileLine(text: String) {
    Text(text, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(horizontal = 16.dp, vertical = 2.dp))
}

@Composable
private fun MuxAIProfileNote(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
}

/** The mux assistant's own person, which People and contact search can find (mux-ai.md "Profile"). */
fun isMuxAssistantPerson(p: PersonDetail): Boolean = p.identities.any { it.network == MuxAINetwork }
