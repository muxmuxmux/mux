package io.most.app

import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.wifi.WifiManager
import android.os.Handler
import android.os.HandlerThread
import android.util.Log
import io.most.shared.LanStatus
import io.most.shared.MostJson
import io.most.shared.lanWanted
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.decodeFromJsonElement
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.add
import java.net.Inet4Address
import java.net.NetworkInterface

/**
 * The local-network hook for Bonjour chat (xmpp.md "Bonjour chat"). Android drops multicast
 * packets unless an app holds a WifiManager.MulticastLock, and Go can't list interfaces on
 * Android 11 and later. So while a network wants it (lan.status), the phone is on Wi-Fi, and the
 * app is on screen (or the network runs Always), this holds the lock and hands the core the Wi-Fi
 * interface and its IPv4 addresses (lan.link); otherwise it takes the link away and releases the
 * lock.
 */
object LocalNetwork {
    private const val TAG = "most"
    private val thread = HandlerThread("lan").apply { start() }
    private val h = Handler(thread.looper)
    private lateinit var app: Context

    @Volatile private var status = LanStatus()
    @Volatile private var appVisible = false
    @Volatile private var wifi: Network? = null
    @Volatile private var wifiProps: LinkProperties? = null
    private var lock: WifiManager.MulticastLock? = null
    /** The link last handed to the core, or null when it has none. */
    private var sent: String? = null

    /** Starts watching Wi-Fi; called when the service starts. */
    fun init(context: Context) {
        if (::app.isInitialized) return
        app = context.applicationContext
        val cm = app.getSystemService(ConnectivityManager::class.java)
        val request = NetworkRequest.Builder().addTransportType(NetworkCapabilities.TRANSPORT_WIFI).build()
        try {
            cm.registerNetworkCallback(request, object : ConnectivityManager.NetworkCallback() {
                override fun onAvailable(network: Network) {
                    wifi = network
                    wifiProps = cm.getLinkProperties(network)
                    h.post { update() }
                }

                override fun onLinkPropertiesChanged(network: Network, lp: LinkProperties) {
                    wifi = network
                    wifiProps = lp
                    h.post { update() }
                }

                override fun onLost(network: Network) {
                    if (wifi == network) {
                        wifi = null
                        wifiProps = null
                    }
                    h.post { update() }
                }
            })
        } catch (e: Exception) {
            Log.w(TAG, "Local network: can't watch Wi-Fi", e)
        }
        refresh()
    }

    /** Asks the core again which networks want the link: at start and when accounts change. */
    fun refresh() {
        if (!::app.isInitialized) return
        h.post {
            try {
                status = MostJson.decodeFromJsonElement(AndroidCore.callBlocking("lan.status", JsonObject(emptyMap())))
            } catch (e: Exception) {
                Log.w(TAG, "Local network: could not read lan.status", e)
            }
            update()
        }
    }

    /** Whether the app is on screen; Bonjour runs only then unless its mode is Always. */
    fun setAppVisible(context: Context, visible: Boolean) {
        init(context)
        appVisible = visible
        h.post { update() }
    }

    /** The Wi-Fi interface, its index and IPv4 addresses, or null off Wi-Fi. */
    private fun link(): Triple<String, Int, List<String>>? {
        val lp = wifiProps ?: return null
        val name = lp.interfaceName ?: return null
        val v4 = lp.linkAddresses.mapNotNull { (it.address as? Inet4Address)?.hostAddress }
        if (v4.isEmpty()) return null
        val index = try { NetworkInterface.getByName(name)?.index ?: 0 } catch (_: Exception) { 0 }
        return Triple(name, index, v4)
    }

    private fun update() {
        if (!::app.isInitialized) return
        val link = link()
        if (link != null && lanWanted(status, appVisible, onWifi = true)) {
            acquire()
            val key = "${link.first}/${link.second}/${link.third.joinToString(",")}"
            if (key != sent) {
                call(buildJsonObject {
                    put("active", true)
                    put("interface", link.first)
                    put("index", link.second)
                    putJsonArray("ipv4") { link.third.forEach { add(it) } }
                })
                sent = key
            }
        } else {
            if (sent != null) {
                call(buildJsonObject { put("active", false) })
                sent = null
            }
            release()
        }
    }

    private fun call(params: JsonObject) {
        try {
            AndroidCore.callBlocking("lan.link", params)
        } catch (e: Exception) {
            Log.w(TAG, "Local network: lan.link failed", e)
        }
    }

    private fun acquire() {
        if (lock?.isHeld == true) return
        val wm = app.getSystemService(WifiManager::class.java) ?: return
        lock = wm.createMulticastLock("most-bonjour").apply {
            setReferenceCounted(false)
            acquire()
        }
        Log.i(TAG, "Local network: multicast lock held")
    }

    private fun release() {
        val l = lock ?: return
        if (l.isHeld) l.release()
        lock = null
        Log.i(TAG, "Local network: multicast lock released")
    }
}
