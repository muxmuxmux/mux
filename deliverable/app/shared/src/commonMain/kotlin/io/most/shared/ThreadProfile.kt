package io.most.shared

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private data class ThreadProfileData(val conversation: Conversation, val people: List<AvatarMember>)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ThreadProfileScreen(
    api: Api, conversationId: Long, title: String, onBack: () -> Unit, onOpenPerson: (Long) -> Unit,
    onVerifyLocalSend: (Long, String) -> Unit,
) {
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    val active = LocalScreenActive.current
    val result = key(api, conversationId, profileId) {
        val loaded by produceState<Result<ThreadProfileData>?>(null, active) {
            suspend fun load() {
                value = try {
                    val conversation = api.conversation(conversationId, profileId)
                        ?.takeIf { it.hasThreadProfile() } ?: error("Conversation unavailable")
                    val people = api.client.request<List<AvatarMember>>("conversation.participants", buildJsonObject {
                        put("conversation_id", conversationId)
                        put("profile_id", profileId)
                    })
                    Result.success(ThreadProfileData(conversation, people))
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    Result.failure(e)
                }
            }
            if (active) {
                load()
                api.client.events.collect { event ->
                    if (event.type() in setOf("people.changed", "person.avatars_changed", "profiles.changed") ||
                        (event.type() in setOf("item.added", "item.changed") && event.long("conversation_id") == conversationId)) load()
                }
            }
        }
        loaded
    }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Conversation profile") }, navigationIcon = { BackIconButton(onBack) })
    }) { padding ->
        val data = result?.getOrNull()
        if (data == null) {
            Text(if (result == null) "Loading…" else "Conversation unavailable",
                modifier = Modifier.padding(padding).padding(16.dp))
            return@Scaffold
        }
        val conversation = data.conversation
        val heading = conversation.title.ifBlank { title }
        val networks = listOf(conversation.network)
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            item {
                Column(Modifier.fillMaxWidth().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    when {
                        conversation.isGitHubThread() ->
                            GitHubThreadPicture(heading, conversation.avatar, conversation.avatarMembers, api, size = 84, networks = networks)
                        conversation.isLocalSendThread() -> Avatar(heading, conversation.network, conversation.avatar, api, size = 84)
                        else -> EmailThreadPicture(heading, conversation.avatarMembers, api, size = 84, networks = networks)
                    }
                    Text(heading, style = MaterialTheme.typography.headlineSmall)
                    Text(networkLabel(conversation.network), style = MaterialTheme.typography.bodySmall)
                }
                if (active && conversation.isLocalSendThread()) {
                    LocalSendVerificationAction { onVerifyLocalSend(conversation.id, profileId) }
                }
                HorizontalDivider()
                SectionLabel("Participants")
                if (data.people.isEmpty()) {
                    Text("No participants found", modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                }
            }
            items(data.people, key = { it.personId }) { person ->
                Row(
                    Modifier.fillMaxWidth().clickable(enabled = person.personId > 0, onClickLabel = "Open contact profile") {
                        onOpenPerson(person.personId)
                    }.padding(horizontal = 16.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    Avatar(person.name, "", person.avatar, api, size = 40)
                    Text(person.name.ifBlank { "Unknown participant" }, style = MaterialTheme.typography.bodyLarge)
                }
            }
        }
    }
}
