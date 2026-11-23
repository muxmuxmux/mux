package io.most.app

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import androidx.core.app.RemoteInput
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

/** Inline reply from a message notification. The text is typed by the user, never automated. */
class ReplyReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val conversationId = intent.getLongExtra(Notifications.EXTRA_CONVERSATION, 0)
        val text = RemoteInput.getResultsFromIntent(intent)?.getCharSequence(Notifications.KEY_REPLY)?.toString()?.trim()
        if (conversationId == 0L || text.isNullOrEmpty()) return
        val pending = goAsync()
        CoroutineScope(Dispatchers.IO).launch {
            try {
                AndroidCore.ensureStarted(context)
                AndroidCore.call("channel.send", buildJsonObject { put("conversation_id", conversationId); put("text", text) })
                AndroidCore.call("channel.mark_read", buildJsonObject { put("conversation_id", conversationId) })
                Notifications.addOwnReply(context, conversationId, text)
            } catch (e: Exception) {
                Log.w("most", "Reply failed", e)
                Notifications.replyFailed(context, conversationId, e.message ?: "send failed")
            } finally {
                pending.finish()
            }
        }
    }
}
