package io.most.app

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.net.wifi.WifiManager
import android.os.Build
import android.provider.OpenableColumns
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import io.most.shared.LocalSendHook
import io.most.shared.PickedFile
import io.most.shared.SharedPayload
import io.most.shared.localsendOfferEndedOf
import io.most.shared.localsendOfferOf
import io.most.shared.localsendStateOf
import io.most.shared.offerLines
import io.most.shared.offerTitle
import kotlinx.serialization.json.JsonObject
import java.io.File
import java.util.UUID

/**
 * LocalSend's Android side (localsend.md): the core runs the protocol, this holds the Wi-Fi
 * multicast lock while LocalSend runs, posts the "Accept files from <device>?" notification when
 * the app is not on screen, and turns what the share sheet hands over into files the core can read.
 */
object LocalSendAndroid {
    private const val TAG = "most"
    private const val CHANNEL = "localsend"
    private const val OFFER_ID = 700_001
    private var lock: WifiManager.MulticastLock? = null

    /** A localsend.state event: receiving multicast needs the lock, held only while LocalSend runs. */
    @Synchronized
    fun onState(context: Context, evt: JsonObject) {
        val st = localsendStateOf(evt) ?: return
        val held = lock?.isHeld == true
        if (st.running && !held) {
            runCatching {
                val wifi = context.applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
                lock = wifi.createMulticastLock("most-localsend").apply { setReferenceCounted(false); acquire() }
            }.onFailure { Log.w(TAG, "LocalSend: no multicast lock", it) }
        } else if (!st.running && held) {
            runCatching { lock?.release() }
            lock = null
        }
    }

    /** Reads LocalSend's state once, for a state event sent before the service listened. */
    fun sync(context: Context) {
        runCatching {
            val st = AndroidCore.callBlocking("localsend.status", kotlinx.serialization.json.buildJsonObject {})
            onState(context, kotlinx.serialization.json.buildJsonObject {
                put("type", kotlinx.serialization.json.JsonPrimitive("localsend.state")); put("state", st)
            })
        }
    }

    /** A localsend.offer event: while the app is not on screen, a notification opens its prompt. */
    fun onOffer(context: Context, evt: JsonObject) {
        val offer = localsendOfferOf(evt) ?: return
        if (Notifications.appResumed) return
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
        val nm = context.getSystemService(NotificationManager::class.java)
        if (nm.getNotificationChannel(CHANNEL) == null) {
            nm.createNotificationChannel(NotificationChannel(CHANNEL, "LocalSend", NotificationManager.IMPORTANCE_HIGH))
        }
        val open = PendingIntent.getActivity(context, OFFER_ID, Intent(context, MainActivity::class.java)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val lines = offerLines(offer)
        val n = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_net_localsend)
            .setContentTitle(offerTitle(offer))
            .setContentText(lines.joinToString(", "))
            .setStyle(NotificationCompat.BigTextStyle().bigText(lines.joinToString("\n")))
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setAutoCancel(true)
            .setContentIntent(open)
            .build()
        try {
            NotificationManagerCompat.from(context).notify(OFFER_ID, n)
        } catch (e: SecurityException) {
        }
    }

    /** A localsend.offer_ended event: the offer's notification goes. */
    fun onOfferEnded(context: Context, evt: JsonObject) {
        if (localsendOfferEndedOf(evt) == null) return
        runCatching { NotificationManagerCompat.from(context).cancel(OFFER_ID) }
    }

    /**
     * What another app shared to most (ACTION_SEND, ACTION_SEND_MULTIPLE): the files copied into the
     * cache and the text, for the "Send with LocalSend" sheet. Nothing is sent from here.
     */
    fun onShareIntent(context: Context, intent: Intent): Boolean {
        val action = intent.action
        if (action != Intent.ACTION_SEND && action != Intent.ACTION_SEND_MULTIPLE) return false
        val uris = mutableListOf<Uri>()
        if (action == Intent.ACTION_SEND) {
            streamExtra(intent)?.let { uris.add(it) }
        } else {
            uris.addAll(streamListExtra(intent))
        }
        val text = intent.getStringExtra(Intent.EXTRA_TEXT).orEmpty()
        Thread {
            val files = uris.mapNotNull { copyShared(context, it, intent.type) }
            if (files.isNotEmpty() || text.isNotBlank()) LocalSendHook.shared.value = SharedPayload(files, if (files.isEmpty()) text else "")
        }.start()
        return true
    }

    @Suppress("DEPRECATION")
    private fun streamExtra(intent: Intent): Uri? =
        if (Build.VERSION.SDK_INT >= 33) intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
        else intent.getParcelableExtra(Intent.EXTRA_STREAM) as? Uri

    @Suppress("DEPRECATION")
    private fun streamListExtra(intent: Intent): List<Uri> =
        if (Build.VERSION.SDK_INT >= 33) intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
        else intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM).orEmpty()

    private fun copyShared(context: Context, uri: Uri, fallbackMime: String?): PickedFile? = runCatching {
        var name = "file"
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst() && !c.isNull(0)) name = c.getString(0)
        }
        val mime = context.contentResolver.getType(uri) ?: fallbackMime?.takeIf { !it.contains('*') } ?: "application/octet-stream"
        val dir = File(context.cacheDir, "shared").apply {
            mkdirs()
            val dayAgo = System.currentTimeMillis() - 24 * 3600_000L
            listFiles()?.filter { it.lastModified() < dayAgo }?.forEach { it.delete() }
        }
        val safe = name.replace(Regex("[/\\\\:\\u0000]"), "_").take(120).ifBlank { "file" }
        val out = File(dir, UUID.randomUUID().toString() + "-" + safe)
        context.contentResolver.openInputStream(uri)?.use { input -> out.outputStream().use { input.copyTo(it) } } ?: return null
        PickedFile(out.path, mime, name)
    }.getOrNull()
}
