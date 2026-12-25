package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.onSubscription
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class MuxAIFreshnessInstruction(val id: Long, val revision: Long)

@Serializable
internal data class MuxAIFreshnessMatter(val id: Long, val title: String)

@Serializable
internal data class MuxAIFreshnessReview(
    val instructions: List<MuxAIFreshnessInstruction> = emptyList(),
    val matters: List<MuxAIFreshnessMatter> = emptyList(),
)

private fun affectsFreshness(event: JsonObject, profile: String): Boolean = when (event.type()) {
    "muxai.instructions.changed", "muxai.freshness.changed" ->
        (event["profile_id"] as? JsonPrimitive)?.content == profile
    FollowUpsChanged -> (event["profile_id"] as? JsonPrimitive)?.content.let { it == null || it == profile }
    "prefs.changed" -> (event["key"] as? JsonPrimitive)?.content == ActiveProfilePref
    "conversation.removed", "conversation.deleted" -> true
    else -> event.type() in FollowUpAccessEvents
}

@Composable
internal fun rememberMuxAIFreshness(api: Api, profile: String?): MuxAIFreshnessReview? {
    val accessibleProfile = if (LocalScreenActive.current && !IncognitoState.on) profile else null
    var review by remember(api, accessibleProfile, IncognitoState.revision) {
        mutableStateOf<MuxAIFreshnessReview?>(null)
    }
    LaunchedEffect(api, accessibleProfile, IncognitoState.revision) {
        if (accessibleProfile == null) return@LaunchedEffect
        api.client.events.onSubscription { emit(buildJsonObject { put("type", "core.ready") }) }
            .filter { affectsFreshness(it, accessibleProfile) }
            .collectLatest {
                review = null
                try {
                    val latest = api.client.request<MuxAIFreshnessReview>(
                        "muxai.freshness", buildJsonObject { put("profile_id", accessibleProfile) },
                    )
                    currentCoroutineContext().ensureActive()
                    review = latest
                } catch (e: Exception) {
                    e.rethrowCancellation()
                }
            }
    }
    return review
}
