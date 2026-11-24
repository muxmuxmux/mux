package io.most.app

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.wifi.WifiManager
import android.util.Log
import io.most.shared.kdeconnectStateOf
import kotlinx.serialization.json.JsonObject

/**
 * KDE Connect's Android side (kdeconnect.md "Android"). The core holds the sockets; this holds a
 * Wi-Fi multicast lock while the core says KDE Connect runs, so broadcasts reach it with the screen
 * off, and asks the core to announce again when Wi-Fi comes up.
 */
object KdeConnectLock {
    private const val TAG = "most"
    private var lock: WifiManager.MulticastLock? = null
    private var callback: ConnectivityManager.NetworkCallback? = null

    /** A kdeconnect.state event: hold the lock while running, release it otherwise. */
    @Synchronized
    fun onState(context: Context, evt: JsonObject) {
        val st = kdeconnectStateOf(evt) ?: return
        if (st.running) acquire(context.applicationContext) else release(context.applicationContext)
    }

    /** At the service's start: follow the state the core already has, in case its event came first. */
    fun init(context: Context) {
        val app = context.applicationContext
        Thread {
            runCatching {
                val st = AndroidCore.callBlocking("kdeconnect.status", JsonObject(emptyMap()))
                onState(app, JsonObject(mapOf("type" to kotlinx.serialization.json.JsonPrimitive("kdeconnect.state"), "state" to st)))
            }
        }.start()
    }

    private fun acquire(app: Context) {
        if (lock?.isHeld != true) {
            try {
                val wifi = app.getSystemService(Context.WIFI_SERVICE) as? WifiManager ?: return
                lock = wifi.createMulticastLock("most-kdeconnect").apply { setReferenceCounted(false); acquire() }
            } catch (e: Exception) {
                Log.w(TAG, "KDE Connect: no multicast lock", e)
            }
        }
        if (callback == null) {
            val cm = app.getSystemService(ConnectivityManager::class.java) ?: return
            val cb = object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    Thread { runCatching { AndroidCore.callBlocking("kdeconnect.refresh", JsonObject(emptyMap())) } }.start()
                }
            }
            try {
                cm.registerNetworkCallback(NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).build(), cb)
                callback = cb
            } catch (e: Exception) {
                Log.w(TAG, "KDE Connect: no network callback", e)
            }
        }
    }

    private fun release(app: Context) {
        lock?.let { if (it.isHeld) it.release() }
        lock = null
        callback?.let { cb -> runCatching { app.getSystemService(ConnectivityManager::class.java)?.unregisterNetworkCallback(cb) } }
        callback = null
    }
}
