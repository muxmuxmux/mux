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
 * The full-screen view of a ringing call whose network app is not on this phone (apps.md). most
 * cannot answer it: it shows who is calling and opens the chat or dismisses the ring.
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
        fun stopRing() = NotificationManagerCompat.from(this).cancel(Calls.notificationId(convId))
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
                            "most cannot answer calls. Answer it on a device that has the network's app, or open the chat.",
                            style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center,
                        )
                        Spacer(Modifier.height(32.dp))
                        Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                            OutlinedButton(onClick = { stopRing(); finish() }) { Text("Dismiss") }
                            Button(onClick = {
                                stopRing()
                                startActivity(
                                    Intent(this@IncomingCallActivity, MainActivity::class.java)
                                        .putExtra(Notifications.EXTRA_CONVERSATION, convId)
                                        .putExtra(Notifications.EXTRA_TITLE, title)
                                        .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP),
                                )
                                finish()
                            }) { Text("Open chat") }
                        }
                    }
                }
            }
        }
    }

    companion object {
        const val EXTRA_CALLER = "io.most.app.CALLER"
        const val EXTRA_WHAT = "io.most.app.CALL_WHAT"
    }
}
