package io.most.app

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.Person
import androidx.core.app.RemoteInput
import androidx.core.content.ContextCompat
import io.most.shared.Conversation
import io.most.shared.Item
import io.most.shared.MostJson
import io.most.shared.UiState
import io.most.shared.networkLabel
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

/** MessagingStyle notifications with inline reply, one channel per source network (apps.md). */
object Notifications {
    const val CHANNEL_SERVICE = "service"
    const val ONGOING_ID = 1
    const val EXTRA_CONVERSATION = "io.most.app.CONVERSATION"
    const val EXTRA_TITLE = "io.most.app.TITLE"
    const val KEY_REPLY = "reply"
    private const val MAX_LINES = 7
    private val networks = listOf("whatsapp", "telegram", "messenger", "gmessages")

    /** Whether MainActivity is in the foreground. */
    @Volatile
    var appResumed = false

    private data class Line(val text: String, val ts: Long, val sender: String?)
    private val history = HashMap<Long, ArrayDeque<Line>>()
    private val titles = HashMap<Long, Conversation>()

    fun createChannels(context: Context) {
        val nm = context.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL_SERVICE, "Background connection", NotificationManager.IMPORTANCE_MIN).apply {
            description = "Shown while most keeps your networks connected"
            setShowBadge(false)
        })
        for (n in networks) {
            nm.createNotificationChannel(NotificationChannel(channelFor(n), "${networkLabel(n)} messages", NotificationManager.IMPORTANCE_HIGH))
        }
    }

    private fun channelFor(network: String) = "messages_" + network

    private fun canPost(context: Context) =
        ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

    fun onItemAdded(context: Context, evt: JsonObject) {
        if (evt["notify"] != JsonPrimitive(true)) return
        val item = decode<Item>(evt["item"]) ?: return
        val conv = decode<Conversation>(evt["conversation"]) ?: return
        if (item.fromMe) return
        if (appResumed && UiState.visibleConversationId == conv.id) return
        synchronized(this) {
            val lines = history.getOrPut(conv.id) { ArrayDeque() }
            lines.addLast(Line(item.summary.ifBlank { "New message" }, item.ts, item.senderName.ifBlank { conv.title }))
            while (lines.size > MAX_LINES) lines.removeFirst()
            titles[conv.id] = conv
        }
        post(context, conv.id, alert = true)
    }

    fun onConversationChanged(context: Context, evt: JsonObject) {
        val conv = decode<Conversation>(evt["conversation"]) ?: return
        if (conv.unreadCount == 0) {
            // Read here or on another device.
            synchronized(this) { history.remove(conv.id) }
            NotificationManagerCompat.from(context).cancel(notificationId(conv.id))
        }
    }

    fun addOwnReply(context: Context, conversationId: Long, text: String) {
        synchronized(this) {
            val lines = history[conversationId] ?: return
            lines.addLast(Line(text, System.currentTimeMillis(), null))
            while (lines.size > MAX_LINES) lines.removeFirst()
        }
        post(context, conversationId, alert = false)
    }

    fun replyFailed(context: Context, conversationId: Long, error: String) {
        synchronized(this) {
            val lines = history[conversationId] ?: return
            lines.addLast(Line("Reply not sent: $error", System.currentTimeMillis(), null))
        }
        post(context, conversationId, alert = false)
    }

    private fun notificationId(conversationId: Long) = (1000 + conversationId).toInt()

    private fun post(context: Context, conversationId: Long, alert: Boolean) {
        if (!canPost(context)) return
        val (conv, lines) = synchronized(this) { titles[conversationId] to history[conversationId]?.toList() }
        if (conv == null || lines.isNullOrEmpty()) return
        val me = Person.Builder().setName("You").build()
        val style = NotificationCompat.MessagingStyle(me)
            .setConversationTitle(if (conv.kind == "dm") null else conv.title)
            .setGroupConversation(conv.kind != "dm")
        for (l in lines) {
            val sender = l.sender?.let { Person.Builder().setName(it).build() }
            style.addMessage(NotificationCompat.MessagingStyle.Message(l.text, l.ts, sender))
        }
        val open = Intent(context, MainActivity::class.java)
            .putExtra(EXTRA_CONVERSATION, conversationId)
            .putExtra(EXTRA_TITLE, conv.title)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        val openPi = PendingIntent.getActivity(context, conversationId.toInt(), open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        val replyPi = PendingIntent.getBroadcast(
            context, conversationId.toInt(),
            Intent(context, ReplyReceiver::class.java).putExtra(EXTRA_CONVERSATION, conversationId),
            PendingIntent.FLAG_MUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val reply = NotificationCompat.Action.Builder(0, "Reply", replyPi)
            .addRemoteInput(RemoteInput.Builder(KEY_REPLY).setLabel("Reply").build())
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY)
            .setShowsUserInterface(false)
            .build()
        val n = NotificationCompat.Builder(context, channelFor(conv.network).takeIf { conv.network in networks } ?: CHANNEL_SERVICE)
            .setSmallIcon(R.drawable.ic_notification)
            .setStyle(style)
            .setContentTitle(conv.title)
            .setContentIntent(openPi)
            .setAutoCancel(true)
            .setOnlyAlertOnce(!alert)
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setSubText(networkLabel(conv.network))
            .addAction(reply)
            .build()
        try {
            NotificationManagerCompat.from(context).notify(notificationId(conversationId), n)
        } catch (e: SecurityException) {
            // Permission revoked between the check and the post.
        }
    }

    private inline fun <reified T> decode(el: JsonElement?): T? =
        el?.let { runCatching { MostJson.decodeFromJsonElement(kotlinx.serialization.serializer<T>(), it) }.getOrNull() }
}
