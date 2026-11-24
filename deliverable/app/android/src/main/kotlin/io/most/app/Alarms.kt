package io.most.app

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import android.util.Log
import io.most.shared.long
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject

/**
 * Wakes the core when its next on-device schedule is due (apps.md "Reminders and alarms"). The core
 * pushes "timers.next"; the alarm starts the service, which asks the core to fire what is due.
 */
object Alarms {
    private const val TAG = "most"
    private const val ACTION_TICK = "io.most.app.TIMERS_TICK"

    private fun pending(context: Context): PendingIntent =
        PendingIntent.getBroadcast(context, 0, Intent(context, AlarmReceiver::class.java).setAction(ACTION_TICK),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    /**
     * Sets (or with 0, cancels) the one alarm for the core's next due time. A wake-up the core marks
     * not [exact] (a stretched connection check, battery.md "Alarms on Android") is inexact, so
     * Android may batch it with other apps' wake-ups.
     */
    fun schedule(context: Context, dueTs: Long, exact: Boolean = true) {
        // The core announces its next wake-up after every change, and several changes come at once
        // around a start: re-setting the same alarm is skipped, so the phone holds one alarm.
        synchronized(this) {
            if (armed == dueTs to exact) return
            armed = dueTs to exact
        }
        val am = context.getSystemService(AlarmManager::class.java) ?: return
        val pi = pending(context)
        if (dueTs <= 0) {
            am.cancel(pi)
            return
        }
        try {
            if (!exact) {
                am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, dueTs, pi)
            } else if (Build.VERSION.SDK_INT < 31 || am.canScheduleExactAlarms()) {
                am.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, dueTs, pi)
            } else {
                am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, dueTs, pi)
            }
        } catch (e: SecurityException) {
            am.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, dueTs, pi)
        }
    }

    /** The alarm last set, as (due time, exact); null after it fired or before the first one. */
    private var armed: Pair<Long, Boolean>? = null

    fun onNextEvent(context: Context, evt: JsonObject) = schedule(context, evt.long("due_ts") ?: 0, evt.exact())

    private fun JsonObject.exact() = (this["exact"] as? kotlinx.serialization.json.JsonPrimitive)?.content != "false"

    /** Asks the core to fire what is due and re-arms for the next time. */
    fun tick(context: Context) {
        try {
            // The alarm fired: whatever comes next must be set again, even at the same time.
            synchronized(this) { armed = null }
            AndroidCore.ensureStarted(context)
            val res = AndroidCore.callBlocking("timers.tick", JsonObject(emptyMap())) as? JsonObject
            schedule(context, res?.long("due_ts") ?: 0, res?.exact() ?: true)
        } catch (e: Exception) {
            Log.w(TAG, "Timer tick failed", e)
        }
    }

    /** At service start: arm for whatever the core already has scheduled. */
    fun refresh(context: Context) {
        try {
            val res = AndroidCore.callBlocking("timers.next", JsonObject(emptyMap())) as? JsonObject
            schedule(context, res?.long("due_ts") ?: 0, res?.exact() ?: true)
        } catch (e: Exception) {
            Log.w(TAG, "Could not read the next timer", e)
        }
    }

    fun isTick(intent: Intent?) = intent?.action == ACTION_TICK
}

/** The alarm: keeps the service running and fires what is due. */
class AlarmReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (!Alarms.isTick(intent)) return
        val done = goAsync()
        try {
            MostService.start(context)
        } catch (e: Exception) {
            Log.w("most", "Could not start the service from the alarm", e)
        }
        CoroutineScope(Dispatchers.IO).launch {
            try { Alarms.tick(context.applicationContext) } finally { done.finish() }
        }
    }
}
