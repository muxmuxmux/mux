package io.most.shared

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.ui.text.style.TextOverflow
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
private data class ProfileAbout(val text: String = "")

@Composable
internal fun ProfileAboutLine(api: Api, personId: Long = 0, conversationId: Long = 0) {
    key(api, personId, conversationId) {
        val about by produceState("") {
            suspend fun refresh() {
                try {
                    value = api.client.request<ProfileAbout>("person.profile_about", buildJsonObject {
                        if (personId != 0L) put("person_id", personId)
                        if (conversationId != 0L) put("conversation_id", conversationId)
                    }).text
                } catch (e: Exception) { e.rethrowCancellation() }
            }
            refresh()
            api.client.events.collect { if (it.type() == "profile.about.changed") refresh() }
        }
        if (about.isNotBlank()) Text(about, style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}
