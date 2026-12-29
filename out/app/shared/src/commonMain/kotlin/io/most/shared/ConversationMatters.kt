package io.most.shared

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.put

@Serializable
internal data class LinkedMatter(
    val id: Long,
    val revision: Long,
    val title: String,
    @SerialName("next_action") val nextAction: String = "",
    @SerialName("activity_ts") val activity: Long = 0,
    @SerialName("conversation_ids") val conversationIds: List<Long>,
)

internal fun linkedMattersByConversation(rows: List<LinkedMatter>): Map<Long, List<LinkedMatter>> {
    val index = mutableMapOf<Long, MutableList<LinkedMatter>>()
    for (row in rows) for (id in row.conversationIds) {
        index.getOrPut(id) { mutableListOf() }.add(row)
    }
    return index
}

private val linkedMatterOrder = compareByDescending<LinkedMatter> { it.activity }.thenByDescending { it.id }

internal fun Map<Long, List<LinkedMatter>>.mattersFor(ids: Iterable<Long>): List<LinkedMatter> =
    ids.flatMap { this[it].orEmpty() }.distinctBy { it.id }.sortedWith(linkedMatterOrder)

internal fun Thread.matterConversationIds(): Set<Long> =
    if (archiveReadOnly || kind != "person" && groupId == 0L && conversationKind == "event") emptySet()
    else visibleDraftChannel()?.let { setOf(it) }
        ?: (conversationIds + conversationId).filterTo(mutableSetOf()) { it > 0L }

internal fun standaloneMatters(
    rows: List<FollowUp>, byConversation: Map<Long, List<LinkedMatter>>, shownChats: Iterable<Thread>,
): List<FollowUp> {
    val placed = shownChats.asSequence().flatMap { it.matterConversationIds().asSequence() }.distinct()
        .flatMap { byConversation[it].orEmpty().asSequence() }.map { it.id }.toSet()
    return rows.filterNot { it.id in placed }
}

@Serializable
private data class MatterUndoResult(val clarification: String = "")

internal val LocalConversationMatters = compositionLocalOf<ConversationMatters?> { null }
internal val LocalOpenConversationMatter = compositionLocalOf<(Long) -> Unit> { {} }

internal class ConversationMatters(private val api: Api, val profile: String) {
    private var rows by mutableStateOf(emptyList<LinkedMatter>())
    private var dismissedThrough by mutableStateOf(emptyMap<Long, Long>())
    private var dismissing by mutableStateOf(emptySet<Long>())
    val byConversation by derivedStateOf { linkedMattersByConversation(rows.filterNot { isDismissed(it.id, it.revision) }) }

    fun isDismissed(id: Long, revision: Long): Boolean = revision <= (dismissedThrough[id] ?: -1L)

    suspend fun observe() = api.client.refreshOnEvents(changed = { event ->
        when (event.type()) {
            FollowUpsChanged -> event["profile_id"] == null || event["profile_id"] == JsonPrimitive(profile)
            "item.changed", "conversation.removed", "conversation.deleted" ->
                event.long("conversation_id")?.let { it in byConversation } ?: byConversation.isNotEmpty()
            "account.changed", "account.removed", "profiles.changed", "chat.incognito_changed", "core.ready", "desktop.connected" -> true
            else -> false
        }
    }) {
        AppForeground.await()
        rows = try {
            api.client.request("followups.linked", followUpParams(profile) {})
        } catch (e: Exception) {
            e.rethrowCancellation()
            emptyList()
        }
    }

    fun canDismiss(id: Long, revision: Long): Boolean =
        id !in dismissing && !isDismissed(id, revision)

    fun dismiss(id: Long, revision: Long, scope: CoroutineScope, snackbar: SnackbarHostState) {
        if (!canDismiss(id, revision)) return
        dismissing = dismissing + id
        scope.launch {
            val dismissed = try {
                api.client.request<FollowUp>("followups.dismiss", followUpParams(profile) {
                    put("id", id)
                    put("revision", revision)
                }).also { dismissedThrough = dismissedThrough + (id to it.revision) }
            } catch (e: Exception) {
                e.rethrowCancellation()
                snackbar.showSnackbar("Couldn't dismiss this Matter. Try again.")
                return@launch
            } finally {
                dismissing = dismissing - id
            }
            val result = snackbar.showSnackbar("Matter dismissed", actionLabel = "Undo", duration = SnackbarDuration.Long)
            if (result != SnackbarResult.ActionPerformed) return@launch
            try {
                val restored = api.client.request<MatterUndoResult>("followups.command", followUpParams(profile) {
                    put("id", id)
                    put("revision", dismissed.revision)
                    put("text", "undo")
                })
                if (restored.clarification.isNotBlank()) snackbar.showSnackbar(restored.clarification)
            } catch (e: Exception) {
                e.rethrowCancellation()
                snackbar.showSnackbar("Couldn't undo this dismissal. Open Matters to review it.")
            }
        }
    }
}

@Composable
internal fun rememberConversationMatters(api: Api, profile: String, ready: Boolean): ConversationMatters {
    val matters = remember(api, profile, ready, IncognitoState.on) { ConversationMatters(api, profile) }
    val incognito = IncognitoState.on
    LaunchedEffect(matters, ready, incognito) { if (ready && !incognito) matters.observe() }
    return matters
}

@Composable
internal fun LinkedMatterMark(count: Int, modifier: Modifier = Modifier) {
    if (count == 0) return
    Box(modifier.size(21.dp).background(MaterialTheme.colorScheme.tertiaryContainer, CircleShape),
        contentAlignment = Alignment.Center) {
        Icon(railViewIcon(RailView.FollowUps), if (count == 1) "1 linked Matter" else "$count linked Matters",
            modifier = Modifier.size(13.dp), tint = MaterialTheme.colorScheme.onTertiaryContainer)
    }
}

@Composable
internal fun MatterDismissButton(title: String, enabled: Boolean, onDismiss: () -> Unit) {
    IconButton(enabled = enabled, onClick = onDismiss) {
        Icon(Glyphs.Close, contentDescription = "Dismiss Matter \"$title\"", modifier = Modifier.size(18.dp),
            tint = if (enabled) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.outline)
    }
}

@Composable
internal fun ConversationMatterBar(conversationIds: List<Long>, snackbar: SnackbarHostState) {
    val state = LocalConversationMatters.current ?: return
    val index = state.byConversation
    val rows = remember(index, conversationIds) { index.mattersFor(conversationIds) }
    val scope = rememberCoroutineScope()
    if (rows.isEmpty()) return
    val open = LocalOpenConversationMatter.current
    var expanded by rememberSaveable(state.profile, conversationIds) { mutableStateOf(false) }
    Surface(
        modifier = Modifier.padding(horizontal = 12.dp, vertical = 4.dp).fillMaxWidth(),
        color = MaterialTheme.colorScheme.surfaceVariant,
        shape = MaterialTheme.shapes.medium,
    ) {
        Column {
            if (rows.size > 1) Row(
                Modifier.fillMaxWidth().clickable(
                    role = Role.Button,
                    onClickLabel = if (expanded) "Hide linked Matters" else "Show linked Matters",
                    onClick = { expanded = !expanded },
                ).heightIn(min = 48.dp).padding(start = 12.dp, end = 14.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                LinkedMatterMark(rows.size)
                Text("${rows.size} linked Matters", style = MaterialTheme.typography.titleSmall, modifier = Modifier.weight(1f))
                Icon(SettingsGlyphs.Chevron, contentDescription = null,
                    modifier = Modifier.size(18.dp).rotate(if (expanded) -90f else 90f))
            }
            if (rows.size == 1 || expanded) Column(
                Modifier.heightIn(max = 160.dp).verticalScroll(rememberScrollState()),
            ) {
                for (row in rows) key(row.id) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Row(
                            Modifier.weight(1f).clickable(
                                role = Role.Button, onClickLabel = "Open Matter with Mux AI",
                                onClick = { open(row.id) },
                            ).heightIn(min = 48.dp).padding(start = 12.dp, top = 6.dp, bottom = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            LinkedMatterMark(1)
                            Column(Modifier.weight(1f)) {
                                Text(row.title, style = MaterialTheme.typography.titleSmall,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(row.nextAction.takeIf { it.isNotBlank() && it != row.title }?.let { "Mux AI · $it" }
                                        ?: "Talk to Mux AI",
                                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                            }
                            Icon(SettingsGlyphs.Chevron, contentDescription = null, modifier = Modifier.size(16.dp))
                        }
                        MatterDismissButton(row.title, state.canDismiss(row.id, row.revision)) {
                            state.dismiss(row.id, row.revision, scope, snackbar)
                        }
                    }
                }
            }
        }
    }
}
