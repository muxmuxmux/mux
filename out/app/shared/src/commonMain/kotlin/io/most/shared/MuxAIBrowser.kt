package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put

internal suspend fun Api.stopPublicBrowser(profile: String, turn: String) {
    client.call("muxai.browser_public_stop", buildJsonObject {
        put("profile_id", profile)
        put("turn_id", turn)
    })
}

@Composable
internal fun BindMuxAIBrowser(api: Api, profiles: ProfileState, workspace: BrowserWorkspace, screenVisible: () -> Boolean) {
    val visible by rememberUpdatedState(screenVisible)
    val muxForeground by FloatingMuxAIPage.foreground.collectAsState()
    LaunchedEffect(api, workspace, profiles) {
        fun current() = FloatingMuxAIPage.foreground.value && profiles.loaded && !IncognitoState.on
        val profile = profiles.active
        val switches = profiles.switches
        var finishedTurn: String? = null
        suspend fun setAccess(enabled: Boolean, revision: Long) {
            api.client.call("muxai.browser_access", buildJsonObject {
                put("profile_id", profile)
                put("enabled", enabled)
                put("revision", revision)
            })
        }
        launch {
            var registered: Long? = null
            snapshotFlow { (muxForeground && profiles.loaded && !IncognitoState.on) to workspace.sharingRevision }
                .collect { (foreground, revision) ->
                    if (!foreground) workspace.stopSharing()
                    val requested = revision.takeIf { foreground && workspace.sharing }
                    if (registered == requested) return@collect
                    try {
                        setAccess(requested != null, revision)
                        registered = requested
                        if (requested != null && current()) workspace.acknowledgeSharing(requested)
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        if (workspace.sharingRevision == revision) workspace.sharingUnavailable()
                    }
                }
        }
        launch {
            snapshotFlow { workspace.sharedTab?.page }.collect {
                workspace.refreshSharedPage(refreshEngine = false)
            }
        }
        launch {
            snapshotFlow {
                workspace.sharedTab?.takeIf { workspace.workingTurn != null && (!visible() || workspace.selected != it) }
            }.collectLatest { tab ->
                if (tab == null) return@collectLatest
                while (workspace.sharedTab == tab && workspace.workingTurn != null && current()) {
                    workspace.refreshSharedPage(refreshEngine = true)
                    delay(350)
                }
            }
        }
        api.client.events.collect { event ->
            val turnId = (event["turn_id"] as? JsonPrimitive)?.content ?: return@collect
            val endedMatterTurn = event.type() == "followups.turn.stage" && event["profile_id"] == JsonPrimitive(profile) &&
                when ((event["state"] as? JsonPrimitive)?.content) {
                    "completed", "cancelled", "failed", "capped" -> true
                    else -> false
                }
            if (event.type() == "muxai.turn" || endedMatterTurn) {
                finishedTurn = turnId
                workspace.finishTurn(turnId)
                return@collect
            }
            if (event.type() == "muxai.browser_public_page") {
                if (current() && profiles.active == profile && profiles.switches == switches &&
                    event["profile_id"] == JsonPrimitive(profile) && turnId != finishedTurn) {
                    event["page"]?.let { data ->
                        runCatching { MostJson.decodeFromJsonElement(BrowserPublicPage.serializer(), data) }.getOrNull()
                            ?.let { workspace.showPublicPage(turnId, it) }
                    }
                }
                return@collect
            }
            if (event.type() != "muxai.browser_request" || event["profile_id"] != JsonPrimitive(profile)) return@collect
            val request = (event["request_id"] as? JsonPrimitive)?.content ?: return@collect
            fun available() = current() && workspace.sharingReady && turnId != finishedTurn &&
                profiles.active == profile && profiles.switches == switches
            if (!available()) return@collect
            val id = buildJsonObject { put("request_id", request); put("profile_id", profile) }
            launch {
                try {
                    val command = api.client.request<BrowserCommand?>("muxai.browser_take", id) ?: return@launch
                    val result = try {
                        withTimeoutOrNull(4_500) { workspace.execute(command, turnId, ::available) }
                            ?: BrowserCommandResult("page_unavailable")
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        BrowserCommandResult("unavailable")
                    }
                    api.client.call("muxai.browser_complete", buildJsonObject {
                        id.forEach { (key, value) -> put(key, value) }
                        put("result", MostJson.encodeToJsonElement(result))
                    })
                } catch (e: Exception) {
                    e.rethrowCancellation()
                }
            }
        }
    }
}
