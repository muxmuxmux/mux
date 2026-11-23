package io.most.shared

import android.annotation.SuppressLint
import android.app.ActivityManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Card
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalLifecycleOwner
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.core.app.NotificationManagerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver

// The connection doctor (login-and-health.md): the battery and background settings the core needs to
// stay connected, each with a link to the setting that fixes it.

private enum class CheckState { Pass, Fail, Manual, ManualDone }

private class DoctorCheck(
    val id: String,
    val title: String,
    val detail: String,
    val state: CheckState,
    val fixLabel: String,
    val fix: (Context) -> Unit,
    /** A second way in, for when One UI opens a different page than [fix] aims for. */
    val altFixLabel: String? = null,
    val altFix: ((Context) -> Unit)? = null,
)

private const val DOCTOR_PREFS = "most_doctor"

private fun isSamsung() = Build.MANUFACTURER.equals("samsung", ignoreCase = true)

private fun pkgUri(context: Context) = Uri.parse("package:" + context.packageName)

/** Opens the first intent that resolves and starts; the app's info page is the last resort. */
private fun openFirst(context: Context, vararg intents: Intent) {
    for (intent in intents.toList() + appDetails(context)) {
        try {
            context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            return
        } catch (e: Exception) {
            // ActivityNotFoundException or SecurityException (not exported on this build): try the next.
        }
    }
}

private fun appDetails(context: Context) = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, pkgUri(context))

/** The app's own battery page (Unrestricted / Optimized / Restricted on Android 12+ and One UI). */
private fun appBatteryPage(context: Context) =
    Intent("android.settings.VIEW_ADVANCED_POWER_USAGE_DETAIL", pkgUri(context))

// One UI's Device care pages are not public API and their component names differ between One UI
// versions, so each target tries several before falling back. [unverified on every One UI version]
private const val SAMSUNG_DEVICE_CARE = "com.samsung.android.lool"

/**
 * Never sleeping apps. The checkable app list opens Sleeping apps by default; its activity_type
 * extra picks the list, and 2 is Never sleeping apps. [unverified]
 */
private fun samsungNeverSleeping(): Array<Intent> = arrayOf(
    Intent("com.samsung.android.sm.ACTION_OPEN_CHECKABLE_LISTACTIVITY").setPackage(SAMSUNG_DEVICE_CARE).putExtra("activity_type", 2),
    Intent().setComponent(ComponentName(SAMSUNG_DEVICE_CARE, "com.samsung.android.sm.battery.ui.usage.CheckableAppListActivity"))
        .putExtra("activity_type", 2),
    *samsungBackgroundLimits(),
)

/** Battery → Background usage limits, where "Put unused apps to sleep" is; else the Battery page. */
private fun samsungBackgroundLimits(): Array<Intent> = arrayOf(
    Intent().setComponent(ComponentName(SAMSUNG_DEVICE_CARE, "com.samsung.android.sm.battery.ui.setting.BackgroundUsageLimitActivity")),
    Intent().setComponent(ComponentName(SAMSUNG_DEVICE_CARE, "com.samsung.android.sm.battery.ui.usage.BackgroundUsageLimitActivity")),
    *samsungBatteryPage(),
)

/** Device care's Battery page, one tap away from Background usage limits. */
private fun samsungBatteryPage(): Array<Intent> = arrayOf(
    Intent().setComponent(ComponentName(SAMSUNG_DEVICE_CARE, "com.samsung.android.sm.battery.ui.BatteryActivity")),
    Intent().setComponent(ComponentName(SAMSUNG_DEVICE_CARE, "com.samsung.android.sm.ui.battery.BatteryActivity")),
    Intent(Intent.ACTION_POWER_USAGE_SUMMARY),
)

@SuppressLint("BatteryLife")
fun requestBatteryExemption(context: Context) {
    openFirst(
        context,
        Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, pkgUri(context)),
        appBatteryPage(context),
        Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS),
    )
}

private fun batteryExempt(context: Context) =
    (context.getSystemService(Context.POWER_SERVICE) as PowerManager).isIgnoringBatteryOptimizations(context.packageName)

private fun backgroundRestricted(context: Context) =
    (context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager).isBackgroundRestricted

private fun doctorChecks(context: Context): List<DoctorCheck> {
    val samsung = isSamsung()
    val prefs = context.getSharedPreferences(DOCTOR_PREFS, Context.MODE_PRIVATE)
    fun manual(id: String) = if (prefs.getBoolean(id, false)) CheckState.ManualDone else CheckState.Manual
    val checks = mutableListOf<DoctorCheck>()

    val exempt = batteryExempt(context)
    val restricted = backgroundRestricted(context)
    val batteryOk = exempt && !restricted
    checks += DoctorCheck(
        id = "battery",
        title = if (samsung) "Battery is Unrestricted" else "Battery optimization is off",
        detail = when {
            batteryOk -> "most may keep its connections open in the background."
            samsung -> (if (restricted) "Battery for most is Restricted, so One UI stops its connections." else "Battery for most is Optimized, so One UI pauses its connections.") +
                "\n1. Tap Set Unrestricted." +
                (if (!exempt) "\n2. If Android asks to let most always run in the background, tap Allow." else "") +
                "\n${if (exempt) 2 else 3}. If most's Battery page opens instead, choose Unrestricted." +
                "\nBy hand: Settings → Apps → most → Battery → Unrestricted."
            restricted -> "Background activity is restricted, so Android stops most's connections. " +
                "Open most's battery page and allow background activity."
            else -> "Android may pause most's connections to save battery. Allow most to ignore battery optimization."
        },
        state = if (batteryOk) CheckState.Pass else CheckState.Fail,
        fixLabel = if (samsung) "Set Unrestricted" else "Allow",
        fix = { ctx -> if (restricted && exempt) openFirst(ctx, appBatteryPage(ctx)) else requestBatteryExemption(ctx) },
    )

    if (samsung) {
        checks += DoctorCheck(
            id = "samsung_never_sleeping",
            title = "most is in Never sleeping apps",
            detail = "One UI does not let apps read this list, so add most by hand and mark it done:" +
                "\n1. Tap Open Never sleeping apps. If another page opens, go to Settings → Battery → " +
                "Background usage limits → Never sleeping apps." +
                "\n2. The list starts empty. Tap + (Add apps) at the top." +
                "\n3. Find most, tick it and tap Add. most now shows in the list." +
                "\n4. If most is in Sleeping apps or Deep sleeping apps, remove it there." +
                "\n5. Come back here and tap Mark done.",
            state = manual("samsung_never_sleeping"),
            fixLabel = "Open Never sleeping apps",
            fix = { ctx -> openFirst(ctx, *samsungNeverSleeping()) },
            altFixLabel = "Open Battery",
            altFix = { ctx -> openFirst(ctx, *samsungBatteryPage()) },
        )
        checks += DoctorCheck(
            id = "samsung_unused_sleep",
            title = "\"Put unused apps to sleep\" is off",
            detail = "One UI does not let apps read this switch, so check it by hand and mark it done:" +
                "\n1. Tap Open Background usage limits. If another page opens, go to Settings → Battery → " +
                "Background usage limits." +
                "\n2. Turn off \"Put unused apps to sleep\". If you keep it on, most must be in Never sleeping apps." +
                "\n3. Come back here and tap Mark done.",
            state = manual("samsung_unused_sleep"),
            fixLabel = "Open Background usage limits",
            fix = { ctx -> openFirst(ctx, *samsungBackgroundLimits()) },
            altFixLabel = "Open Battery",
            altFix = { ctx -> openFirst(ctx, *samsungBatteryPage()) },
        )
    }

    if (Build.VERSION.SDK_INT >= 30) {
        // True when the user turned "Remove permissions if app is unused" (app hibernation) off for most.
        val exemptFromHibernation = context.packageManager.isAutoRevokeWhitelisted
        checks += DoctorCheck(
            id = "unused_permissions",
            title = "\"Remove permissions if app is unused\" is off",
            detail = if (exemptFromHibernation) "Android keeps most's permissions even if you don't open it for a while."
            else "If you don't open most for a few months, Android removes its permissions and may stop it. Turn this off in most's app info.",
            state = if (exemptFromHibernation) CheckState.Pass else CheckState.Fail,
            fixLabel = "Open app info",
            fix = { ctx -> openFirst(ctx, Intent(Intent.ACTION_AUTO_REVOKE_PERMISSIONS, pkgUri(ctx))) },
        )
    }

    val notifications = NotificationManagerCompat.from(context).areNotificationsEnabled()
    checks += DoctorCheck(
        id = "notifications",
        title = "Notifications are allowed",
        detail = if (notifications) "New messages can alert you." else "most cannot show new messages or its connection notice.",
        state = if (notifications) CheckState.Pass else CheckState.Fail,
        fixLabel = "Allow notifications",
        fix = { ctx ->
            openFirst(ctx, Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, ctx.packageName))
        },
    )

    if (Build.VERSION.SDK_INT >= 34) {
        val nm = context.getSystemService(android.app.NotificationManager::class.java)
        val fsi = nm.canUseFullScreenIntent()
        checks += DoctorCheck(
            id = "full_screen",
            title = "Full-screen notifications are allowed",
            detail = if (fsi) "An incoming call can show over the lock screen."
            else "Incoming calls show only as a notification. Turn on \"Full-screen notifications\" for most.",
            state = if (fsi) CheckState.Pass else CheckState.Fail,
            fixLabel = "Allow full screen",
            fix = { ctx -> openFirst(ctx, Intent(Settings.ACTION_MANAGE_APP_USE_FULL_SCREEN_INTENT, pkgUri(ctx))) },
        )
    }

    val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
    val dataRestricted = cm.restrictBackgroundStatus == ConnectivityManager.RESTRICT_BACKGROUND_STATUS_ENABLED
    checks += DoctorCheck(
        id = "data_saver",
        title = "Data Saver does not limit most",
        detail = if (dataRestricted) "Data Saver blocks most's background data on mobile networks. Allow unrestricted data for most."
        else "most may use data in the background.",
        state = if (dataRestricted) CheckState.Fail else CheckState.Pass,
        fixLabel = "Allow background data",
        fix = { ctx -> openFirst(ctx, Intent(Settings.ACTION_IGNORE_BACKGROUND_DATA_RESTRICTIONS_SETTINGS, pkgUri(ctx))) },
    )

    // Phone contacts are opt-in (contacts.md), so this check never asks for attention on its own.
    val contacts = context.checkSelfPermission(android.Manifest.permission.READ_CONTACTS) == android.content.pm.PackageManager.PERMISSION_GRANTED
    checks += DoctorCheck(
        id = CONTACTS_CHECK,
        title = "Contacts access",
        detail = if (contacts) "On. Your phone's contacts link SMS, WhatsApp and Telegram chats to the right person."
        else "Off. Turn it on to link chats to people by the numbers in your phone's contacts. Optional.",
        state = if (contacts) CheckState.Pass else CheckState.Fail,
        fixLabel = "Use phone contacts",
        fix = { _ -> PhoneContactsHook.request?.invoke() },
    )
    return checks
}

private const val CONTACTS_CHECK = "contacts"

private fun needsAttention(c: DoctorCheck) = c.id != CONTACTS_CHECK && (c.state == CheckState.Fail || c.state == CheckState.Manual)

/** Re-reads the settings each time the screen resumes, i.e. on return from a settings page. */
@Composable
private fun rememberResumeTick(): Int {
    var tick by remember { mutableIntStateOf(0) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    DisposableEffect(lifecycle) {
        val obs = LifecycleEventObserver { _, e -> if (e == Lifecycle.Event.ON_RESUME) tick++ }
        lifecycle.addObserver(obs)
        onDispose { lifecycle.removeObserver(obs) }
    }
    return tick
}

/**
 * With [onOpenDoctor] (Accounts): a card that counts the checks needing attention and opens the
 * doctor. Without it (the hub): only the battery exemption, when it is missing.
 */
@Composable
actual fun BackgroundHealthCard(onOpenDoctor: (() -> Unit)?) {
    val context = LocalContext.current
    val tick = rememberResumeTick()
    val checks = remember(tick) { doctorChecks(context) }
    if (onOpenDoctor == null) {
        val battery = checks.first { it.id == "battery" }
        if (battery.state == CheckState.Pass) return
        Card(Modifier.fillMaxWidth().padding(12.dp)) {
            Column(Modifier.padding(12.dp)) {
                Text("Let most run in the background", style = MaterialTheme.typography.titleSmall)
                Text(
                    "Chats arrive only while most's service keeps its connections open. ${battery.detail} " +
                        "The connection doctor in Accounts lists every setting to check.",
                    style = MaterialTheme.typography.bodySmall,
                )
                OutlinedButton(onClick = { battery.fix(context) }, modifier = Modifier.padding(top = 6.dp)) { Text(battery.fixLabel) }
            }
        }
        return
    }
    val open = checks.count(::needsAttention)
    Card(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
        Row(Modifier.padding(12.dp), verticalAlignment = Alignment.CenterVertically) {
            Spacer(Modifier.size(12.dp).clip(CircleShape).background(if (open == 0) Color(0xFF2E9E5B) else Color(0xFFE0A100)))
            Spacer(Modifier.width(10.dp))
            Column(Modifier.weight(1f)) {
                Text("Connection doctor", fontWeight = FontWeight.SemiBold)
                Text(
                    if (open == 0) "Background settings look right." else "$open ${if (open == 1) "setting needs" else "settings need"} attention",
                    style = MaterialTheme.typography.bodySmall,
                )
            }
            TextButton(onClick = onOpenDoctor) { Text("Open") }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
actual fun ConnectionDoctorScreen(onBack: () -> Unit) {
    val context = LocalContext.current
    val resumeTick = rememberResumeTick()
    var marks by remember { mutableIntStateOf(0) }
    val checks = remember(resumeTick, marks) { doctorChecks(context) }
    val prefs = remember { context.getSharedPreferences(DOCTOR_PREFS, Context.MODE_PRIVATE) }
    Scaffold(topBar = {
        TopAppBar(title = { Text("Connection doctor") }, navigationIcon = { TextButton(onClick = onBack) { Text("Back") } })
    }) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(12.dp)) {
            Text(
                "most keeps your networks connected from this phone. These settings decide whether Android lets it." +
                    if (isSamsung()) " This is a Samsung phone, so One UI's own sleeping-app settings are checked too." else "",
                style = MaterialTheme.typography.bodySmall,
            )
            Spacer(Modifier.height(8.dp))
            for (c in checks) {
                Card(Modifier.fillMaxWidth().padding(vertical = 4.dp)) {
                    Column(Modifier.padding(12.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            val (color, label) = when (c.state) {
                                CheckState.Pass -> Color(0xFF2E9E5B) to "OK"
                                CheckState.Fail -> Color(0xFFD03A2F) to "Needs fixing"
                                CheckState.Manual -> Color(0xFFE0A100) to "Check by hand"
                                CheckState.ManualDone -> Color(0xFF2E9E5B) to "Checked by you"
                            }
                            Spacer(Modifier.size(12.dp).clip(CircleShape).background(color))
                            Spacer(Modifier.width(10.dp))
                            Column(Modifier.weight(1f)) {
                                Text(c.title, fontWeight = FontWeight.SemiBold)
                                Text(label, style = MaterialTheme.typography.labelSmall, color = color)
                            }
                        }
                        Text(c.detail, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 4.dp))
                        FlowRow {
                            if (c.state != CheckState.Pass) {
                                OutlinedButton(onClick = { c.fix(context) }, modifier = Modifier.padding(top = 6.dp, end = 8.dp)) { Text(c.fixLabel) }
                                val alt = c.altFix
                                if (alt != null && c.altFixLabel != null) {
                                    TextButton(onClick = { alt(context) }, modifier = Modifier.padding(top = 6.dp, end = 8.dp)) { Text(c.altFixLabel) }
                                }
                            }
                            if (c.state == CheckState.Manual || c.state == CheckState.ManualDone) {
                                val done = c.state == CheckState.ManualDone
                                TextButton(onClick = {
                                    prefs.edit().putBoolean(c.id, !done).apply()
                                    marks++
                                }, modifier = Modifier.padding(top = 6.dp)) { Text(if (done) "Undo" else "Mark done") }
                            }
                        }
                    }
                }
            }
        }
    }
}
