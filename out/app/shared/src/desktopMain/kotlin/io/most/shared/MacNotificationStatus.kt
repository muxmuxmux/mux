package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalWindowInfo
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull

@Composable
actual fun NotificationPermissionRows(api: Api) {
    val focused = LocalWindowInfo.current.isWindowFocused
    val scope = rememberCoroutineScope()
    var status by remember(api) { mutableStateOf<MacNotificationStatus?>(null) }
    var refresh by remember(api) { mutableIntStateOf(0) }
    var busy by remember(api) { mutableStateOf(false) }
    var actionError by remember(api) { mutableStateOf<String?>(null) }
    LaunchedEffect(api, focused, refresh) {
        if (!focused) return@LaunchedEffect
        do {
            val read = try {
                withContext(Dispatchers.IO) { MacNotificationStatus.read(MacNotificationWindow.status()) }
            } catch (error: Exception) {
                error.rethrowCancellation()
                MacNotificationStatus.Unknown
            }
            status = read
            if (read.requesting) delay(750)
        } while (read.requesting)
    }
    fun act(selected: MacNotificationAction) {
        if (busy || status?.action != selected) return
        actionError = null
        if (selected == MacNotificationAction.Refresh) {
            refresh++
            return
        }
        busy = true
        scope.launch {
            try {
                if (selected == MacNotificationAction.Request) {
                    check(withContext(Dispatchers.IO) { MacNotificationWindow.request() })
                } else {
                    api.client.call(checkNotNull(selected.settingsMethod))
                }
            } catch (error: Exception) {
                error.rethrowCancellation()
                actionError = when (selected) {
                    MacNotificationAction.Request -> "Could not request notification permission."
                    else -> "Open System Settings → Notifications to change mux’s settings."
                }
            } finally {
                status = null
                busy = false
                refresh++
            }
        }
    }
    SettingsHeader("This Mac")
    SettingsRow("macOS notification settings", summary = actionError.orEmpty(),
        value = if (busy) "Contacting macOS…" else status?.label ?: "Checking…")
    status?.action?.let { action ->
        SettingsRow(action.label, enabled = !busy, onClick = { act(action) },
            trailingIcon = if (action == MacNotificationAction.Settings) SettingsGlyphs.Shortcut else null)
    }
}

object MacNotificationWindow {
    fun prepare(): Boolean = MacEmailNative.available && runCatching { install() }.getOrDefault(false)

    internal fun status(): JsonElement {
        if (!MacEmailNative.available) return JsonNull
        return readSettings()?.let { Json.parseToJsonElement(it) } ?: JsonNull
    }

    internal fun request(): Boolean = MacEmailNative.available && requestAuthorization()

    fun deliver(request: String, socketPath: String) {
        if (MacEmailNative.available) submit(request, socketPath)
    }

    @JvmStatic private external fun install(): Boolean
    @JvmStatic private external fun readSettings(): String?
    @JvmStatic private external fun requestAuthorization(): Boolean
    @JvmStatic private external fun submit(request: String, socketPath: String)
}

internal enum class MacNotificationAuthorization {
    Undetermined, Denied, Authorized, Provisional, Ephemeral, Unavailable, Unknown
}

internal data class MacNotificationStatus(
    val authorization: MacNotificationAuthorization,
    val alerts: Boolean = false,
    val requesting: Boolean = false,
    val requestFailed: Boolean = false,
) {
    val label: String
        get() = when {
            requesting -> "Waiting for macOS…"
            requestFailed && authorization == MacNotificationAuthorization.Undetermined ->
                "macOS could not start the request"
            else -> when (authorization) {
                MacNotificationAuthorization.Undetermined -> "Permission needed"
                MacNotificationAuthorization.Denied -> "Denied in macOS"
                MacNotificationAuthorization.Authorized ->
                    if (alerts) "Banners allowed" else "Banners off in macOS"
                MacNotificationAuthorization.Provisional ->
                    if (alerts) "Provisional permission" else "Provisional, banners off"
                MacNotificationAuthorization.Ephemeral ->
                    if (alerts) "Temporary permission" else "Temporary, banners off"
                MacNotificationAuthorization.Unavailable -> "Unavailable to mux on this Mac"
                MacNotificationAuthorization.Unknown -> "Check macOS System Settings"
            }
        }

    val action: MacNotificationAction?
        get() = when {
            requesting -> null
            authorization == MacNotificationAuthorization.Undetermined -> MacNotificationAction.Request
            authorization == MacNotificationAuthorization.Denied -> MacNotificationAction.Settings
            authorization in allowed && !alerts -> MacNotificationAction.Settings
            authorization == MacNotificationAuthorization.Unavailable || authorization == MacNotificationAuthorization.Unknown ->
                MacNotificationAction.Refresh
            else -> null
        }

    companion object {
        private val allowed = setOf(MacNotificationAuthorization.Authorized, MacNotificationAuthorization.Provisional,
            MacNotificationAuthorization.Ephemeral)
        val Unknown = MacNotificationStatus(MacNotificationAuthorization.Unknown)

        fun read(value: JsonElement): MacNotificationStatus {
            val data = value as? JsonObject ?: return Unknown
            val authorization = when ((data["authorization"] as? JsonPrimitive)?.content) {
                "undetermined" -> MacNotificationAuthorization.Undetermined
                "denied" -> MacNotificationAuthorization.Denied
                "authorized" -> MacNotificationAuthorization.Authorized
                "provisional" -> MacNotificationAuthorization.Provisional
                "ephemeral" -> MacNotificationAuthorization.Ephemeral
                "unavailable" -> MacNotificationAuthorization.Unavailable
                else -> MacNotificationAuthorization.Unknown
            }
            fun flag(key: String) = (data[key] as? JsonPrimitive)?.booleanOrNull
            return MacNotificationStatus(authorization, flag("alerts") ?: return Unknown,
                flag("requesting") ?: return Unknown, flag("requestFailed") ?: return Unknown)
        }
    }
}

internal enum class MacNotificationAction(val label: String, val settingsMethod: String? = null) {
    Request("Allow Notifications"),
    Settings("Open macOS Notification Settings…", "desktop.notifications.open_settings"),
    Refresh("Check Notification Status"),
}
