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
        if (startError == null) openProfileOf(intent)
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
        if (id != 0L || openProfileOf(intent)) {
            setIntent(intent)
            recreate()
        }
    }

    /**
     * A profile summary's tap opens the hub with that profile active (apps.md "Android
     * notifications"): it becomes the remembered profile, which the hub reads as it starts.
     */
    private fun openProfileOf(intent: Intent): Boolean {
        val profile = intent.getStringExtra(Notifications.EXTRA_PROFILE) ?: return false
        intent.removeExtra(Notifications.EXTRA_PROFILE)
        return runCatching {
            AndroidCore.callBlocking("prefs.set", kotlinx.serialization.json.buildJsonObject {
                put("key", kotlinx.serialization.json.JsonPrimitive(io.most.shared.ActiveProfilePref))
                put("value", kotlinx.serialization.json.JsonPrimitive(if (profile == io.most.shared.GlobalProfileId) "" else profile))
            })
        }.isSuccess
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
