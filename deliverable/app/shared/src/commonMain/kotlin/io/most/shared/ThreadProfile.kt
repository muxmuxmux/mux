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
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private data class ThreadProfileData(
    val conversation: Conversation,
    val people: List<AvatarMember>,
    val device: NearbyContactProfile?,
)

@Serializable
private data class NearbyContactProfile(
    @SerialName("identity_id") val identityId: Long,
    @SerialName("person_id") val personId: Long,
    val name: String,
    @SerialName("device_type") val deviceType: String = "",
    val fingerprint: String,
    @SerialName("marked_self") val markedSelf: Boolean,
)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ThreadProfileScreen(
    api: Api, conversationId: Long, title: String, onBack: () -> Unit, onOpenPerson: (Long) -> Unit,
    onVerifyLocalSend: (Long, String) -> Unit,
) {
    val profileId = LocalProfiles.current?.scopeId ?: EverythingProfileId
    val active = LocalScreenActive.current
    var refresh by remember(api, conversationId, profileId) { mutableStateOf(0) }
    val result = key(api, conversationId, profileId) {
        val loaded by produceState<Result<ThreadProfileData>?>(null, active, refresh) {
            suspend fun load() {
                value = try {
                    val conversation = api.conversation(conversationId, profileId)
                        ?.takeIf { it.hasThreadProfile() } ?: error("Conversation unavailable")
                    val params = buildJsonObject {
                        put("conversation_id", conversationId)
                        put("profile_id", profileId)
                    }
                    val device = if (conversation.isNearbyDeviceThread()) {
                        api.client.request<NearbyContactProfile?>("nearby.contact_profile", params)
                    } else null
                    val people = if (device != null || conversation.isKdeConnectThread()) emptyList()
                        else api.client.request<List<AvatarMember>>("conversation.participants", params)
                    Result.success(ThreadProfileData(conversation, people, device))
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    Result.failure(e)
                }
            }
            if (active) {
                load()
                api.client.events.collect { event ->
                    val type = event.type()
                    if (type in setOf("people.changed", "person.avatars_changed", "profiles.changed") ||
                        (type in setOf("item.added", "item.changed", "localsend.verification_changed") &&
                            event.long("conversation_id") == conversationId) ||
                        (type == "kdeconnect.state" && value?.getOrNull()?.conversation?.isKdeConnectThread() == true)) load()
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
        val heading = data.device?.name.orEmpty().takeIf { conversation.isKdeConnectThread() && it.isNotBlank() }
            ?: conversation.title.ifBlank { title }
        val networks = listOf(conversation.network)
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            item {
                Column(Modifier.fillMaxWidth().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    when {
                        conversation.isGitHubThread() ->
                            GitHubThreadPicture(heading, conversation.avatar, conversation.avatarMembers, api, size = 84, networks = networks)
                        conversation.isNearbyDeviceThread() -> Avatar(heading, conversation.network, conversation.avatar, api, size = 84)
                        else -> EmailThreadPicture(heading, conversation.avatarMembers, api, size = 84, networks = networks)
                    }
                    Text(heading, style = MaterialTheme.typography.headlineSmall)
                    Text(networkLabel(conversation.network), style = MaterialTheme.typography.bodySmall)
                }
                if (active && conversation.isLocalSendThread()) {
                    LocalSendVerificationAction { onVerifyLocalSend(conversation.id, profileId) }
                }
                if (data.device != null) {
                    NearbyContactDetails(api, conversation.id, profileId, data.device, active, onOpenPerson) { refresh++ }
                } else if (conversation.isKdeConnectThread()) {
                    Text("Pair with this device to see its profile.",
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                }
                if (data.device == null && !conversation.isKdeConnectThread()) {
                    HorizontalDivider()
                    SectionLabel("Participants")
                    if (data.people.isEmpty()) {
                        Text("No participants found", modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                    }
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

@Composable
private fun NearbyContactDetails(
    api: Api,
    conversationId: Long,
    profileId: String,
    device: NearbyContactProfile,
    active: Boolean,
    onOpenPerson: (Long) -> Unit,
    onChanged: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var saving by remember(api, conversationId, profileId, device.identityId) { mutableStateOf(false) }
    var error by remember(api, conversationId, profileId, device.identityId) { mutableStateOf<String?>(null) }
    Column(Modifier.padding(horizontal = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (device.deviceType.isNotBlank()) {
            Text("Device type", style = MaterialTheme.typography.labelMedium)
            Text(device.deviceType.replaceFirstChar { it.uppercaseChar() })
        }
        Text("Certificate fingerprint", style = MaterialTheme.typography.labelMedium)
        SelectionContainer { Text(device.fingerprint) }
        if (device.personId > 0) {
            TextButton(onClick = { onOpenPerson(device.personId) }) { Text(if (device.markedSelf) "Open my profile" else "Open contact profile") }
        }
        TextButton(enabled = active && !saving, onClick = {
            saving = true
            error = null
            scope.launch {
                try {
                    GraphNetworkPrefetch.clear()
                    api.client.call("nearby.contact_self", buildJsonObject {
                        put("conversation_id", conversationId)
                        put("profile_id", profileId)
                        put("identity_id", device.identityId)
                        put("mine", !device.markedSelf)
                    })
                    onChanged()
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    error = e.message ?: "Could not update the device's owner"
                } finally {
                    saving = false
                }
            }
        }) { Text(if (device.markedSelf) "This isn't me" else "This is me") }
        error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
    }
}
