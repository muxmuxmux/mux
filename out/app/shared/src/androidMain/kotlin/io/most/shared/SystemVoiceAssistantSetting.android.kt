package io.most.shared

import android.app.role.RoleManager
import android.content.ActivityNotFoundException
import android.content.Intent
import android.provider.Settings
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner

@Composable
internal actual fun SystemVoiceAssistantSetting() {
    val context = LocalContext.current
    val role = remember(context) { context.getSystemService(RoleManager::class.java) } ?: return
    if (!remember(role) { role.isRoleAvailable(RoleManager.ROLE_ASSISTANT) }) return
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var enabled by remember(role) { mutableStateOf(role.isRoleHeld(RoleManager.ROLE_ASSISTANT)) }
    var settingsUnavailable by remember { mutableStateOf(false) }
    DisposableEffect(lifecycle, role) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) enabled = role.isRoleHeld(RoleManager.ROLE_ASSISTANT)
        }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer) }
    }
    Text("Android assistant shortcut", style = MaterialTheme.typography.titleSmall)
    Text(
        if (enabled) "Use your phone’s assistant gesture or button to open Floating Mux AI over the current app while unlocked."
        else "Choose mux as the digital assistant to use your phone’s assistant gesture or button.",
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
    )
    TextButton(onClick = {
        settingsUnavailable = listOf(Settings.ACTION_VOICE_INPUT_SETTINGS, Settings.ACTION_MANAGE_DEFAULT_APPS_SETTINGS)
            .none { action ->
                try {
                    context.startActivity(Intent(action))
                    true
                } catch (_: ActivityNotFoundException) {
                    false
                } catch (_: SecurityException) {
                    false
                }
            }
    }) { Text("Open Android assistant settings") }
    if (settingsUnavailable) {
        Text("Open Default apps in Android Settings and choose Digital assistant app.",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
    }
}
