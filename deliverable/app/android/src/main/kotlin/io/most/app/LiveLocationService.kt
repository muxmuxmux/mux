package io.most.app

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.location.Location
import android.location.LocationListener
import android.location.LocationManager
import android.location.LocationRequest
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import io.most.shared.LiveActionStart
import io.most.shared.LiveActionStop
import io.most.shared.LiveExtraConversation
import io.most.shared.LiveExtraShare
import io.most.shared.LiveExtraUntil
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.util.concurrent.Executors

/**
 * Holds the user's running live location shares (location-sharing.md "Sending"): a foreground
 * service of type location with "Sharing live location with Alice · Stop". It asks for the fused
 * location at balanced power, at most every 30 s and only after 25 m (battery.md "Live
 * location"), hands each point to the core, which sends it when due, and stops at the share's end
 * or on Stop. It is started only from the user's Share tap and never restarts by itself.
 * Nothing about a location is logged.
 */
class LiveLocationService : Service() {
    private data class Share(val id: String, val conversationId: Long, val untilTs: Long, var name: String = "")

    private val shares = linkedMapOf<String, Share>()
    private val main = Handler(Looper.getMainLooper())
    private val core = Executors.newSingleThreadExecutor()
    private var listening = false
    private var last: Location? = null

    private val listener = LocationListener { loc -> onLocation(loc) }

    // While still, no update arrives; the core still wants a heartbeat (battery.md "Live location").
    private val heartbeat = object : Runnable {
        override fun run() {
            last?.let { send(it) }
            main.postDelayed(this, HEARTBEAT_MS)
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            LiveActionStart -> {
                val id = intent.getStringExtra(LiveExtraShare).orEmpty()
                val until = intent.getLongExtra(LiveExtraUntil, 0)
                if (id.isEmpty() || until <= System.currentTimeMillis()) {
                    answerForegroundStart()
                    return finishIfIdle()
                }
                val share = Share(id, intent.getLongExtra(LiveExtraConversation, 0), until)
                shares[id] = share
                if (!goForeground()) {
                    // No permission any more: end the share at once rather than leave it silent.
                    answerForegroundStart()
                    stopShare(id)
                    return START_NOT_STICKY
                }
                lookUpName(share)
                main.postDelayed({ endShare(id, tellCore = false) }, until - System.currentTimeMillis())
                listen()
            }
            LiveActionStop -> intent.getStringExtra(LiveExtraShare)?.let { stopShare(it) } ?: shares.keys.toList().forEach { stopShare(it) }
            else -> return finishIfIdle()
        }
        return START_NOT_STICKY
    }

    private fun hasLocation() =
        ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_FINE_LOCATION) == PackageManager.PERMISSION_GRANTED ||
            ContextCompat.checkSelfPermission(this, Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED

    private fun goForeground(): Boolean {
        if (!hasLocation()) return false
        createChannel(this)
        val type = if (Build.VERSION.SDK_INT >= 29) ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION else 0
        return try {
            ServiceCompat.startForeground(this, NOTIFICATION_ID, notification(), type)
            true
        } catch (e: Exception) {
            Log.w(TAG, "Live location could not start its foreground service: ${e.javaClass.simpleName}")
            false
        }
    }

    /**
     * A start from startForegroundService must reach startForeground even when it ends at once, or
     * Android crashes the app once the service stops. Best effort: without location it may still fail.
     */
    private fun answerForegroundStart() {
        runCatching {
            createChannel(this)
            val type = if (Build.VERSION.SDK_INT >= 29) ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION else 0
            ServiceCompat.startForeground(this, NOTIFICATION_ID, notification(), type)
        }
    }

    private fun notification(): Notification {
        val share = shares.values.firstOrNull()
        val names = shares.values.map { it.name }.filter { it.isNotBlank() }
        val title = when {
            shares.size > 1 -> "Sharing live location in ${shares.size} chats"
            names.isNotEmpty() -> "Sharing live location with ${names.first()}"
            else -> "Sharing live location"
        }
        val stop = PendingIntent.getService(this, 1, Intent(this, LiveLocationService::class.java).setAction(LiveActionStop),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val open = PendingIntent.getActivity(this, 2, Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val b = NotificationCompat.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(title)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(open)
            .addAction(0, "Stop", stop)
            .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_IMMEDIATE)
        if (share != null) {
            b.setContentText("Until " + android.text.format.DateFormat.getTimeFormat(this).format(java.util.Date(share.untilTs)))
            b.setWhen(share.untilTs).setUsesChronometer(true).setChronometerCountDown(true)
        }
        return b.build()
    }

    private fun refreshNotification() {
        if (shares.isEmpty()) return
        runCatching { getSystemService(NotificationManager::class.java).notify(NOTIFICATION_ID, notification()) }
    }

    private fun lookUpName(share: Share) {
        core.execute {
            val title = runCatching {
                ((AndroidCore.callBlocking("conversation.get", buildJsonObject { put("conversation_id", share.conversationId) })
                    as? JsonObject)?.get("title") as? JsonPrimitive)?.content
            }.getOrNull().orEmpty()
            main.post { share.name = title; refreshNotification() }
        }
    }

    @SuppressLint("MissingPermission")
    private fun listen() {
        if (listening || !hasLocation()) return
        val lm = getSystemService(LocationManager::class.java)
        val provider = listOf(if (Build.VERSION.SDK_INT >= 31) LocationManager.FUSED_PROVIDER else "fused",
            LocationManager.NETWORK_PROVIDER, LocationManager.GPS_PROVIDER)
            .firstOrNull { runCatching { lm.isProviderEnabled(it) }.getOrDefault(false) } ?: return
        try {
            if (Build.VERSION.SDK_INT >= 31) {
                val req = LocationRequest.Builder(MIN_INTERVAL_MS).setQuality(LocationRequest.QUALITY_BALANCED_POWER_ACCURACY)
                    .setMinUpdateDistanceMeters(MIN_DISTANCE_M).setMinUpdateIntervalMillis(MIN_INTERVAL_MS).build()
                lm.requestLocationUpdates(provider, req, mainExecutor, listener)
            } else {
                lm.requestLocationUpdates(provider, MIN_INTERVAL_MS, MIN_DISTANCE_M, listener, Looper.getMainLooper())
            }
            listening = true
            main.postDelayed(heartbeat, HEARTBEAT_MS)
        } catch (e: Exception) {
            Log.w(TAG, "Live location updates unavailable: ${e.javaClass.simpleName}")
        }
    }

    private fun onLocation(loc: Location) {
        last = loc
        send(loc)
    }

    private fun send(loc: Location) {
        val ids = shares.keys.toList()
        core.execute {
            for (id in ids) {
                runCatching {
                    AndroidCore.callBlocking("live.update", buildJsonObject {
                        put("share_id", id); put("lat", loc.latitude); put("lng", loc.longitude)
                    })
                }.onFailure { main.post { endShare(id, tellCore = false) } }
            }
        }
    }

    private fun stopShare(id: String) = endShare(id, tellCore = true)

    private fun endShare(id: String, tellCore: Boolean) {
        shares.remove(id)
        if (tellCore) core.execute { runCatching { AndroidCore.callBlocking("live.stop", buildJsonObject { put("share_id", id) }) } }
        if (shares.isEmpty()) finishIfIdle() else refreshNotification()
    }

    private fun finishIfIdle(): Int {
        if (shares.isEmpty()) {
            if (listening) {
                runCatching { getSystemService(LocationManager::class.java).removeUpdates(listener) }
                listening = false
            }
            main.removeCallbacksAndMessages(null)
            last = null
            ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
            stopSelf()
        }
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        if (listening) runCatching { getSystemService(LocationManager::class.java).removeUpdates(listener) }
        main.removeCallbacksAndMessages(null)
        core.shutdown()
        super.onDestroy()
    }

    companion object {
        private const val TAG = "most"
        const val CHANNEL = "live_location"
        private const val NOTIFICATION_ID = 0x4c1ce
        private const val MIN_INTERVAL_MS = 30_000L
        private const val MIN_DISTANCE_M = 25f
        private const val HEARTBEAT_MS = 5 * 60_000L

        fun createChannel(context: Context) {
            context.getSystemService(NotificationManager::class.java).createNotificationChannel(
                NotificationChannel(CHANNEL, "Live location", NotificationManager.IMPORTANCE_LOW).apply {
                    description = "While you share your live location in a chat"
                    setShowBadge(false)
                    lockscreenVisibility = Notification.VISIBILITY_PRIVATE
                })
        }
    }
}
