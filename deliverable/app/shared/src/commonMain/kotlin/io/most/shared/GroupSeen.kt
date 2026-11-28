package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class GroupReadPosition(
    val conversationId: Long,
    val itemId: Long,
    val identityId: Long,
    val network: String = "",
    val name: String = "",
    val avatar: String = "",
) {
    val label: String get() = name.ifBlank { "Group member" }
}

private suspend fun Api.groupReadPositions(
    conversationId: Long,
    exact: Boolean,
    profileId: String?,
    networks: List<String>,
    accountIds: List<String>,
): List<GroupReadPosition> = client.request("group.seen", buildJsonObject {
    put("conversation_id", conversationId)
    put("exact", exact)
    profileId?.let { put("profile_id", it) }
    putQuery(TimelineQuery(networks = networks, accountIds = accountIds))
})

/** Refresh one position snapshot separately from the message pages retained during scrollback. */
@Composable
internal fun rememberGroupReadPositions(
    api: Api,
    conversationId: Long,
    sourceIds: Set<Long>,
    exact: Boolean,
    enabled: Boolean,
    networks: List<String> = emptyList(),
    accountIds: List<String> = emptyList(),
): Map<Long, List<GroupReadPosition>> {
    val profiles = LocalProfiles.current
    val profileId = profiles?.scopeId
    val ready = profiles?.loaded != false
    val active = LocalScreenActive.current
    var positions by remember(api, conversationId, exact, profileId, networks, accountIds, enabled, ready) {
        mutableStateOf<List<GroupReadPosition>>(emptyList())
    }
    LaunchedEffect(api, conversationId, sourceIds, exact, profileId, networks, accountIds, enabled, ready, active) {
        if (!enabled || !ready || !active) return@LaunchedEffect
        val refresh = Channel<Unit>(Channel.CONFLATED)
        launch {
            api.client.events.collect { event ->
                when (event.type()) {
                    "group.seen_changed", "conversation.changed", "item.changed" -> {
                        val id = event.long("conversation_id") ?: (event["conversation"] as? JsonObject)?.long("id")
                        if (id != null && (id == conversationId || id in sourceIds)) refresh.trySend(Unit)
                    }
                    "person.avatars_changed", "account.removed", "profiles.changed", "core.ready" -> refresh.trySend(Unit)
                }
            }
        }
        refresh.trySend(Unit)
        for (ignored in refresh) {
            positions = try {
                api.groupReadPositions(conversationId, exact, profileId, networks, accountIds)
            } catch (error: Exception) {
                error.rethrowCancellation()
                emptyList()
            }
            delay(250)
        }
    }
    return remember(positions) { positions.groupBy { it.itemId } }
}

@Composable
internal fun SeenAvatarRow(api: Api, readers: List<GroupReadPosition>, mine: Boolean) {
    if (readers.isEmpty()) return
    var showReaders by remember { mutableStateOf(false) }
    val preview = readers.take(5)
    val overflow = readers.size - preview.size
    val description = if (overflow == 0) "Seen by " + preview.joinToString { it.label } else "Seen by ${readers.size} people"
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 4.dp),
        horizontalArrangement = if (mine) Arrangement.End else Arrangement.Start,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            Modifier.clickable(role = Role.Button, onClick = { showReaders = true })
                .semantics { contentDescription = description }
                .padding(horizontal = 4.dp, vertical = 2.dp),
            horizontalArrangement = Arrangement.spacedBy(3.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            for (reader in preview) Avatar(reader.label, reader.network, reader.avatar, api, size = 20)
            if (overflow > 0) Text("+$overflow", style = MaterialTheme.typography.labelSmall, modifier = Modifier.padding(horizontal = 2.dp))
        }
    }
    if (showReaders) AlertDialog(
        onDismissRequest = { showReaders = false },
        title = { Text("Seen by") },
        text = {
            LazyColumn(Modifier.heightIn(max = 320.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                items(readers, key = { it.identityId }) { reader ->
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                        Avatar(reader.label, reader.network, reader.avatar, api, size = 28)
                        Text(reader.label)
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = { showReaders = false }) { Text("Done") } },
    )
}
