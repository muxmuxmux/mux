package io.most.shared

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver

@Composable
actual fun NotificationPermissionRows() {
    val context = LocalContext.current
    // Read again on return from Android's settings.
    var tick by remember { mutableIntStateOf(0) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle) {
        val obs = LifecycleEventObserver { _, e -> if (e == Lifecycle.Event.ON_RESUME) tick++ }
        lifecycle.addObserver(obs)
        onDispose { lifecycle.removeObserver(obs) }
    }
    val allowed = remember(tick) { NotificationManagerCompat.from(context).areNotificationsEnabled() }
    val fullScreen = remember(tick) {
        if (Build.VERSION.SDK_INT >= 34) context.getSystemService(android.app.NotificationManager::class.java)?.canUseFullScreenIntent()
        else null
    }
    fun start(intent: Intent) {
        runCatching { context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
    }
    SettingsRow(settingsItem("notification-permission").label,
        if (allowed) "Sound, vibration and the lock screen are set per channel there"
        else "Android blocks most's notifications: nothing new can alert you",
        value = if (allowed) "Allowed" else "Blocked",
        onClick = { start(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)) },
        trailingIcon = SettingsGlyphs.Shortcut)
    if (fullScreen != null) {
        SettingsRow("Full-screen calls",
            if (fullScreen) "An incoming call can ring over the lock screen" else "Calls show only as a notification on the lock screen",
            value = if (fullScreen) "Allowed" else "Off",
            onClick = { start(Intent(Settings.ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT, Uri.parse("package:" + context.packageName))) },
            trailingIcon = SettingsGlyphs.Shortcut)
    }
}
