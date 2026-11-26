package io.most.app

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.os.Handler
import android.os.Looper
import android.provider.Telephony
import android.telephony.TelephonyManager
import io.most.shared.PhoneSmsAccess
import io.most.shared.PhoneSmsHook
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import java.util.Locale
import java.util.concurrent.Executors

/** Reads the local SMS provider after the user enables the fallback in Accounts. */
internal object PhoneSms {
    const val PERIOD_MS = 15 * 60_000L
    private const val PAGE_SIZE = 128
    private val worker = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private var observer: ContentObserver? = null
    private var installedWithAccess = false
    private var permissionDenied = false
    private var pending: Runnable? = null

    @Suppress("DEPRECATION")
    fun available(context: Context): Boolean =
        context.packageManager.getPackageInfo(context.packageName, PackageManager.GET_PERMISSIONS)
            .requestedPermissions.orEmpty().contains(Manifest.permission.READ_SMS)

    fun granted(context: Context): Boolean =
        context.checkSelfPermission(Manifest.permission.READ_SMS) == PackageManager.PERMISSION_GRANTED

    fun refresh(context: Context, enable: Boolean = false, denied: Boolean = false) {
        val app = context.applicationContext
        worker.execute {
            if (!installedWithAccess) installedWithAccess = available(app)
            if (!installedWithAccess) {
                PhoneSmsHook.access.value = PhoneSmsAccess.Unavailable
                runCatching { access(false) }
                return@execute
            }
            val permission = granted(app)
            permissionDenied = !permission && (denied || permissionDenied)
            try {
                val status = access(permission, enable && permission)
                val enabled = status.flag("enabled")
                PhoneSmsHook.access.value = when {
                    enabled && permission -> PhoneSmsAccess.Enabled
                    enabled || permissionDenied -> PhoneSmsAccess.NeedsAccess
                    else -> PhoneSmsAccess.Off
                }
                val active = status.flag("active") && permission
                watch(app, active)
                if (active) copy(app, status.afterId())
            } catch (_: SecurityException) {
                PhoneSmsHook.access.value = PhoneSmsAccess.NeedsAccess
                watch(app, false)
                runCatching { access(false) }
            } catch (_: Exception) {
                runCatching { access(granted(app), providerError = true) }
            }
        }
    }

    fun stop(context: Context) {
        pending?.let(main::removeCallbacks)
        pending = null
        val app = context.applicationContext
        worker.execute { watch(app, false) }
    }

    private fun watch(context: Context, active: Boolean) {
        if (!active) {
            observer?.let { context.contentResolver.unregisterContentObserver(it) }
            observer = null
        } else if (observer == null) {
            observer = object : ContentObserver(main) {
                override fun onChange(selfChange: Boolean) {
                    pending?.let(main::removeCallbacks)
                    pending = Runnable { refresh(context) }.also { main.postDelayed(it, 1000) }
                }
            }.also { context.contentResolver.registerContentObserver(Telephony.Sms.CONTENT_URI, true, it) }
        }
    }

    private fun access(granted: Boolean, enable: Boolean = false, providerError: Boolean = false): JsonObject =
        AndroidCore.callBlocking("sms.access", buildJsonObject {
            put("granted", granted)
            put("enable", enable)
            put("provider_error", providerError)
        }) as JsonObject

    private fun copy(app: Context, after: Long) {
        var cursor = after
        while (granted(app)) {
            val batch = read(app, cursor)
            if (batch.isEmpty() || !granted(app)) return
            val status = AndroidCore.callBlocking("sms.sync", buildJsonObject {
                put("region", region(app))
                put("rows", JsonArray(batch))
            }) as JsonObject
            val next = status.afterId()
            if (!status.flag("active") || next <= cursor || batch.size < PAGE_SIZE) return
            cursor = next
        }
    }

    private fun read(app: Context, after: Long): List<JsonObject> {
        val columns = arrayOf("_id", Telephony.Sms.DATE, Telephony.Sms.TYPE, Telephony.Sms.ADDRESS, Telephony.Sms.BODY)
        val rows = ArrayList<JsonObject>(PAGE_SIZE)
        val cursor = app.contentResolver.query(
            Telephony.Sms.CONTENT_URI, columns, "_id > ? AND type IN (?, ?)",
            arrayOf(after.toString(), Telephony.Sms.MESSAGE_TYPE_INBOX.toString(), Telephony.Sms.MESSAGE_TYPE_SENT.toString()),
            "_id ASC",
        ) ?: error("SMS provider returned no cursor")
        cursor.use { c ->
            while (rows.size < PAGE_SIZE && c.moveToNext()) {
                rows += buildJsonObject {
                    put("id", c.getLong(0))
                    put("date", c.getLong(1))
                    put("type", c.getInt(2))
                    put("address", c.getString(3).orEmpty())
                    put("body", c.getString(4).orEmpty())
                }
            }
        }
        return rows
    }

    private fun region(app: Context): String {
        val telephony = app.getSystemService(TelephonyManager::class.java)
        val sim = telephony?.simCountryIso?.takeIf { it.length == 2 }
        val network = telephony?.networkCountryIso?.takeIf { it.length == 2 }
        return (sim ?: network ?: Locale.getDefault().country).uppercase(Locale.ROOT)
    }

    private fun JsonObject.flag(key: String): Boolean = (this[key] as? JsonPrimitive)?.booleanOrNull == true
    private fun JsonObject.afterId(): Long = (this["after_id"] as? JsonPrimitive)?.longOrNull ?: 0L
}
