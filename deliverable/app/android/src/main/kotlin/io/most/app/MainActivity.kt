package io.most.app

import android.Manifest
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.material3.Text
import androidx.core.content.ContextCompat
import io.most.shared.App
import io.most.shared.Screen
import io.most.shared.requestBatteryExemption

class MainActivity : ComponentActivity() {
    private val notificationPermission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { }
    // Asked only after a "Use phone contacts" tap (contacts.md).
    private val contactsPermission = registerForActivityResult(ActivityResultContracts.RequestPermission()) { PhoneContacts.start(this) }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        val startError = try {
            AndroidCore.ensureStarted(this)
            null
        } catch (e: Exception) {
            e.message ?: "core failed to start"
        }
        MostService.start(this)
        firstRunPrompts()
        if (startError == null) {
            io.most.shared.PhoneContactsHook.request = { contactsPermission.launch(android.Manifest.permission.READ_CONTACTS) }
            PhoneContacts.start(this)
        }
        val start = intent.getLongExtra(Notifications.EXTRA_CONVERSATION, 0).takeIf { it != 0L }?.let {
            Screen.Channel(it, intent.getStringExtra(Notifications.EXTRA_TITLE).orEmpty())
        }
        setContent {
            if (startError != null) Text("most could not start: $startError") else App(AndroidCore, start)
        }
    }

    override fun onResume() {
        super.onResume()
        Notifications.appResumed = true
    }

    override fun onPause() {
        Notifications.appResumed = false
        super.onPause()
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        val id = intent.getLongExtra(Notifications.EXTRA_CONVERSATION, 0)
        if (id != 0L) {
            setIntent(intent)
            recreate()
        }
    }

    /** First run: ask for notifications and the battery-optimization exemption (apps.md). */
    private fun firstRunPrompts() {
        val prefs = getSharedPreferences("most", Context.MODE_PRIVATE)
        if (Build.VERSION.SDK_INT >= 33 &&
            ContextCompat.checkSelfPermission(this, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
        ) {
            notificationPermission.launch(Manifest.permission.POST_NOTIFICATIONS)
        }
        if (!prefs.getBoolean("asked_battery", false)) {
            prefs.edit().putBoolean("asked_battery", true).apply()
            requestBatteryExemption(this)
        }
    }
}
