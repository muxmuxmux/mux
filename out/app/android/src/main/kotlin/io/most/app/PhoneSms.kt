package io.most.app

import android.Manifest
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.Telephony
import android.telephony.TelephonyManager
import androidx.core.content.ContextCompat
import io.most.shared.PhoneSmsAccess
import io.most.shared.PhoneSmsHook
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put
import java.security.MessageDigest
import java.util.Locale
import java.util.concurrent.Executors

/** Reads the local SMS provider after the user enables the fallback in Accounts. */
internal object PhoneSms {
    const val PERIOD_MS = 15 * 60_000L
    private const val PAGE_SIZE = 128
    private const val LIVE_PAGE_SIZE = 32
    private val worker = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    @Volatile private var observer: LiveObserver? = null
    private var receiver: BroadcastReceiver? = null
    private val offeredProofs = linkedSetOf<Long>()
    private var installedWithAccess = false
    private var permissionDenied = false
    private var pending: Runnable? = null

    private data class Proof(val digest: ByteArray, val at: Long)
    private data class Observation(val started: Long, val at: Long, val proofs: List<Proof>)

    @Suppress("DEPRECATION")
    fun available(context: Context): Boolean =
        context.packageManager.getPackageInfo(context.packageName, PackageManager.GET_PERMISSIONS)
            .requestedPermissions.orEmpty().contains(Manifest.permission.READ_SMS)

    fun granted(context: Context): Boolean =
        context.checkSelfPermission(Manifest.permission.READ_SMS) == PackageManager.PERMISSION_GRANTED

    private fun receiveGranted(context: Context): Boolean =
        context.checkSelfPermission(Manifest.permission.RECEIVE_SMS) == PackageManager.PERMISSION_GRANTED

    @Suppress("DEPRECATION")
    fun permissionsNeeded(context: Context): List<String> =
        context.packageManager.getPackageInfo(context.packageName, PackageManager.GET_PERMISSIONS)
            .requestedPermissions.orEmpty().filter {
                (it == Manifest.permission.READ_SMS && !granted(context)) ||
                    (it == Manifest.permission.RECEIVE_SMS && !receiveGranted(context))
            }

    fun refresh(context: Context, enable: Boolean = false, denied: Boolean = false) =
        refresh(context, enable, denied, null)

    private fun refresh(context: Context, enable: Boolean, denied: Boolean, observation: Observation?) {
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
                val status = access(permission, enable && permission, liveGranted = permission && receiveGranted(app))
                val enabled = status.flag("enabled")
                PhoneSmsHook.access.value = when {
                    enabled && permission -> PhoneSmsAccess.Enabled
                    enabled || permissionDenied -> PhoneSmsAccess.NeedsAccess
                    else -> PhoneSmsAccess.Off
                }
                val active = status.flag("active") && permission
                watch(app, active)
                if (active) {
                    if (observation != null && observer?.started == observation.started) copyLive(app, status, observation)
                    copy(app, status)
                }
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
            offeredProofs.clear()
        } else if (observer == null) {
            observer = LiveObserver(context).also {
                context.contentResolver.registerContentObserver(Telephony.Sms.CONTENT_URI, true, it)
            }
        }
        if (!active || !receiveGranted(context)) {
            receiver?.let(context::unregisterReceiver)
            receiver = null
        } else if (receiver == null) {
            val smsReceiver = object : BroadcastReceiver() {
                override fun onReceive(context: Context, intent: Intent) {
                    if (intent.action != Telephony.Sms.Intents.SMS_RECEIVED_ACTION || !granted(context) ||
                        !receiveGranted(context)) return
                    val messages = runCatching { Telephony.Sms.Intents.getMessagesFromIntent(intent) }
                        .getOrNull()?.filterNotNull().orEmpty()
                    val address = messages.firstOrNull()?.originatingAddress?.trim().orEmpty()
                    if (address.isEmpty() || messages.any { it.originatingAddress?.trim() != address || it.messageBody == null }) return
                    val body = messages.joinToString("") { it.messageBody }
                    if (body.isNotBlank()) observer?.received(address, body)
                }
            }
            // The phone process is privileged and can be outside the system UID.
            runCatching {
                ContextCompat.registerReceiver(context, smsReceiver, IntentFilter(Telephony.Sms.Intents.SMS_RECEIVED_ACTION),
                    Manifest.permission.BROADCAST_SMS, main, ContextCompat.RECEIVER_EXPORTED)
            }.onSuccess { receiver = smsReceiver }
        }
    }

    private class LiveObserver(private val app: Context) : ContentObserver(main) {
        val started = System.currentTimeMillis()
        private val proofs = ArrayDeque<Proof>()

        override fun onChange(selfChange: Boolean) = observed(System.currentTimeMillis())
        override fun onChange(selfChange: Boolean, uri: Uri?) = onChange(selfChange)

        fun received(address: String, body: String) {
            val at = System.currentTimeMillis()
            if (proofs.size == LIVE_PAGE_SIZE) proofs.removeFirst()
            proofs.addLast(Proof(messageDigest(address, body), at))
            observed(at)
        }

        private fun observed(at: Long) {
            if (observer !== this) return
            proofs.removeAll { at - it.at > 20_000 }
            pending?.let(main::removeCallbacks)
            pending = Runnable {
                if (observer !== this) return@Runnable
                refresh(app, enable = false, denied = false, observation = Observation(started, at, proofs.toList()))
            }.also { main.postDelayed(it, 250) }
        }
    }

    private fun messageDigest(address: String, body: String): ByteArray {
        val digest = MessageDigest.getInstance("SHA-256")
        digest.update(address.trim().toByteArray())
        digest.update(0.toByte())
        return digest.digest(body.toByteArray())
    }

    private fun access(granted: Boolean, enable: Boolean = false, providerError: Boolean = false, liveGranted: Boolean = false): JsonObject =
        AndroidCore.callBlocking("sms.access", buildJsonObject {
            put("granted", granted)
            put("enable", enable)
            put("provider_error", providerError)
            put("live_granted", liveGranted)
        }) as JsonObject

    private data class ProviderRow(val id: Long, val type: Int) {
        val finished: Boolean
            get() = type == Telephony.Sms.MESSAGE_TYPE_INBOX || type == Telephony.Sms.MESSAGE_TYPE_SENT
    }

    private fun copyLive(app: Context, status: JsonObject, observation: Observation) {
        if (!granted(app) || System.currentTimeMillis() - observation.at > 30_000) return
        val through = status.long("after_id") ?: return
        val firstDate = maxOf(observation.started, observation.at - 20_000)
        val proofs = observation.proofs.takeIf { receiveGranted(app) }.orEmpty()
        val rows = readMessages(
            app,
            "_id > ? AND date >= ? AND date <= ? AND type = ?",
            arrayOf((if (proofs.isEmpty()) through else 0L).toString(), firstDate.toString(), (observation.at + 5_000).toString(),
                Telephony.Sms.MESSAGE_TYPE_INBOX.toString()),
            "_id DESC",
            LIVE_PAGE_SIZE,
        )
        if (rows.isEmpty() || !granted(app)) return
        val digests = if (proofs.isEmpty()) emptyList() else rows.map { row ->
            messageDigest(row.text("address"), row.text("body"))
        }
        val received = proofs.mapNotNull { proof ->
            val index = digests.indices.filter { i ->
                val date = rows[i].long("date") ?: return@filter false
                date in (proof.at - 10_000)..(proof.at + 5_000) && proof.digest.contentEquals(digests[i])
            }.singleOrNull()
            index?.let { rows[it].long("id") }
        }.filterNot(offeredProofs::contains).toSet().takeIf { receiveGranted(app) }.orEmpty()
        val candidates = rows.filter { row -> row.long("id")?.let { it > through || it in received } == true }
        if (candidates.isEmpty()) return
        AndroidCore.callBlocking("sms.live", buildJsonObject {
            put("region", region(app))
            put("rows", JsonArray(candidates.reversed()))
            put("observed_at", observation.at)
            put("received", JsonArray(received.map { JsonPrimitive(it) }))
        })
        offeredProofs.addAll(received)
        while (offeredProofs.size > LIVE_PAGE_SIZE) offeredProofs.remove(offeredProofs.first())
    }

    private fun copy(app: Context, status: JsonObject) {
        val scan = status["scan"] as? JsonObject
        val waiting = (scan?.get("waiting") as? JsonArray).orEmpty().mapNotNull { (it as? JsonPrimitive)?.longOrNull }
        var through = scan?.long("through") ?: 0L
        val phoneRegion = region(app)
        for (ids in waiting.chunked(PAGE_SIZE)) {
            if (!granted(app)) return
            val metadata = readMetadata(app, "_id IN (${placeholders(ids.size)})", ids.map(Long::toString).toTypedArray())
            val saved = applyPage(app, phoneRegion, through, through, metadata, ids) ?: return
            if (saved != through) return
        }
        while (granted(app)) {
            val metadata = readMetadata(app, "_id > ?", arrayOf(through.toString()))
            if (metadata.isEmpty()) return
            val last = metadata.last().id
            val saved = applyPage(app, phoneRegion, through, last, metadata) ?: return
            if (saved != last || metadata.size < PAGE_SIZE) return
            through = saved
        }
    }

    private fun applyPage(
        app: Context,
        phoneRegion: String,
        base: Long,
        through: Long,
        metadata: List<ProviderRow>,
        recheck: List<Long> = emptyList(),
    ): Long? {
        val rows = readFinalized(app, metadata.filter(ProviderRow::finished).map(ProviderRow::id))
        if (!granted(app)) return null
        val copied = rows.mapNotNull { it.long("id") }.toSet()
        val response = AndroidCore.callBlocking("sms.sync", buildJsonObject {
            put("region", phoneRegion)
            put("rows", JsonArray(rows))
            put("scan", buildJsonObject {
                put("base", base)
                put("through", through)
                put("recheck", JsonArray(recheck.map { JsonPrimitive(it) }))
                put("waiting", JsonArray(metadata.filter { it.id !in copied }.map { JsonPrimitive(it.id) }))
            })
        }) as JsonObject
        return if (response.flag("active")) (response["scan"] as? JsonObject)?.long("through") else null
    }

    private fun readMetadata(app: Context, selection: String, args: Array<String>): List<ProviderRow> {
        val cursor = app.contentResolver.query(
            Telephony.Sms.CONTENT_URI, arrayOf("_id", Telephony.Sms.TYPE), selection, args, "_id ASC",
        ) ?: error("SMS provider returned no cursor")
        return cursor.use { c ->
            val rows = ArrayList<ProviderRow>(PAGE_SIZE)
            while (rows.size < PAGE_SIZE && c.moveToNext()) rows += ProviderRow(c.getLong(0), c.getInt(1))
            rows
        }
    }

    private fun readFinalized(app: Context, ids: List<Long>): List<JsonObject> {
        if (ids.isEmpty()) return emptyList()
        val types = arrayOf(Telephony.Sms.MESSAGE_TYPE_INBOX.toString(), Telephony.Sms.MESSAGE_TYPE_SENT.toString())
        return readMessages(app, "_id IN (${placeholders(ids.size)}) AND type IN (?, ?)",
            ids.map(Long::toString).toTypedArray() + types, "_id ASC", ids.size)
    }

    private fun readMessages(app: Context, selection: String, args: Array<String>, order: String, limit: Int): List<JsonObject> {
        val columns = arrayOf("_id", Telephony.Sms.DATE, Telephony.Sms.TYPE, Telephony.Sms.ADDRESS, Telephony.Sms.BODY)
        val cursor = app.contentResolver.query(
            Telephony.Sms.CONTENT_URI, columns, selection, args, order,
        ) ?: error("SMS provider returned no cursor")
        return cursor.use { c ->
            val rows = ArrayList<JsonObject>(limit)
            while (rows.size < limit && c.moveToNext()) {
                rows += buildJsonObject {
                    put("id", c.getLong(0))
                    put("date", c.getLong(1))
                    put("type", c.getInt(2))
                    put("address", c.getString(3).orEmpty())
                    put("body", c.getString(4).orEmpty())
                }
            }
            rows
        }
    }

    private fun placeholders(size: Int): String = List(size) { "?" }.joinToString(",")

    private fun region(app: Context): String {
        val telephony = app.getSystemService(TelephonyManager::class.java)
        val sim = telephony?.simCountryIso?.takeIf { it.length == 2 }
        val network = telephony?.networkCountryIso?.takeIf { it.length == 2 }
        return (sim ?: network ?: Locale.getDefault().country).uppercase(Locale.ROOT)
    }

    private fun JsonObject.flag(key: String): Boolean = (this[key] as? JsonPrimitive)?.booleanOrNull == true
    private fun JsonObject.long(key: String): Long? = (this[key] as? JsonPrimitive)?.longOrNull
    private fun JsonObject.text(key: String): String = (this[key] as? JsonPrimitive)?.content.orEmpty()
}
