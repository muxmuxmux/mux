package io.most.app

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.repeatOnLifecycle
import io.most.shared.DeviceConnectivity
import io.most.shared.DeviceConnectivityNotice
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.buffer
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.map

@Composable
internal fun AndroidConnectivityNotice(activity: ComponentActivity, content: @Composable () -> Unit) {
    val connectivity by produceState(DeviceConnectivity.Unknown, activity) {
        activity.lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            try {
                connectivityChanges(activity.applicationContext).collect { value = it }
            } finally {
                value = DeviceConnectivity.Unknown
            }
        }
    }
    DeviceConnectivityNotice(connectivity, content)
}

private fun connectivityChanges(context: Context) = callbackFlow {
    val manager = context.getSystemService(ConnectivityManager::class.java)
    val networkCallback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) { trySend(Unit) }
        override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) { trySend(Unit) }
        override fun onLost(network: Network) { trySend(Unit) }
    }
    val airplaneReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) { trySend(Unit) }
    }
    val watchingNetwork = runCatching { manager?.registerDefaultNetworkCallback(networkCallback) }.isSuccess && manager != null
    val watchingAirplane = runCatching {
        ContextCompat.registerReceiver(context, airplaneReceiver, IntentFilter(Intent.ACTION_AIRPLANE_MODE_CHANGED),
            ContextCompat.RECEIVER_NOT_EXPORTED)
    }.isSuccess
    // Register before reading, so a transition cannot leave the initial snapshot stale.
    trySend(Unit)
    awaitClose {
        if (watchingNetwork) runCatching { manager?.unregisterNetworkCallback(networkCallback) }
        if (watchingAirplane) runCatching { context.unregisterReceiver(airplaneReceiver) }
    }
}.buffer(Channel.CONFLATED).map { readConnectivity(context) }

private fun readConnectivity(context: Context): DeviceConnectivity {
    val manager = context.getSystemService(ConnectivityManager::class.java) ?: return DeviceConnectivity.Unknown
    val validated = runCatching {
        val capabilities = manager.activeNetwork?.let(manager::getNetworkCapabilities)
        capabilities?.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED) == true
    }.getOrNull()
    val airplane = runCatching {
        Settings.Global.getInt(context.contentResolver, Settings.Global.AIRPLANE_MODE_ON, 0) != 0
    }.getOrDefault(false)
    return androidConnectivity(validated, airplane)
}

internal fun androidConnectivity(validated: Boolean?, airplane: Boolean): DeviceConnectivity = when (validated) {
    true -> DeviceConnectivity.Connected
    false -> if (airplane) DeviceConnectivity.AirplaneMode else DeviceConnectivity.NoInternet
    null -> DeviceConnectivity.Unknown
}
