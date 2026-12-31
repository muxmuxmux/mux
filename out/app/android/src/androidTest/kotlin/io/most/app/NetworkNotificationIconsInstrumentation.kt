package io.most.app

import android.app.Activity
import android.app.Instrumentation
import android.app.Notification
import android.app.NotificationManager
import android.os.Bundle
import android.os.SystemClock
import androidx.core.content.pm.ShortcutManagerCompat
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Reads the actual Android notification and its public version on a disposable emulator. */
class NetworkNotificationIconsInstrumentation : Instrumentation() {
    private val conversationIds = listOf(830_001L, 830_002L, 830_003L)
    private val profile = "notification_icon_fixture"
    private val group = "io.most.app.MESSAGES.$profile"

    override fun onCreate(arguments: Bundle?) {
        super.onCreate(arguments)
        start()
    }

    override fun onStart() {
        var status = Activity.RESULT_CANCELED
        val evidence = Bundle()
        var checkpoint = "isolated-emulator"
        try {
            val qemu = Runtime.getRuntime().exec(arrayOf("getprop", "ro.kernel.qemu"))
                .inputStream.bufferedReader().use { it.readText().trim() }
            check(qemu == "1" && !AndroidCore.hasStore(targetContext))
            val manager = targetContext.getSystemService(NotificationManager::class.java)
            check(manager.areNotificationsEnabled())
            try {
                checkNotNull(NotificationCategoryPolicy.update(JsonObject(emptyMap())))
                checkpoint = "single-network"
                postMessage(conversationIds[0], "whatsapp")
                verifyIcons(awaitSummary("1 conversation"), R.drawable.ic_net_whatsapp)
                val child = awaitNotification { it.group == group && it.shortcutId == "conversation_${conversationIds[0]}" }
                verifyIcons(child, R.drawable.ic_net_whatsapp)

                checkpoint = "two-chats-one-network"
                postMessage(conversationIds[1], "whatsapp")
                verifyIcons(awaitSummary("2 conversations"), R.drawable.ic_net_whatsapp)
                checkpoint = "mixed-networks"
                postMessage(conversationIds[2], "telegram")
                verifyIcons(awaitSummary("3 conversations"), R.drawable.ic_notification)
                checkpoint = "after-dismissing-the-other-network"
                Notifications.dismiss(targetContext, conversationIds[2])
                verifyIcons(awaitSummary("2 conversations"), R.drawable.ic_net_whatsapp)
            } finally {
                conversationIds.forEach { Notifications.dismiss(targetContext, it) }
                manager.activeNotifications.filter { it.notification.group == group }
                    .forEach { manager.cancel(it.tag, it.id) }
                ShortcutManagerCompat.removeLongLivedShortcuts(targetContext, conversationIds.map { "conversation_$it" })
                manager.deleteNotificationChannelGroup("profile_$profile")
            }
            status = Activity.RESULT_OK
        } catch (failure: Exception) {
            evidence.putString("error", failure.javaClass.simpleName)
        }
        evidence.putString("checkpoint", checkpoint)
        evidence.putString("result", if (status == Activity.RESULT_OK) "passed" else "failed")
        finish(status, evidence)
    }

    private fun postMessage(id: Long, network: String) = runOnMainSync {
        Notifications.onItemAdded(targetContext, buildJsonObject {
            put("notify", true)
            put("delivery", "silent")
            put("profile_id", profile)
            put("profile_name", "Notification icon fixture")
            put("conversation", buildJsonObject {
                put("id", id)
                put("network", network)
                put("title", "Fixture conversation $id")
            })
            put("item", buildJsonObject {
                put("id", id)
                put("conversation_id", id)
                put("kind", "message")
                put("ts", System.currentTimeMillis())
                put("sender_name", "Alice")
                put("summary", "Private fixture preview")
            })
        })
    }

    private fun awaitSummary(publicTitle: String): Notification = awaitNotification {
        it.group == group && it.flags and Notification.FLAG_GROUP_SUMMARY != 0 &&
            it.publicVersion?.extras?.getCharSequence(Notification.EXTRA_TITLE)?.toString() == publicTitle
    }

    private fun awaitNotification(matches: (Notification) -> Boolean): Notification {
        val manager = targetContext.getSystemService(NotificationManager::class.java)
        val deadline = SystemClock.elapsedRealtime() + 5_000L
        while (SystemClock.elapsedRealtime() < deadline) {
            manager.activeNotifications.firstOrNull { matches(it.notification) }?.let { return it.notification }
            SystemClock.sleep(50)
        }
        error("Fixture notification did not arrive")
    }

    private fun verifyIcons(notification: Notification, icon: Int) {
        val public = checkNotNull(notification.publicVersion)
        check(notification.smallIcon.resId == icon && public.smallIcon.resId == icon)
        check(public.getLargeIcon() == null)
        check("Private fixture preview" !in public.extras.getCharSequence(Notification.EXTRA_TEXT).toString())
        check("Fixture conversation" !in public.extras.getCharSequence(Notification.EXTRA_TITLE).toString())
    }
}
