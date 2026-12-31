package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class ReactionRoster(
    val key: String,
    val count: Int,
    val shortcode: String = "",
    val people: List<ReactionPerson> = emptyList(),
    val namesUnavailable: Boolean = false,
)

@Serializable
internal data class ReactionPerson(val name: String, val avatar: String = "", val fromMe: Boolean = false) {
    /** Only already-saved avatar blobs belong in the roster. */
    fun localAvatar(): String {
        val hash = avatar.removePrefix("mxc://most.local/")
        return avatar.takeIf { hash.length == 64 && hash.all { it in '0'..'9' || it in 'a'..'f' } && hash != avatar }.orEmpty()
    }
}

@Composable
internal fun reactionRosterProfile(): String? {
    LocalFloatingMuxAI.current?.profileId?.let { return it }
    val profiles = LocalProfiles.current
    return if (profiles?.loaded == false) null else profiles?.scopeId ?: EverythingProfileId
}

@OptIn(ExperimentalFoundationApi::class)
internal fun Modifier.reactionChipActions(onRoster: () -> Unit, onToggle: (() -> Unit)?): Modifier =
    messageContextClick(onRoster).combinedClickable(
        onClickLabel = if (onToggle == null) "View reactions" else "Toggle reaction",
        onLongClickLabel = "View reactions",
        onLongClick = onRoster,
        onClick = onToggle ?: onRoster,
    )

private suspend fun Api.reactionRoster(conversationId: Long, profileId: String, itemIds: List<Long>): List<ReactionRoster> =
    client.request("channel.reactions", buildJsonObject {
        put("conversation_id", conversationId)
        put("profile_id", profileId)
        put("item_ids", JsonArray(itemIds.map { JsonPrimitive(it) }))
    })

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ReactionRosterSheet(api: Api, conversationId: Long, itemIds: List<Long>, profileId: String, initialKey: String,
    github: Boolean = false, onClose: () -> Unit) {
    val requests = remember(api, conversationId, itemIds, profileId) { Channel<Unit>(Channel.CONFLATED) }
    var buckets by remember(requests) { mutableStateOf<List<ReactionRoster>?>(null) }
    var failed by remember(requests) { mutableStateOf(false) }
    var selected by remember(requests, initialKey) { mutableStateOf(initialKey) }
    var accessRevision by remember(requests) { mutableStateOf(0) }
    LaunchedEffect(requests) {
        launch {
            api.client.events.collect {
                when (it.type()) {
                    "item.changed" -> if (it.long("conversation_id") == conversationId) requests.trySend(Unit)
                    "conversation.deleted", "conversation.removed" -> if (it.long("conversation_id") == conversationId) {
                        accessRevision++
                        buckets = null
                        requests.trySend(Unit)
                    }
                    "profiles.changed", "account.changed", "core.ready" -> {
                        accessRevision++
                        buckets = null
                        requests.trySend(Unit)
                    }
                }
            }
        }
        requests.trySend(Unit)
        requests.receiveAsFlow().collect {
            failed = false
            val revision = accessRevision
            try {
                val current = api.reactionRoster(conversationId, profileId, itemIds)
                if (revision != accessRevision) return@collect
                buckets = current
                if (current.none { it.key == selected }) selected = ""
            } catch (e: Exception) {
                e.rethrowCancellation()
                buckets = null
                failed = true
            }
        }
    }

    ModalBottomSheet(onDismissRequest = onClose, sheetMaxWidth = 480.dp) {
        ReactionRosterContent(api, buckets, failed, selected, github, onSelect = { selected = it },
            onRetry = { requests.trySend(Unit) })
    }
}

@Composable
internal fun ReactionRosterContent(api: Api, buckets: List<ReactionRoster>?, failed: Boolean, selected: String,
    github: Boolean, onSelect: (String) -> Unit, onRetry: () -> Unit) {
    Column(
        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text("Reactions", style = MaterialTheme.typography.titleLarge)
        when {
            failed -> {
                Text("Couldn't load reactions for this message.", color = MaterialTheme.colorScheme.error)
                TextButton(onClick = onRetry) { Text("Try again") }
            }
            buckets == null -> ChatHistoryProgress()
            buckets.isEmpty() -> Text("No confirmed reactions.")
            else -> {
                if (buckets.size > 1) LazyRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    item {
                        FilterChip(selected = selected.isEmpty(), onClick = { onSelect("") }, label = { Text("All") })
                    }
                    items(buckets, key = ReactionRoster::key) { bucket ->
                        FilterChip(selected = selected == bucket.key, onClick = { onSelect(bucket.key) },
                            leadingIcon = { RosterGlyph(api, bucket, github) }, label = { Text(bucket.count.toString()) })
                    }
                }
                val visible = if (selected.isEmpty()) buckets else buckets.filter { it.key == selected }
                LazyColumn(Modifier.heightIn(max = 360.dp)) {
                    for (bucket in visible) {
                        item {
                            ListItem(
                                leadingContent = { RosterGlyph(api, bucket, github) },
                                headlineContent = { Text(if (bucket.count == 1) "1 reaction" else "${bucket.count} reactions") },
                            )
                        }
                        items(bucket.people) { person ->
                            ListItem(
                                leadingContent = { Avatar(person.name, "", person.localAvatar(), api, size = 30) },
                                headlineContent = { Text(person.name) },
                            )
                        }
                        if (bucket.namesUnavailable) item {
                            Text(if (bucket.people.isEmpty()) "Only the reaction count is available." else "Some names are unavailable.",
                                Modifier.padding(start = 16.dp, bottom = 10.dp),
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                style = MaterialTheme.typography.bodySmall)
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun RosterGlyph(api: Api, bucket: ReactionRoster, github: Boolean) {
    val display = if (github) GitHubReactions.firstOrNull { it.first == bucket.key }?.second ?: bucket.key else bucket.key
    ReactionGlyph(api, display, bucket.shortcode)
}
