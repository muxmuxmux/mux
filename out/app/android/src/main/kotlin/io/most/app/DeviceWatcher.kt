package io.most.app

import android.app.AlarmManager
import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.BatteryManager
import android.os.Build
import android.os.PowerManager
import android.util.Log
import androidx.core.content.ContextCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * Tells the core what the phone is doing (apps.md): network changes, Doze, the screen, power saving
 * and charging. Each change is logged by the core; on a new network, leaving Doze or the screen
 * turning on, the core also checks its connections, under a short wake lock. The same reports carry
 * the wake policy's other signals (battery.md "Inputs"): unlocks, Do Not Disturb, the battery level,
 * a metered network and which message notification channels are off.
 */
class DeviceWatcher(private val context: Context, private val scope: CoroutineScope) {
    private val power = context.getSystemService(PowerManager::class.java)
    private val connectivity = context.getSystemService(ConnectivityManager::class.java)
    private val notifications = context.getSystemService(NotificationManager::class.java)
    private val reports = Channel<Unit>(Channel.CONFLATED)
    private val pending = PendingDeviceReport()
    private val networks = DefaultNetworkChanges<Network>(connectivity.activeNetwork)

    private val receiver = object : BroadcastReceiver() {
        override fun onReceive(ctx: Context, intent: Intent) {
            when (intent.action) {
                Intent.ACTION_SCREEN_ON -> report("screen_on", wake = true)
                Intent.ACTION_SCREEN_OFF -> report("screen_off", wake = false)
                PowerManager.ACTION_DEVICE_IDLE_MODE_CHANGED ->
                    if (power.isDeviceIdleMode) report("idle_enter", wake = false) else report("idle_exit", wake = true)
                PowerManager.ACTION_POWER_SAVE_MODE_CHANGED -> report("power_save", wake = false)
                Intent.ACTION_POWER_CONNECTED, Intent.ACTION_POWER_DISCONNECTED -> report("charging", wake = false)
                Intent.ACTION_USER_PRESENT -> report("unlock", wake = false)
                Intent.ACTION_BATTERY_LOW, Intent.ACTION_BATTERY_OKAY -> report("battery", wake = false)
                NotificationManager.ACTION_INTERRUPTION_FILTER_CHANGED -> report("dnd", wake = false)
                NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED,
                NotificationManager.ACTION_APP_BLOCK_STATE_CHANGED -> report("channels", wake = false)
                Intent.ACTION_TIMEZONE_CHANGED -> {
                    sendTimezone()
                    rearmAlarm()
                }
                // The clock was set, or Android allowed exact alarms again (apps.md "Reminders and alarms").
                Intent.ACTION_TIME_CHANGED, AlarmManager.ACTION_SCHEDULE_EXACT_ALARM_PERMISSION_STATE_CHANGED -> rearmAlarm()
            }
        }
    }

    private val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            report("network", wake = networks.available(network))
        }

        override fun onLost(network: Network) {
            networks.lost(network)
            report("network_lost", wake = false)
        }
    }

    fun start() {
        val filter = IntentFilter().apply {
            addAction(Intent.ACTION_SCREEN_ON)
            addAction(Intent.ACTION_SCREEN_OFF)
            addAction(PowerManager.ACTION_DEVICE_IDLE_MODE_CHANGED)
            addAction(PowerManager.ACTION_POWER_SAVE_MODE_CHANGED)
            addAction(Intent.ACTION_POWER_CONNECTED)
            addAction(Intent.ACTION_POWER_DISCONNECTED)
            addAction(Intent.ACTION_TIMEZONE_CHANGED)
            addAction(Intent.ACTION_TIME_CHANGED)
            if (Build.VERSION.SDK_INT >= 31) addAction(AlarmManager.ACTION_SCHEDULE_EXACT_ALARM_PERMISSION_STATE_CHANGED)
            addAction(Intent.ACTION_USER_PRESENT)
            addAction(Intent.ACTION_BATTERY_LOW)
            addAction(Intent.ACTION_BATTERY_OKAY)
            addAction(NotificationManager.ACTION_INTERRUPTION_FILTER_CHANGED)
            addAction(NotificationManager.ACTION_NOTIFICATION_CHANNEL_BLOCK_STATE_CHANGED)
            addAction(NotificationManager.ACTION_APP_BLOCK_STATE_CHANGED)
        }
        ContextCompat.registerReceiver(context, receiver, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
        sendTimezone()
        runCatching { connectivity.registerDefaultNetworkCallback(networkCallback) }
            .onFailure { Log.w(TAG, "No network callback", it) }
        scope.launch {
            for (signal in reports) {
                val (reason, wake) = pending.take() ?: continue
                send(reason, wake)
                // Bursts (a network handover fires several callbacks) collapse into one report.
                delay(1500)
            }
        }
        report("service_start", wake = false)
    }

    /**
     * Tells the core the phone's time zone, which profile schedules and quiet hours are read in
     * (chat-networks.md "Profiles and notifications"). Go's local zone is UTC on Android.
     */
    /** Fires what the new clock makes due and sets the alarm again. Runs after the time zone reaches the core. */
    private fun rearmAlarm() {
        scope.launch(kotlinx.coroutines.Dispatchers.IO) {
            delay(500)
            Alarms.rearm(context)
        }
    }

    private fun sendTimezone() {
        val zone = java.util.TimeZone.getDefault().id
        scope.launch(kotlinx.coroutines.Dispatchers.IO) {
            runCatching {
                AndroidCore.callBlocking("device.timezone", buildJsonObject { put("zone", zone) })
            }.onFailure { Log.w(TAG, "Could not set the time zone", it) }
        }
    }

    fun stop() {
        runCatching { context.unregisterReceiver(receiver) }
        runCatching { connectivity.unregisterNetworkCallback(networkCallback) }
        reports.close()
    }

    private fun report(reason: String, wake: Boolean) {
        pending.put(reason, wake)
        reports.trySend(Unit)
    }

    private fun send(reason: String, wake: Boolean) {
        val lock = if (wake) power.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "most:wake-check").apply {
            setReferenceCounted(false)
            acquire(WAKE_LOCK_MS)
        } else null
        try {
            AndroidCore.ensureStarted(context)
            reportAnalyzerOpportunity(context)
            val channels = readMessageChannelPolicy(
                load = { notifications?.notificationChannels.orEmpty() },
                id = { it.id },
                isMuted = { it.importance == NotificationManager.IMPORTANCE_NONE },
                canBypassDnd = { it.canBypassDnd() },
            )
            val res = AndroidCore.callBlocking("device.state", buildJsonObject {
                put("screen_on", power.isInteractive)
                put("idle", power.isDeviceIdleMode)
                put("power_save", power.isPowerSaveMode)
                put("charging", charging())
                put("network", networkType())
                put("metered", runCatching { connectivity.isActiveNetworkMetered }.getOrDefault(false))
                batteryPct()?.let { put("battery_pct", it) }
                put("dnd", dnd())
                put("dnd_bypass", channels.dndBypass)
                put("notifications_off", notifications?.areNotificationsEnabled() == false)
                put("muted_channels", JsonArray(channels.mutedChannels.map { JsonPrimitive(it) }))
                put("reason", reason)
                put("wake", wake)
            })
            if (wake) Log.i(TAG, "Wake check ($reason): $res")
        } catch (e: Exception) {
            Log.w(TAG, "Device state report failed", e)
        } finally {
            lock?.let { if (it.isHeld) it.release() }
        }
    }

    private fun batteryPct(): Int? =
        context.getSystemService(BatteryManager::class.java)
            ?.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)?.takeIf { it in 0..100 }

    private fun dnd(): String = when (notifications?.currentInterruptionFilter) {
        NotificationManager.INTERRUPTION_FILTER_PRIORITY -> "priority"
        NotificationManager.INTERRUPTION_FILTER_ALARMS -> "alarms"
        NotificationManager.INTERRUPTION_FILTER_NONE -> "none"
        else -> "off"
    }

    private fun charging(): Boolean =
        context.getSystemService(BatteryManager::class.java)?.isCharging == true

    private fun networkType(): String {
        val caps = connectivity.getNetworkCapabilities(connectivity.activeNetwork) ?: return "none"
        return when {
            caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "cellular"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET) -> "ethernet"
            caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN) -> "vpn"
            else -> "other"
        }
    }

    private companion object {
        const val TAG = "most"
        const val WAKE_LOCK_MS = 15_000L
    }
}

/**
 * The report waiting to be sent: the newest reason, waking when any report since the last [take]
 * asked to wake. Reports come from the main thread and the network callback's thread.
 */
internal class PendingDeviceReport {
    private var pending: Pair<String, Boolean>? = null

    @Synchronized fun put(reason: String, wake: Boolean) {
        pending = reason to (wake || pending?.second == true)
    }

    @Synchronized fun take(): Pair<String, Boolean>? {
        val next = pending
        pending = null
        return next
    }
}

/**
 * Which default-network callbacks are a change of network, for the wake check. The first callback
 * names the network the service started on, [started], and is no change. Every callback that names
 * another network than the current one is a change, and so is the first network after the phone had
 * none, also when it had none at the start.
 */
internal class DefaultNetworkChanges<N : Any>(started: N?) {
    private var current: N? = started

    fun available(network: N): Boolean {
        val changed = current != network
        current = network
        return changed
    }

    fun lost(network: N) {
        if (current == network) current = null
    }
}
