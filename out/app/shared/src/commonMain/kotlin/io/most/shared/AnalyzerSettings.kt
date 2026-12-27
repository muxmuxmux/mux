package io.most.shared

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
    @SerialName("provider_label") val providerLabel: String = "",
    @SerialName("provider_model") val providerModel: String = "",
    @SerialName("provider_approval") val providerApproval: String = "",
    @SerialName("provider_local") val providerLocal: Boolean = false,
    val running: Boolean = false,
    @SerialName("can_run_now") val canRunNow: Boolean = false,
    val pending: Int = 0,
    @SerialName("waiting_reason") val waitingReason: String = "",
) {
    val providerDisplay: String get() = listOf(providerLabel, providerModel).filter { it.isNotBlank() }.joinToString(" · ")

    val label: String get() = when {
        reason == "incognito" -> "Paused in Incognito"
        providerApproval.isEmpty() -> "Choose a provider and model in Mux AI settings"
        reason == "provider_approval_required" -> "Approve the selected Mux AI provider to resume"
        !enabled || reason == "disabled" -> "Paused"
        running -> "Processing incoming items"
        reason == "runtime_unavailable" -> "The selected provider is unavailable"
        reason == "host_conditions_unknown" -> "Waiting for device readiness"
        reason == "host_ineligible" -> "Waiting for suitable device conditions"
        reason == "eligible" && callLimit > 0 && callsToday >= callLimit -> "Daily call limit reached"
        reason == "eligible" && waitingReason.isEmpty() -> "Ready for incoming items"
        else -> incomingWaitingLabel(waitingReason.ifBlank { reason })
    }
}

private fun incomingWaitingLabel(reason: String): String = when (reason) {
    "disabled" -> "Paused"
    "runtime_unavailable" -> "The selected provider is unavailable"
    "provider_unselected" -> "Choose a provider and model in Mux AI settings"
    "provider_approval_required" -> "Approve the selected Mux AI provider to resume"
    "provider_read_blocked" -> "Mux AI read access is blocked"
    "background_off" -> "Background AI is off"
    "provider_tools_unavailable" -> "The selected provider does not support incoming tools"
    "incognito" -> "Paused in Incognito"
    "host_conditions_unknown" -> "Waiting for device readiness"
    "host_ineligible" -> "Waiting for suitable device conditions"
    "device_in_use" -> "Waiting for the device to be idle"
    "device_asleep" -> "Waiting for the device to wake"
    "device_offline" -> "Waiting for a network connection"
    "device_memory" -> "Waiting for more available memory"
    "device_power" -> "Waiting for sufficient battery or charging"
    "device_thermal" -> "Waiting for the device to cool"
    "recent_run" -> "Background processing just ran"
    "queue_empty" -> "Waiting for new messages"
    "running" -> "Background processing is already running"
    "started" -> "Processing requested"
    "debouncing" -> "Waiting for the next batch window"
    "daily_budget" -> "Daily call limit reached"
    "provider_daily_tokens" -> "The provider's daily background token budget is used"
    "provider_backoff" -> "Waiting to retry the selected provider"
    "eligible", "ready" -> "Waiting for the next eligible opportunity"
    else -> "Waiting for background processing status"
}

@Serializable
private data class IncomingRunRequest(val reason: String = "")

internal suspend fun Api.analyzerStatus(profile: String): AnalyzerStatus =
    client.request<AnalyzerStatus>("muxai.incoming.status", buildJsonObject { put("profile_id", profile) }).also {
        if (it.profile != profile) throw CoreError("The active profile changed")
    }

internal suspend fun Api.setAnalyzerEnabled(status: AnalyzerStatus, enabled: Boolean): AnalyzerStatus =
    client.request<AnalyzerStatus>("muxai.incoming.set_enabled", buildJsonObject {
        put("profile_id", status.profile)
        put("generation", status.generation)
        put("enabled", enabled)
        if (enabled) put("provider_approval", status.providerApproval)
    }).also {
        if (it.profile != status.profile || it.enabled != enabled) throw CoreError("Couldn't verify the background processing setting")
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
    var requesting by remember { mutableStateOf(false) }
    var runStatus by remember { mutableStateOf<String?>(null) }
    var accessEpoch by remember { mutableLongStateOf(0) }
    var approval by remember { mutableStateOf<AnalyzerStatus?>(null) }
    val reload = remember { Channel<Unit>(Channel.CONFLATED) }
    val active = LocalScreenActive.current
    fun change(setting: AnalyzerStatus, enabled: Boolean) {
        saving = true
        actionError = null
        scope.launch {
            try {
                status = api.setAnalyzerEnabled(setting, enabled)
            } catch (e: Exception) {
                e.rethrowCancellation()
                actionError = "Couldn't update background processing. Check the selected provider and try again."
            } finally {
                saving = false
                reload.trySend(Unit)
            }
        }
    }
    LaunchedEffect(active, saving) {
        if (!active || saving) return@LaunchedEffect
        launch {
            api.client.events.collect { event ->
                val type = event.type()
                if (type == "analyzer.changed" || type == "muxai.incoming.changed" || type in FollowUpAccessEvents) {
                    if (type in FollowUpAccessEvents) {
                        status = null
                        approval = null
                        runStatus = null
                        accessEpoch++
                    }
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
        if (current.providerDisplay.isNotEmpty()) SettingsRow("Mux AI provider", current.providerDisplay)
        SettingsSwitchRow(
            "Background processing",
            "Incoming messages, emails, and calendar events in this profile. Pausing clears the queue.",
            checked = current.enabled,
            enabled = active && !saving && (current.enabled || current.providerApproval.isNotEmpty()),
        ) { enabled ->
            if (active && !saving && enabled != current.enabled) {
                if (enabled) approval = current else change(current, false)
            }
        }
        if (current.pending > 0) SettingsRow("Incoming items waiting", current.pending.toString())
        TextButton(enabled = active && !requesting && !saving && !IncognitoState.on && current.canRunNow, onClick = {
            if (!active || requesting || saving || IncognitoState.on) return@TextButton
            requesting = true
            val epoch = accessEpoch
            scope.launch {
                try {
                    val reply = api.client.request<IncomingRunRequest>("muxai.incoming.run_now", followUpParams(profile) {})
                    if (epoch == accessEpoch && !IncognitoState.on) runStatus = incomingWaitingLabel(reply.reason)
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    if (epoch == accessEpoch && !IncognitoState.on) runStatus = "Couldn't request background processing"
                } finally {
                    requesting = false
                    reload.trySend(Unit)
                }
            }
        }) { Text("Run now") }
        runStatus?.let { Text(it, style = MaterialTheme.typography.bodySmall) }
        if (current.runtimeAvailable || current.callsToday > 0) {
            val dailyUsage = if (current.callLimit > 0) "${current.callsToday} of ${current.callLimit}" else current.callsToday.toString()
            SettingsRow("Background calls today", dailyUsage)
        }
    } else if (statusError) {
        SettingsRow("Couldn't load background processing status", onClick = { reload.trySend(Unit) }, value = "Retry")
    } else LinearProgressIndicator(Modifier.fillMaxWidth())

    approval?.takeIf { active && !saving && current?.providerApproval == it.providerApproval }?.let { setting ->
        AlertDialog(
            onDismissRequest = { approval = null },
            title = { Text("Enable background processing for this profile?") },
            text = {
                Text(if (setting.providerLocal) {
                    "${setting.providerDisplay} will process eligible incoming excerpts and relevant Matter details on this device. Actions that require approval appear in Mux AI chat."
                } else {
                    "Mux will send eligible excerpts from messages, emails, and Calendar updates and relevant Matter details to ${setting.providerDisplay}. Actions that require approval appear in Mux AI chat."
                })
            },
            confirmButton = {
                TextButton(onClick = {
                    approval = null
                    change(setting, true)
                }) { Text("Enable background processing") }
            },
            dismissButton = { TextButton(onClick = { approval = null }) { Text("Cancel") } },
        )
    }

    actionError?.let { Text(it, color = MaterialTheme.colorScheme.error) }
}
