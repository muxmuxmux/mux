package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal data class MuxAIAppNavigation(val conversation: Long, val profile: String, val turn: String) {
    companion object {
        fun from(event: JsonObject, chat: MuxAIChatState, profile: String): MuxAIAppNavigation? {
            if (event.type() != "muxai.navigation" || event["profile_id"] != JsonPrimitive(profile)) return null
            val conversation = event.long("conversation_id") ?: return null
            val turn = (event["turn_id"] as? JsonPrimitive)?.content.orEmpty()
            if (conversation <= 0 || conversation != chat.conversationId || turn.isEmpty() || chat.lastTurn != turn) return null
            return MuxAIAppNavigation(conversation, profile, turn)
        }
    }
}

@Serializable
internal data class MuxAIAppDestination(
    val kind: String,
    val id: Long = 0,
    val title: String = "",
) {
    fun screen(): Screen? = when (kind) {
        "conversation" -> if (id > 0) Screen.Channel(id, title) else null
        "person" -> if (id > 0) Screen.Profile(id) else null
        "map" -> if (id == 0L) Screen.GraphMap() else null
        else -> null
    }
}

internal fun applyMuxAIAppNavigation(
    request: MuxAIAppNavigation, destination: Screen, stack: BackStack, floating: FloatingMuxAIState,
) {
    if ((stack.top.screen as? Screen.Channel)?.conversationId == request.conversation && !floating.expanded) {
        stack.replace(destination)
        floating.openFromNavigation(request.conversation)
    } else if (floating.expanded && stack.top.screen != destination) {
        stack.push(destination)
    }
}

@Composable
internal fun BindMuxAIAppNavigation(api: Api, profiles: ProfileState, stack: BackStack, chat: MuxAIChatState, floating: FloatingMuxAIState) {
    LaunchedEffect(floating, profiles.active, profiles.switches, IncognitoState.on) {
        if (floating.navigationConversation != null) floating.collapse()
    }
    LaunchedEffect(api, chat, floating, profiles, stack) {
        api.client.events.collect { event ->
            val profile = profiles.active
            chat.receive(event, profile)
            if (!profiles.loaded || IncognitoState.on || !FloatingMuxAIPage.foreground.value) return@collect
            val request = MuxAIAppNavigation.from(event, chat, profile) ?: return@collect
            val top = stack.top
            val expanded = floating.expanded
            if (!expanded && (top.screen as? Screen.Channel)?.conversationId != request.conversation) return@collect
            val switches = profiles.switches
            val privacy = IncognitoState.revision
            launch {
                val response = try {
                    api.client.request<MuxAIAppDestination?>("muxai.take_navigation", buildJsonObject {
                        put("conversation_id", request.conversation)
                        put("profile_id", request.profile)
                        put("turn_id", request.turn)
                    })
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    null
                }
                val screen = response?.screen() ?: return@launch
                if (!profiles.loaded || profiles.active != profile || profiles.switches != switches ||
                    IncognitoState.on || IncognitoState.revision != privacy || !FloatingMuxAIPage.foreground.value ||
                    stack.top.id != top.id || floating.expanded != expanded || chat.lastTurn != request.turn) return@launch
                applyMuxAIAppNavigation(request, screen, stack, floating)
            }
        }
    }
}
