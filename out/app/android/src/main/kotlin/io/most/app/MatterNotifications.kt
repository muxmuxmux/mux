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
import androidx.core.content.ContextCompat
import io.most.shared.matterNotificationRequest
import io.most.shared.request
import io.most.shared.rethrowCancellation
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

internal object MatterNotifications {
    const val EXTRA_LINK = "io.most.app.MATTER_NOTIFICATION_LINK"
    private const val channel = "mux_ai_matters"
    private val tokenShape = Regex("[a-f0-9]{32}")

    @Serializable
    private data class Preview(val title: String, val body: String, val silent: Boolean = false)

    suspend fun post(context: Context, event: JsonObject) {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) return
        val target = matterNotificationRequest((event["link"] as? JsonPrimitive)?.content) ?: return
        val token = (event["token"] as? JsonPrimitive)?.content?.takeIf(tokenShape::matches) ?: return
        val preview = try {
            AndroidCore.request<Preview?>("followups.notification.preview", buildJsonObject { put("token", token) })
        } catch (error: Exception) {
            error.rethrowCancellation()
            return
        } ?: return
        val manager = context.getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(channel) == null) {
            manager.createNotificationChannel(NotificationChannel(channel, "Matter notifications", NotificationManager.IMPORTANCE_DEFAULT))
        }
        val open = Intent(context, MainActivity::class.java)
            .setAction(Intent.ACTION_VIEW)
            .setData(android.net.Uri.parse("most://matter-notification/$token"))
            .putExtra(Notifications.EXTRA_SCREEN, "matter_notification")
            .putExtra(Notifications.EXTRA_TAP, token)
            .putExtra(EXTRA_LINK, target.link)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
        val generic = NotificationCompat.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle("Mux AI")
            .setContentText("Open Matter")
            .build()
        val alert = NotificationCompat.Builder(context, channel)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(preview.title)
            .setContentText(preview.body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(preview.body))
            .setVisibility(NotificationCompat.VISIBILITY_PRIVATE)
            .setPublicVersion(generic)
            .setSilent(preview.silent)
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, token.hashCode(), open,
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .build()
        try {
            NotificationManagerCompat.from(context).notify("matter:$token", 1, alert)
        } catch (_: SecurityException) {
            // The OS may revoke permission between the initial check and submission.
        }
    }
}
