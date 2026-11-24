package io.most.app

import android.content.Context
import android.net.wifi.WifiManager
import android.util.Log

/**
 * The Wi-Fi multicast locks of most's local-network features (KDE Connect, Bonjour chat, and later
 * LocalSend). Each feature holds its own tagged lock, so one releasing never drops another's:
 * Android keeps receiving multicast while any of them is held.
 */
object MulticastLocks {
    private const val TAG = "most"
    private val locks = HashMap<String, WifiManager.MulticastLock>()

    /** Holds the lock of [owner] (a short feature name); holding it again does nothing. */
    @Synchronized
    fun hold(context: Context, owner: String) {
        if (locks[owner]?.isHeld == true) return
        try {
            val wifi = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager ?: return
            locks[owner] = wifi.createMulticastLock("most-$owner").apply {
                setReferenceCounted(false)
                acquire()
            }
            Log.i(TAG, "Multicast lock held for $owner")
        } catch (e: Exception) {
            Log.w(TAG, "No multicast lock for $owner", e)
        }
    }

    /** Releases the lock of [owner] only. */
    @Synchronized
    fun release(owner: String) {
        val lock = locks.remove(owner) ?: return
        if (lock.isHeld) lock.release()
        Log.i(TAG, "Multicast lock released for $owner")
    }

    /** Whether [owner] holds its lock. */
    @Synchronized
    fun held(owner: String): Boolean = locks[owner]?.isHeld == true
}
