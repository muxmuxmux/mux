package io.most.app

import android.app.Activity
import android.app.KeyguardManager
import android.app.PendingIntent
import android.content.ClipData
import android.content.ClipDescription
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PersistableBundle
import android.widget.Toast
import androidx.core.app.NotificationCompat
import io.most.shared.OneTimeCode
import io.most.shared.expiresInText
import java.util.UUID

internal fun matchesNotificationCode(code: OneTimeCode, itemId: Long, conversationId: Long, network: String, now: Long) =
    itemId > 0 && conversationId > 0 && code.itemId == itemId && code.conversationId == conversationId &&
        code.network == network && !code.expired(now)

/** A fresh code belonging to one line in a conversation notification. */
internal class NotificationCode(val code: OneTimeCode, val copied: Boolean) {
    fun text(now: Long) = listOf(code.display, code.source, if (copied) "Copied" else expiresInText(code.expiresAt, now))
        .filter { it.isNotBlank() }.joinToString(" · ")
}

object CodeNotifications {
    const val EXTRA_CODE = "io.most.app.CODE"
    const val EXTRA_LABEL = "io.most.app.CODE_LABEL"
    const val EXTRA_ITEM = "io.most.app.CODE_ITEM"
    const val EXTRA_NOTIFICATION = "io.most.app.CODE_NOTIFICATION"
    private const val CLIP_WRITE_MARKER = "io.most.app.CODE_CLIP_WRITE"
    const val COPY = "io.most.app.COPY_CODE"
    const val CORRECT = "io.most.app.CORRECT_CODE"

    @Volatile
    var muxWindowFocused = false

    fun unlocked(context: Context) =
        context.getSystemService(KeyguardManager::class.java)?.isKeyguardLocked == false

    internal fun forNotification(context: Context, code: OneTimeCode): NotificationCode {
        val copied = code.autoCopy && Notifications.appResumed && muxWindowFocused && unlocked(context) &&
            copySensitive(context, code.code, code.issuer.ifBlank { "One-time code" }, verifyWrite = true)
        return NotificationCode(code, copied)
    }

    internal fun addActions(builder: NotificationCompat.Builder, context: Context, notificationId: Int, offer: NotificationCode) {
        val code = offer.code
        fun launch(action: String): PendingIntent {
            val intent = Intent(context, CopyCodeActivity::class.java)
                .setAction(action)
                .setData(Uri.parse("most://code-action/$notificationId/${code.itemId}"))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_NO_HISTORY or Intent.FLAG_ACTIVITY_EXCLUDE_FROM_RECENTS)
                .putExtra(EXTRA_ITEM, code.itemId)
                .putExtra(EXTRA_NOTIFICATION, notificationId)
            return PendingIntent.getActivity(context, 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
        }
        builder.addExtras(android.os.Bundle().apply { putLong(EXTRA_ITEM, code.itemId) })
        if (!offer.copied) builder.addAction(0, "Copy code", launch(COPY))
        builder.addAction(0, "Not a code", launch(CORRECT))
    }

    internal fun correctionIntent(context: Context, itemId: Long): Intent =
        Intent(context, MainActivity::class.java)
            .setAction(Intent.ACTION_VIEW)
            .setData(Uri.parse("most://code/$itemId?not"))
            .putExtra(Notifications.EXTRA_SCREEN, "otp_not")
            .putExtra(EXTRA_ITEM, itemId)
            .putExtra(Notifications.EXTRA_TAP, UUID.randomUUID().toString())
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)

    /** Android can silently ignore a write. Check only our new entry's metadata while focused. */
    fun copySensitive(context: Context, code: String, label: String, verifyWrite: Boolean = false): Boolean = try {
        val cm = context.getSystemService(ClipboardManager::class.java)
        val marker = if (verifyWrite) UUID.randomUUID().toString() else null
        val clip = ClipData.newPlainText(label, code)
        clip.description.extras = PersistableBundle().apply {
            if (Build.VERSION.SDK_INT >= 33) putBoolean(ClipDescription.EXTRA_IS_SENSITIVE, true)
            else putBoolean("android.content.extra.IS_SENSITIVE", true)
            marker?.let { putString(CLIP_WRITE_MARKER, it) }
        }
        cm.setPrimaryClip(clip)
        marker == null || cm.primaryClipDescription?.extras?.getString(CLIP_WRITE_MARKER) == marker
    } catch (e: Exception) {
        false
    }
}

/** Runs a notification action when Android gives this private activity focus. */
class CopyCodeActivity : Activity() {
    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (!hasFocus || isFinishing) return
        val item = intent.getLongExtra(CodeNotifications.EXTRA_ITEM, 0)
        if (item != 0L) {
            val notification = intent.getIntExtra(CodeNotifications.EXTRA_NOTIFICATION, 0)
            val offer = Notifications.currentCodeAction(this, notification, item)
            if (offer == null) {
                Toast.makeText(this, "Code no longer available", Toast.LENGTH_SHORT).show()
            } else if (CodeNotifications.unlocked(this)) {
                if (intent.action == CodeNotifications.CORRECT) {
                    startActivity(CodeNotifications.correctionIntent(this, item))
                } else if (intent.action == CodeNotifications.COPY && !offer.copied) {
                    val ok = copy(offer.code.code, offer.code.issuer.ifBlank { "One-time code" }, "Code copied")
                    if (ok) Notifications.updateCode(this, item, copied = true)
                }
            }
        } else {
            // A Live Update's Copy (a tracking number or booking code) names no item.
            val code = intent.getStringExtra(CodeNotifications.EXTRA_CODE).orEmpty()
            if (code.isNotEmpty()) copy(code, intent.getStringExtra(CodeNotifications.EXTRA_LABEL).orEmpty(), "Copied")
        }
        finish()
        @Suppress("DEPRECATION")
        overridePendingTransition(0, 0)
    }

    private fun copy(code: String, label: String, confirmation: String): Boolean {
        val ok = CodeNotifications.copySensitive(this, code, label, verifyWrite = true)
        if (ok && Build.VERSION.SDK_INT < 33) Toast.makeText(this, confirmation, Toast.LENGTH_SHORT).show()
        if (!ok) Toast.makeText(this, "Could not copy", Toast.LENGTH_SHORT).show()
        return ok
    }
}
