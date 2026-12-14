package io.most.shared

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.launch
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

@Serializable
internal data class AnalyzerStatus(
    @SerialName("profile_id") val profile: String,
    val enabled: Boolean,
    val generation: Long,
    @SerialName("runtime_available") val runtimeAvailable: Boolean,
    val reason: String,
    @SerialName("call_limit") val callLimit: Int,
    @SerialName("calls_today") val callsToday: Int,
) {
    val label: String get() = when {
        !enabled || reason == "disabled" -> "Paused"
        reason == "incognito" -> "Paused in Incognito"
        !runtimeAvailable -> "On-device Analyzer unavailable"
        reason == "host_conditions_unknown" -> "Waiting for device readiness"
        reason == "host_ineligible" -> "Waiting for suitable device conditions"
        reason == "eligible" && callsToday >= callLimit -> "Daily call limit reached"
        reason == "eligible" -> "Ready for an eligible batch"
        reason in setOf("device_in_use", "device_asleep", "device_memory", "device_power", "device_thermal") ->
            AnalyzerWaiting(reason).label
        else -> "Waiting for Analyzer status"
    }
}

@Serializable
internal data class AnalyzerReview(
    @SerialName("item_id") val itemId: Long = 0,
    @SerialName("review_revision") val reviewRevision: String = "",
    val decision: String,
    val title: String,
    val progress: String,
    val ts: Long,
    val evidence: FollowUpEvidence,
    @SerialName("followup_id") val followUpId: Long = 0,
    val revision: Long = 0,
    @SerialName("next_action") val nextAction: String = "",
    @SerialName("tracking_link") val trackingLink: FollowUpLink? = null,
) {
    val label: String get() = when (decision) {
        "create" -> "Proposed new follow-up"
        "update" -> "Proposed update"
        "tracking_update" -> "Proposed tracking update"
        else -> "Needs review"
    }
}

internal suspend fun Api.analyzerStatus(profile: String): AnalyzerStatus =
    client.request<AnalyzerStatus>("analyzer.status", buildJsonObject { put("profile_id", profile) }).also {
        if (it.profile != profile) throw CoreError("The active profile changed")
    }

internal suspend fun Api.analyzerReviews(profile: String): List<AnalyzerReview> =
    client.request("analyzer.reviews", buildJsonObject { put("profile_id", profile) })

internal suspend fun Api.setAnalyzerEnabled(status: AnalyzerStatus, enabled: Boolean): AnalyzerStatus =
    client.request<AnalyzerStatus>("analyzer.set_enabled", buildJsonObject {
        put("profile_id", status.profile)
        put("generation", status.generation)
        put("enabled", enabled)
    }).also {
        if (it.profile != status.profile || it.enabled != enabled) throw CoreError("Couldn't verify Analyzer setting")
    }

@Composable
internal fun AnalyzerSettings(api: Api) {
    val profiles = LocalProfiles.current
    if (profiles?.loaded == false) {
        LinearProgressIndicator(Modifier.fillMaxWidth())
        return
    }
    val profile = profiles?.active ?: GlobalProfileId
    key(api, profile) { AnalyzerReadback(api, profile) }
}

@Composable
private fun AnalyzerReadback(api: Api, profile: String) {
    val scope = rememberCoroutineScope()
    var status by remember { mutableStateOf<AnalyzerStatus?>(null) }
    var statusError by remember { mutableStateOf(false) }
    var actionError by remember { mutableStateOf<String?>(null) }
    var saving by remember { mutableStateOf(false) }
    val reload = remember { Channel<Unit>(Channel.CONFLATED) }
    val active = LocalScreenActive.current
    LaunchedEffect(active, saving) {
        if (!active || saving) return@LaunchedEffect
        launch {
            api.client.events.collect { event ->
                val type = event.type()
                if (type == "analyzer.changed" || type in FollowUpAccessEvents) {
                    if (type in FollowUpAccessEvents) status = null
                    reload.trySend(Unit)
                }
            }
        }
        reload.trySend(Unit)
        reload.receiveAsFlow().collectLatest {
            status = try {
                api.analyzerStatus(profile).also { statusError = false }
            } catch (e: Exception) {
                e.rethrowCancellation()
                statusError = true
                null
            }
        }
    }
    val current = status
    SettingsHeader("Status")
    if (current != null) {
        SettingsRow(current.label)
        SettingsSwitchRow(
            "Automatic analysis",
            "Incoming messages, emails, and calendar events in this profile. Pausing clears the queue.",
            checked = current.enabled,
            enabled = active && !saving,
        ) { enabled ->
            if (active && !saving && enabled != current.enabled) {
                saving = true
                actionError = null
                scope.launch {
                    try {
                        status = api.setAnalyzerEnabled(current, enabled)
                    } catch (e: Exception) {
                        e.rethrowCancellation()
                        actionError = "Couldn't update Analyzer. Try again."
                    } finally {
                        saving = false
                        reload.trySend(Unit)
                    }
                }
            }
        }
        if (current.runtimeAvailable || current.callsToday > 0) {
            SettingsRow("Local calls today", "${current.callsToday} of ${current.callLimit}")
        }
    } else if (statusError) {
        SettingsRow("Couldn't load Analyzer status", onClick = { reload.trySend(Unit) }, value = "Retry")
    } else LinearProgressIndicator(Modifier.fillMaxWidth())

    LocalOpenAnalyzerActivity.current?.let { open ->
        SettingsRow("Mux AI Activity", "Analyzer batches and review proposals", onClick = open)
    }
    actionError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
}
