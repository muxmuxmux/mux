package io.most.app

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationChannelGroup
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.BitmapShader
import android.graphics.Canvas
import android.graphics.Paint
import android.graphics.Shader
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.Person
import androidx.core.app.RemoteInput
import androidx.core.content.ContextCompat
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import io.most.shared.Account
import io.most.shared.Conversation
import io.most.shared.Item
import io.most.shared.MostJson
import io.most.shared.UiState
import io.most.shared.networkLabel
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/**
 * Message notifications (apps.md): one MessagingStyle notification per conversation, one channel per
 * source, grouped under a summary, with sender pictures, inline reply and mark read.
 */
object Notifications {
    const val CHANNEL_SERVICE = "service"
    const val CHANNEL_REMINDERS = "reminders"
    const val ONGOING_ID = 1
    private const val SUMMARY_ID = 2
    private const val GROUP_KEY = "io.most.app.MESSAGES"
    private const val CHANNEL_GROUP = "messages"
    const val EXTRA_CONVERSATION = "io.most.app.CONVERSATION"
    const val EXTRA_TITLE = "io.most.app.TITLE"
    const val KEY_REPLY = "reply"
    const val ACTION_REPLY = "io.most.app.REPLY"
    const val ACTION_MARK_READ = "io.most.app.MARK_READ"
    private const val MAX_LINES = 7
    private const val AVATAR_PX = 128
    private val knownNetworks = listOf("whatsapp", "telegram", "messenger", "gmessages", "linkedin", "slack")

    /** Whether MainActivity is in the foreground. */
    @Volatile
    var appResumed = false

    private data class Line(val text: String, val ts: Long, val sender: String?, val senderKey: String?, val avatar: String)
    private val history = HashMap<Long, ArrayDeque<Line>>()
    private val conversations = HashMap<Long, Conversation>()
    /** Conversations just replied to: the read that follows the reply keeps their notification. */
    private val keepOnNextRead = HashSet<Long>()
    private val avatars = object : LinkedHashMap<String, Bitmap?>(32, 0.75f, true) {
        override fun removeEldestEntry(eldest: MutableMap.MutableEntry<String, Bitmap?>?) = size > 64
    }

    fun createChannels(context: Context) {
        val nm = context.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(NotificationChannel(CHANNEL_SERVICE, "Background connection", NotificationManager.IMPORTANCE_MIN).apply {
            description = "Shown while most keeps your networks connected"
            setShowBadge(false)
        })
        nm.createNotificationChannelGroup(NotificationChannelGroup(CHANNEL_GROUP, "Messages"))
        nm.createNotificationChannel(NotificationChannel(CHANNEL_REMINDERS, "Reminders", NotificationManager.IMPORTANCE_HIGH).apply {
            description = "Chats you asked to be reminded about"
        })
        for (n in knownNetworks) ensureChannel(nm, n)
    }

    /** One channel per source; sources beyond the chat networks (email) get theirs when first seen. */
    private fun ensureChannel(nm: NotificationManager, network: String): String {
        val id = "messages_" + network.ifBlank { "other" }
        if (nm.getNotificationChannel(id) == null) {
            nm.createNotificationChannel(NotificationChannel(id, "${networkLabel(network)} messages", NotificationManager.IMPORTANCE_HIGH).apply {
                group = CHANNEL_GROUP
            })
        }
        return id
    }

    // Several accounts on one network (login-and-health.md "Several accounts per network"): each gets
    // its own channel, named after the account. A network with one account keeps its single channel.

    @Volatile
    private var accountsCache: List<Account>? = null

    /** Accounts changed: re-read them on the next notification. */
    fun onAccountsChanged() {
        accountsCache = null
    }

    private fun accounts(): List<Account> = accountsCache ?: runCatching {
        MostJson.decodeFromJsonElement(kotlinx.serialization.serializer<List<Account>>(), AndroidCore.callBlocking("accounts.list", JsonObject(emptyMap())))
    }.getOrDefault(emptyList()).also { accountsCache = it }

    /** The conversation's account when its network has more than one, else null. */
    private fun accountOf(conv: Conversation): Account? {
        val all = accounts()
        if (all.count { it.network == conv.network } < 2) return null
        return all.firstOrNull { it.id == conv.accountId }
    }

    private fun accountName(acc: Account) = acc.remoteName.ifBlank { acc.id.substringAfter(':') }

    private fun ensureAccountChannel(nm: NotificationManager, network: String, acc: Account): String {
        val id = "messages_" + acc.id
        if (nm.getNotificationChannel(id) == null) {
            nm.createNotificationChannel(NotificationChannel(id, "${networkLabel(network)} · ${accountName(acc)} messages", NotificationManager.IMPORTANCE_HIGH).apply {
                group = CHANNEL_GROUP
            })
        }
        return id
    }

    private fun canPost(context: Context) =
        ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) == PackageManager.PERMISSION_GRANTED

    fun onItemAdded(context: Context, evt: JsonObject) {
        if (evt["notify"] != JsonPrimitive(true)) return
        val item = decode<Item>(evt["item"]) ?: return
        val conv = decode<Conversation>(evt["conversation"]) ?: return
        if (item.fromMe) return
        if (appResumed && UiState.visibleConversationId == conv.id) return
        val senderAvatar = (evt["sender_avatar"] as? JsonPrimitive)?.content.orEmpty()
            .ifBlank { if (conv.kind == "dm") conv.avatar else "" }
        val senderKey = (evt["item"] as? JsonObject)?.get("sender_identity_id")?.let { (it as? JsonPrimitive)?.content }
        synchronized(this) {
            val lines = history.getOrPut(conv.id) { ArrayDeque() }
            lines.addLast(Line(item.summary.ifBlank { "New message" }, item.ts, item.senderName.ifBlank { conv.title }, senderKey, senderAvatar))
            while (lines.size > MAX_LINES) lines.removeFirst()
            conversations[conv.id] = conv
        }
        post(context, conv.id, alert = true)
    }

    fun onConversationChanged(context: Context, evt: JsonObject) {
        val conv = decode<Conversation>(evt["conversation"]) ?: return
        if (conv.unreadCount != 0) return
        if (synchronized(this) { keepOnNextRead.remove(conv.id) }) return
        dismiss(context, conv.id)
    }

    /** Read here or on another device: the notification goes away. */
    fun dismiss(context: Context, conversationId: Long) {
        val removed = synchronized(this) { keepOnNextRead.remove(conversationId); history.remove(conversationId) != null }
        NotificationManagerCompat.from(context).cancel(notificationId(conversationId))
        if (removed) postSummary(context)
    }

    fun addOwnReply(context: Context, conversationId: Long, text: String) {
        synchronized(this) {
            val lines = history[conversationId] ?: return
            lines.addLast(Line(text, System.currentTimeMillis(), null, null, ""))
            while (lines.size > MAX_LINES) lines.removeFirst()
            keepOnNextRead += conversationId
        }
        post(context, conversationId, alert = false)
    }

    fun replyFailed(context: Context, conversationId: Long, error: String) {
        synchronized(this) {
            val lines = history[conversationId] ?: return
            lines.addLast(Line("Reply not sent: $error", System.currentTimeMillis(), null, null, ""))
        }
        post(context, conversationId, alert = false)
    }

    /** A reminder came due (views.md "Reminders and snooze"): name the chat; tapping opens it. */
    fun onReminder(context: Context, evt: JsonObject) {
        if (!canPost(context)) return
        val title = (evt["title"] as? JsonPrimitive)?.content.orEmpty().ifBlank { "A chat" }
        val conversationId = (evt["conversation_id"] as? JsonPrimitive)?.content?.toLongOrNull() ?: return
        val threadId = (evt["thread_id"] as? JsonPrimitive)?.content.orEmpty()
        val open = Intent(context, MainActivity::class.java)
            .setAction(Intent.ACTION_VIEW)
            .putExtra(EXTRA_CONVERSATION, conversationId)
            .putExtra(EXTRA_TITLE, title)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        val id = 500_000 + (threadId.hashCode() and 0xffff)
        val n = NotificationCompat.Builder(context, CHANNEL_REMINDERS)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle("Reminder: $title")
            .setContentText("You asked to be reminded about this chat")
            .setCategory(NotificationCompat.CATEGORY_REMINDER)
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, id, open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .apply { avatarIcon(context, (evt["avatar"] as? JsonPrimitive)?.content.orEmpty())?.let { setLargeIcon(it.toIcon(context)) } }
            .build()
        try {
            NotificationManagerCompat.from(context).notify(id, n)
        } catch (e: SecurityException) {
        }
    }

    private fun notificationId(conversationId: Long) = (1000 + conversationId).toInt()

    private fun shortcutId(conversationId: Long) = "conversation_$conversationId"

    private fun openIntent(context: Context, conv: Conversation) =
        Intent(context, MainActivity::class.java)
            .setAction(Intent.ACTION_VIEW)
            .putExtra(EXTRA_CONVERSATION, conv.id)
            .putExtra(EXTRA_TITLE, conv.title)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)

    private fun post(context: Context, conversationId: Long, alert: Boolean) {
        if (!canPost(context)) return
        val (conv, lines) = synchronized(this) { conversations[conversationId] to history[conversationId]?.toList() }
        if (conv == null || lines.isNullOrEmpty()) return
        val nm = context.getSystemService(NotificationManager::class.java)
        val account = accountOf(conv)
        val channel = if (account != null) ensureAccountChannel(nm, conv.network, account) else ensureChannel(nm, conv.network)
        val isGroup = conv.kind != "dm"
        val convIcon = avatarIcon(context, conv.avatar)

        val me = Person.Builder().setName("You").setKey("me").build()
        val style = NotificationCompat.MessagingStyle(me)
            .setConversationTitle(if (isGroup) conv.title else null)
            .setGroupConversation(isGroup)
        val people = HashMap<String, Person>()
        for (l in lines) {
            val sender = l.sender?.let { name ->
                val key = l.senderKey ?: name
                people.getOrPut(key) {
                    Person.Builder().setName(name).setKey(key).setIcon(avatarIcon(context, l.avatar)).build()
                }
            }
            style.addMessage(NotificationCompat.MessagingStyle.Message(l.text, l.ts, sender))
        }

        // A long-lived shortcut puts the notification in Android's Conversations section.
        val shortcut = ShortcutInfoCompat.Builder(context, shortcutId(conv.id))
            .setShortLabel(conv.title.ifBlank { networkLabel(conv.network) })
            .setLongLived(true)
            .setIntent(openIntent(context, conv))
            .setIcon(convIcon ?: IconCompat.createWithResource(context, R.drawable.ic_launcher))
            .apply { if (!isGroup) people.values.firstOrNull()?.let { setPerson(it) } }
            .build()
        runCatching { ShortcutManagerCompat.pushDynamicShortcut(context, shortcut) }

        val requestCode = conversationId.toInt()
        val openPi = PendingIntent.getActivity(context, requestCode, openIntent(context, conv),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        // RemoteInput needs a mutable PendingIntent. The receiver sends only what the user typed and
        // only when the user taps send; generated (smart) replies are off.
        val replyPi = PendingIntent.getBroadcast(
            context, requestCode,
            Intent(context, ReplyReceiver::class.java).setAction(ACTION_REPLY).putExtra(EXTRA_CONVERSATION, conversationId),
            PendingIntent.FLAG_MUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val reply = NotificationCompat.Action.Builder(0, "Reply", replyPi)
            .addRemoteInput(RemoteInput.Builder(KEY_REPLY).setLabel("Reply").build())
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY)
            .setAllowGeneratedReplies(false)
            .setShowsUserInterface(false)
            .build()
        val markReadPi = PendingIntent.getBroadcast(
            context, requestCode,
            Intent(context, ReplyReceiver::class.java).setAction(ACTION_MARK_READ).putExtra(EXTRA_CONVERSATION, conversationId),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        val markRead = NotificationCompat.Action.Builder(0, "Mark read", markReadPi)
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_MARK_AS_READ)
            .setShowsUserInterface(false)
            .build()

        val n = NotificationCompat.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_notification)
            .setStyle(style)
            .setContentTitle(conv.title)
            .setContentIntent(openPi)
            .setAutoCancel(true)
            .setOnlyAlertOnce(!alert)
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setSubText(networkLabel(conv.network) + (account?.let { " · " + accountName(it) } ?: ""))
            .setShortcutId(shortcut.id)
            .setGroup(GROUP_KEY)
            .setWhen(lines.last().ts)
            .setNumber(lines.size)
            .apply { if (isGroup && convIcon != null) setLargeIcon(convIcon.toIcon(context)) }
            .addAction(reply)
            .addAction(markRead)
            .build()
        try {
            NotificationManagerCompat.from(context).notify(notificationId(conversationId), n)
        } catch (e: SecurityException) {
            // Permission revoked between the check and the post.
        }
        postSummary(context)
    }

    /** The group summary: shown while any conversation has a notification, so they stack. */
    private fun postSummary(context: Context) {
        val active = synchronized(this) { history.keys.mapNotNull { conversations[it] } }
        val nmc = NotificationManagerCompat.from(context)
        if (active.isEmpty()) {
            nmc.cancel(SUMMARY_ID)
            return
        }
        if (!canPost(context)) return
        val nm = context.getSystemService(NotificationManager::class.java)
        val inbox = NotificationCompat.InboxStyle()
        active.sortedByDescending { it.lastActivityTs }.take(6).forEach { inbox.addLine(it.title) }
        val summary = NotificationCompat.Builder(context, ensureChannel(nm, active.first().network))
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle("${active.size} conversations")
            .setStyle(inbox)
            .setGroup(GROUP_KEY)
            .setGroupSummary(true)
            .setGroupAlertBehavior(NotificationCompat.GROUP_ALERT_CHILDREN)
            .setOnlyAlertOnce(true)
            .setAutoCancel(true)
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setContentIntent(PendingIntent.getActivity(context, 0, Intent(context, MainActivity::class.java),
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .build()
        try {
            nmc.notify(SUMMARY_ID, summary)
        } catch (e: SecurityException) {
        }
    }

    /** A round picture from the core's media cache, or null to let Android draw the initial. */
    fun avatarIcon(context: Context, uri: String): IconCompat? {
        if (uri.isBlank()) return null
        val cached = synchronized(avatars) { if (avatars.containsKey(uri)) return@synchronized avatars[uri] to true else null to false }
        val bitmap = if (cached.second) cached.first else loadAvatar(context, uri).also { b -> synchronized(avatars) { avatars[uri] = b } }
        return bitmap?.let { IconCompat.createWithBitmap(it) }
    }

    private fun loadAvatar(context: Context, uri: String): Bitmap? = runCatching {
        AndroidCore.ensureStarted(context)
        val res = AndroidCore.callBlocking("media.path", buildJsonObject { put("uri", uri) }) as? JsonObject
        val path = (res?.get("path") as? JsonPrimitive)?.content ?: return null
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeFile(path, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        var sample = 1
        while (minOf(bounds.outWidth, bounds.outHeight) / (sample * 2) >= AVATAR_PX) sample *= 2
        val src = BitmapFactory.decodeFile(path, BitmapFactory.Options().apply { inSampleSize = sample }) ?: return null
        circle(src)
    }.getOrNull()

    private fun circle(src: Bitmap): Bitmap {
        val size = minOf(src.width, src.height, AVATAR_PX)
        val out = Bitmap.createBitmap(size, size, Bitmap.Config.ARGB_8888)
        val scale = size.toFloat() / minOf(src.width, src.height)
        val shader = BitmapShader(src, Shader.TileMode.CLAMP, Shader.TileMode.CLAMP).apply {
            val m = android.graphics.Matrix()
            m.setScale(scale, scale)
            m.postTranslate((size - src.width * scale) / 2f, (size - src.height * scale) / 2f)
            setLocalMatrix(m)
        }
        Canvas(out).drawCircle(size / 2f, size / 2f, size / 2f, Paint(Paint.ANTI_ALIAS_FLAG).apply { this.shader = shader })
        return out
    }

    private inline fun <reified T> decode(el: JsonElement?): T? =
        el?.let { runCatching { MostJson.decodeFromJsonElement(kotlinx.serialization.serializer<T>(), it) }.getOrNull() }
}
