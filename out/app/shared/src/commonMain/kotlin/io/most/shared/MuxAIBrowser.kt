package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.put

@Composable
internal fun BindMuxAIBrowser(api: Api, profiles: ProfileState, workspace: BrowserWorkspace, screenVisible: () -> Boolean) {
    val visible by rememberUpdatedState(screenVisible)
    val muxForeground by FloatingMuxAIPage.foreground.collectAsState()
    LaunchedEffect(api, workspace, profiles) {
        fun current() = FloatingMuxAIPage.foreground.value && visible() && profiles.loaded && !IncognitoState.on
        val profile = profiles.active
        val switches = profiles.switches
        suspend fun setAccess(enabled: Boolean, revision: Long) {
            api.client.call("muxai.browser_access", buildJsonObject {
                put("profile_id", profile)
                put("enabled", enabled)
                put("revision", revision)
            })
        }
        launch {
            var registered: Long? = null
            snapshotFlow { (muxForeground && visible() && profiles.loaded && !IncognitoState.on) to workspace.sharingRevision }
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
        api.client.events.collect { event ->
            if (event.type() != "muxai.browser_request" || event["profile_id"] != JsonPrimitive(profile)) return@collect
            val request = (event["request_id"] as? JsonPrimitive)?.content ?: return@collect
            fun available() = current() && workspace.sharingReady && profiles.active == profile && profiles.switches == switches
            if (!available()) return@collect
            val id = buildJsonObject { put("request_id", request); put("profile_id", profile) }
            try {
                val command = api.client.request<BrowserCommand?>("muxai.browser_take", id) ?: return@collect
                val result = try {
                    workspace.execute(command, ::available)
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
