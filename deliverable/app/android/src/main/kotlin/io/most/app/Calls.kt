package io.most.app

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.media.AudioAttributes
import android.media.RingtoneManager
import android.net.Uri
import android.os.Build
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.Person
import androidx.core.content.ContextCompat
import io.most.shared.NoticeCategory
import io.most.shared.declaresPermission
import io.most.shared.networkLabel
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.longOrNull

/**
 * Incoming calls (apps.md, "Android incoming calls"). most never carries call audio: it rings and
 * hands the call off to the network's own app, or opens the chat when that app is not installed.
 */
object Calls {
    const val CHANNEL_RING = "calls"
    const val CHANNEL_SILENT = "calls_silent"
    const val ACTION_DISMISS = "io.most.app.CALL_DISMISS"
    private const val RING_MS = 60_000L
    private const val TAG = "most"

    /** The network's own app, by package, first installed one wins. */
    private val nativeApps = mapOf(
        "whatsapp" to listOf("com.whatsapp", "com.whatsapp.w4b"),
        "telegram" to listOf("org.telegram.messenger", "org.telegram.messenger.web"),
        "messenger" to listOf("com.facebook.orca"),
    )

    fun createChannels(context: Context) {
        val nm = context.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL_RING, "Calls", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "Rings for calls when the network's own app is not on this phone"
            setSound(
                RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE),
                AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_NOTIFICATION_RINGTONE)
                    .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION).build(),
            )
            enableVibration(true)
        })
        nm.createNotificationChannel(NotificationChannel(CHANNEL_SILENT, "Calls ringing in another app", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "Shown while the network's own app rings for a call"
            setSound(null, null)
        })
    }

    fun notificationId(conversationId: Long) = (500_000 + conversationId).toInt()

    /** Handles a call item; returns true when it was a ringing call (no message notification then). */
    fun onCallItem(context: Context, evt: JsonObject): Boolean {
        val call = evt["call"] as? JsonObject ?: return false
        val item = evt["item"] as? JsonObject ?: return false
        val conv = evt["conversation"] as? JsonObject ?: return false
        val convId = conv.long("id") ?: return false
        val state = call.str("state")
        if (state != "ringing") {
            // Missed, ended or declined: the ring is over. A missed call still notifies as a message.
            NotificationManagerCompat.from(context).cancel(notificationId(convId))
            return false
        }
        val fromMe = (item["from_me"] as? JsonPrimitive)?.booleanOrNull == true
        val ts = item.long("ts") ?: 0
        if (fromMe || evt["notify"] != JsonPrimitive(true) || System.currentTimeMillis() - ts > RING_MS ||
            !NotificationCategoryPolicy.allows(NoticeCategory.Chat, ts)) return true
        // Outside a profile's schedule a call is delivered silently: seen, not heard (chat-networks.md
        // "Profiles and notifications"). The profile names itself before the network.
        ring(context, convId, conv, call, silent = evt.str("delivery") == "silent", profile = evt.str("profile_name"))
        return true
    }

    private fun ring(context: Context, convId: Long, conv: JsonObject, call: JsonObject, silent: Boolean = false, profile: String = "") {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
        val network = conv.str("network")
        val isGroup = conv.str("kind") != "dm"
        val name = call.str("caller_name").ifBlank { conv.str("title") }.ifBlank { "Unknown caller" }
        val video = call.str("type") == "video"
        val what = "${networkLabel(network)} ${if (video) "video call" else "call"}"
        val person = Person.Builder().setName(name).setImportant(true)
            .setIcon(Notifications.avatarIcon(context, call.str("caller_avatar"), network, name)).build()
        val openChat = PendingIntent.getActivity(
            context, notificationId(convId),
            Notifications.conversationIntent(context, convId, conv.str("title")),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val dismiss = PendingIntent.getBroadcast(
            context, notificationId(convId),
            Intent(context, CallDismissReceiver::class.java).setAction(ACTION_DISMISS).putExtra(Notifications.EXTRA_CONVERSATION, convId),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val handoff = nativeIntent(context, network, isGroup, call)
        val nm = NotificationManagerCompat.from(context)
        val builder = if (handoff != null) {
            // The network's app is installed and rings itself: a silent heads-up, so two apps do
            // not ring at once.
            val open = PendingIntent.getActivity(context, notificationId(convId) + 1, handoff,
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
            NotificationCompat.Builder(context, CHANNEL_SILENT)
                .setContentTitle(name)
                .setContentText("$what. Answer it in ${networkLabel(network)}.")
                .addAction(0, "Open in ${networkLabel(network)}", open)
                .addAction(0, "Dismiss", dismiss)
                .setContentIntent(open)
        } else if (silent) {
            NotificationCompat.Builder(context, CHANNEL_SILENT)
                .setContentTitle(name)
                .setContentText("$what. ${networkLabel(network)} is not on this phone, so it cannot be answered here.")
                .addAction(0, "Open chat", openChat)
                .addAction(0, "Dismiss", dismiss)
                .setContentIntent(openChat)
        } else {
            val fullScreen = canUseFullScreenIntent(context)
            val b = NotificationCompat.Builder(context, CHANNEL_RING)
                .setContentTitle(name)
                .setContentText("$what. ${networkLabel(network)} is not on this phone, so it cannot be answered here.")
                .setContentIntent(openChat)
            if (fullScreen) {
                val screen = PendingIntent.getActivity(
                    context, notificationId(convId) + 2,
                    Intent(context, IncomingCallActivity::class.java)
                        .putExtra(Notifications.EXTRA_CONVERSATION, convId)
                        .putExtra(Notifications.EXTRA_TITLE, conv.str("title"))
                        .putExtra(IncomingCallActivity.EXTRA_CALLER, name)
                        .putExtra(IncomingCallActivity.EXTRA_WHAT, what)
                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_USER_ACTION),
                    PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
                )
                // CallStyle needs a full-screen intent. Its answer button opens the chat in most.
                b.setFullScreenIntent(screen, true)
                    .setStyle(NotificationCompat.CallStyle.forIncomingCall(person, dismiss, openChat).setIsVideo(video))
            } else {
                b.addAction(0, "Open chat", openChat).addAction(0, "Dismiss", dismiss)
            }
            b
        }
        builder.setSmallIcon(NotificationIcons.smallIcon(network))
            .noticeCategory(NoticeCategory.Chat)
            .setCategory(NotificationCompat.CATEGORY_CALL)
            .setPriority(NotificationCompat.PRIORITY_MAX)
            .addPerson(person)
            .setAutoCancel(true)
            .setTimeoutAfter(RING_MS)
            .setSubText(listOf(profile, networkLabel(network)).filter { it.isNotBlank() }.joinToString(" · "))
        try {
            if (NotificationCategoryPolicy.allows(NoticeCategory.Chat)) nm.notify(notificationId(convId), builder.build())
        } catch (e: Exception) {
            // IllegalArgumentException if this Android rejects the CallStyle; fall back to plain.
            Log.w(TAG, "Call notification failed: ${e.javaClass.simpleName}")
            runCatching {
                if (NotificationCategoryPolicy.allows(NoticeCategory.Chat)) {
                    nm.notify(notificationId(convId), builder.setStyle(null).setFullScreenIntent(null, false).build())
                }
            }
        }
    }

    fun canUseFullScreenIntent(context: Context): Boolean =
        context.declaresPermission(Manifest.permission.USE_FULL_SCREEN_INTENT) &&
            (Build.VERSION.SDK_INT < 34 || context.getSystemService(NotificationManager::class.java).canUseFullScreenIntent())

    /** The intent that opens the caller's chat in the network's own app, or null if it is not installed. */
    private fun nativeIntent(context: Context, network: String, isGroup: Boolean, call: JsonObject): Intent? {
        val pm = context.packageManager
        val pkg = nativeApps[network].orEmpty().firstOrNull { installed(pm, it) } ?: return null
        val uri = if (isGroup) null else when (network) {
            "whatsapp" -> call.str("phone").filter(Char::isDigit).takeIf { it.isNotEmpty() }?.let { "https://wa.me/$it" }
            "telegram" -> call.str("network_user_id").takeIf { it.isNotEmpty() }?.let { "tg://openmessage?user_id=$it" }
            "messenger" -> call.str("network_user_id").takeIf { it.isNotEmpty() }?.let { "fb-messenger://user/$it" }
            else -> null
        }
        val deep = uri?.let { Intent(Intent.ACTION_VIEW, Uri.parse(it)).setPackage(pkg) }
            ?.takeIf { it.resolveActivity(pm) != null }
        return (deep ?: pm.getLaunchIntentForPackage(pkg))?.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
    }

    private fun installed(pm: PackageManager, pkg: String) =
        runCatching { pm.getPackageInfo(pkg, 0) }.isSuccess

    private fun JsonObject.str(key: String) = (this[key] as? JsonPrimitive)?.content.orEmpty()
    private fun JsonObject.long(key: String) = (this[key] as? JsonPrimitive)?.longOrNull
}

/** Dismiss on an incoming-call notification: stops most's ring only; the call itself goes on. */
class CallDismissReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val id = intent.getLongExtra(Notifications.EXTRA_CONVERSATION, 0)
        if (id != 0L) NotificationManagerCompat.from(context).cancel(Calls.notificationId(id))
    }
}
