package io.most.app

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.app.NotificationManagerCompat
import io.most.shared.MostTheme

/**
 * The full-screen view of a ringing call (apps.md "Android incoming calls"). most never carries the
 * call: Answer opens the network's own app, which answers it, or the chat when that app is not on
 * this phone. Decline only stops most's ring; nothing is sent to the network.
 */
class IncomingCallActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setShowWhenLocked(true)
        setTurnScreenOn(true)
        val convId = intent.getLongExtra(Notifications.EXTRA_CONVERSATION, 0)
        val title = intent.getStringExtra(Notifications.EXTRA_TITLE).orEmpty()
        val caller = intent.getStringExtra(EXTRA_CALLER).orEmpty()
        val what = intent.getStringExtra(EXTRA_WHAT).orEmpty()
        val answerLabel = intent.getStringExtra(EXTRA_ANSWER_LABEL) ?: "Open chat"
        @Suppress("DEPRECATION")
        val handoff = intent.getParcelableExtra<Intent>(EXTRA_HANDOFF)
        fun stopRing() = NotificationManagerCompat.from(this).cancel(Calls.notificationId(convId))
        // The call was answered elsewhere or ended: nothing is ringing any more.
        stopped = object : android.content.BroadcastReceiver() {
            override fun onReceive(context: android.content.Context, intent: Intent) {
                if (intent.getLongExtra(Notifications.EXTRA_CONVERSATION, 0) == convId) finish()
            }
        }.also {
            androidx.core.content.ContextCompat.registerReceiver(this, it, android.content.IntentFilter(Calls.ACTION_STOPPED),
                androidx.core.content.ContextCompat.RECEIVER_NOT_EXPORTED)
        }
        setContent {
            MostTheme {
                Surface(Modifier.fillMaxSize()) {
                    Column(
                        Modifier.fillMaxSize().padding(32.dp),
                        verticalArrangement = Arrangement.Center,
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Text(caller, style = MaterialTheme.typography.headlineMedium, textAlign = TextAlign.Center)
                        Text(what, style = MaterialTheme.typography.titleMedium)
                        Spacer(Modifier.height(16.dp))
                        Text(
                            if (handoff != null) "Answer opens the app, where the call keeps ringing. Decline only stops mux ringing."
                            else "The network's app is not on this phone: answer it on another device, or open the chat.",
                            style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center,
                        )
                        Spacer(Modifier.height(32.dp))
                        Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                            OutlinedButton(onClick = { stopRing(); finish() }) { Text(if (handoff != null) "Decline" else "Dismiss") }
                            Button(onClick = {
                                stopRing()
                                val target = handoff ?: Notifications.conversationIntent(this@IncomingCallActivity, convId, title)
                                runCatching { startActivity(target) }.onFailure {
                                    startActivity(Notifications.conversationIntent(this@IncomingCallActivity, convId, title))
                                }
                                finish()
                            }) { Text(answerLabel) }
                        }
                    }
                }
            }
        }
    }

    private var stopped: android.content.BroadcastReceiver? = null

    override fun onDestroy() {
        stopped?.let { runCatching { unregisterReceiver(it) } }
        super.onDestroy()
    }

    companion object {
        const val EXTRA_CALLER = "io.most.app.CALLER"
        const val EXTRA_WHAT = "io.most.app.CALL_WHAT"
        const val EXTRA_ANSWER_LABEL = "io.most.app.CALL_ANSWER_LABEL"
        const val EXTRA_HANDOFF = "io.most.app.CALL_HANDOFF"
    }
}
