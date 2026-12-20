package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
private data class ForumTopic(val id: Long, val title: String)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TelegramForumTopics(api: Api, channel: Conversation, profileId: String?, onOpen: (Long) -> Unit) {
    var expanded by remember(channel.id, profileId) { mutableStateOf(false) }
    val topics by produceState<List<ForumTopic>>(emptyList(), api, channel.id, profileId, expanded) {
        suspend fun read() {
            value = try {
                api.client.request("channel.telegram_topics", buildJsonObject {
                    put("conversation_id", channel.id)
                    profileId?.let { put("profile_id", it) }
                })
            } catch (e: Exception) {
                e.rethrowCancellation()
                emptyList()
            }
        }
        read()
        api.client.events.collect {
            when (it.type()) {
                "account.changed", "profiles.changed", "conversation.deleted", "conversation.removed" -> read()
            }
        }
    }
    if (topics.size < 2) return
    TextButton(onClick = { expanded = true }, modifier = Modifier.padding(start = 8.dp)) {
        Text("Topics", style = MaterialTheme.typography.labelLarge)
    }
    if (expanded) {
        ModalBottomSheet(onDismissRequest = { expanded = false }) {
            Text("Topics", Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.titleLarge)
            LazyColumn(Modifier.fillMaxHeight(.64f)) {
                items(topics, key = ForumTopic::id) { topic ->
                    val current = topic.id == channel.id
                    ListItem(
                        headlineContent = { Text(topic.title.ifBlank { "Telegram topic" }) },
                        supportingContent = { if (current) Text("Current topic") },
                        modifier = Modifier.clickable(enabled = !current) {
                            expanded = false
                            onOpen(topic.id)
                        },
                    )
                }
            }
        }
    }
}
