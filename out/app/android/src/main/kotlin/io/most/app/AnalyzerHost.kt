package io.most.app

import android.app.ActivityManager
import android.content.Context
import android.net.ConnectivityManager
import android.os.BatteryManager
import android.os.PowerManager

/** The existing device and alarm callbacks are the only Android opportunities. */
internal fun reportAnalyzerOpportunity(context: Context) {
    val power = context.getSystemService(PowerManager::class.java)
    val battery = context.getSystemService(BatteryManager::class.java)
    if (power == null || battery == null) {
        MostNative.nativeAnalyzerSample(0)
        return
    }
    val capacity = battery.getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
    val charging = battery.isCharging
    val thermal = power.currentThermalStatus
    val online = context.getSystemService(ConnectivityManager::class.java)?.activeNetwork != null
    val memory = context.getSystemService(ActivityManager::class.java)?.let { manager ->
        ActivityManager.MemoryInfo().also(manager::getMemoryInfo)
    }
    val localMemoryLow = memory == null || memory.lowMemory ||
        memory.availMem - memory.threshold < 2L * 1024 * 1024 * 1024
    val awake = !power.isDeviceIdleMode
    val idle = !power.isInteractive
    // Sample and act only while this callback is already running.
    val known = charging || capacity in 0..100
    val powerOkay = !power.isPowerSaveMode && (charging || capacity in 40..100)
    MostNative.nativeAnalyzerSample(
        (if (known) 16 else 0) or (if (awake) 1 else 0) or (if (idle) 2 else 0) or
            (if (powerOkay) 4 else 0) or (if (thermal in 0..1) 8 else 0) or
            (if (localMemoryLow) 32 else 0) or (if (online) 64 else 0),
    )
}
