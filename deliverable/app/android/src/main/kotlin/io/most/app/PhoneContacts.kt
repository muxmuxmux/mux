package io.most.app

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.ContactsContract
import android.telephony.TelephonyManager
import android.util.Base64
import android.util.Log
import io.most.shared.ContactsAccess
import io.most.shared.PhoneContactsHook
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.util.Locale
import java.util.concurrent.Executors

/**
 * The phone's own address book as contact cards (contacts.md "Phone contacts on Android"). It reads
 * ContactsContract only once READ_CONTACTS is granted, which most asks for only after the user taps
 * "Use phone contacts". Every sync sends the whole address book, so deleted contacts lose their card.
 */
object PhoneContacts {
    private const val TAG = "most"
    private const val PREFS = "most_phone_contacts"
    private const val SYNCED = "synced"
    private const val MAX_PHOTO_BYTES = 64 * 1024

    private const val FINGERPRINT = "fingerprint"
    private const val LAST_SYNC = "last_sync"
    private const val STARTUP_SKIP_MS = 10 * 60_000L

    private val worker = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private var observer: ContentObserver? = null
    private val pending = Runnable { syncNow(force = true) }
    // One sync at a time: a request while one runs (or is queued) only marks it to run once more.
    private val queued = java.util.concurrent.atomic.AtomicBoolean(false)
    private lateinit var app: Context

    fun granted(context: Context) =
        context.checkSelfPermission(Manifest.permission.READ_CONTACTS) == PackageManager.PERMISSION_GRANTED

    /** Publishes the access state, and syncs or clears as needed. Called at start and after the permission result. */
    fun start(context: Context) {
        app = context.applicationContext
        val on = granted(app)
        PhoneContactsHook.access.value = if (on) ContactsAccess.On else ContactsAccess.NotGranted
        if (on) {
            if (observer == null) {
                observer = object : ContentObserver(main) {
                    override fun onChange(selfChange: Boolean) = schedule()
                }.also { app.contentResolver.registerContentObserver(ContactsContract.Contacts.CONTENT_URI, true, it) }
            }
            // At start, skip the full read when a sync ran lately and nothing changed since.
            syncNow(force = false)
        } else {
            worker.execute {
                val prefs = app.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                try {
                    // Access was revoked: the cards go too, and Accounts says access is off.
                    if (prefs.getBoolean(SYNCED, false)) send(emptyList(), region())
                    reportState("off", "")
                } catch (e: Exception) {
                    Log.w(TAG, "Phone contacts: could not report access off", e)
                }
            }
        }
    }

    /** Address-book changes come in bursts; sync once they settle. */
    private fun schedule(delayMs: Long = 3000) {
        main.removeCallbacks(pending)
        main.postDelayed(pending, delayMs)
    }

    /** A cheap fingerprint of the address book: the contact count and the latest change time. */
    private fun fingerprint(): String {
        val cr = app.contentResolver
        // One small column, newest first: the row count and the first row's time make the fingerprint.
        val col = ContactsContract.Contacts.CONTACT_LAST_UPDATED_TIMESTAMP
        cr.query(ContactsContract.Contacts.CONTENT_URI, arrayOf(col), null, null, "$col DESC")?.use { c ->
            return "${c.count}/" + (if (c.moveToFirst()) c.getLong(0) else 0L)
        }
        return ""
    }

    private fun syncNow(force: Boolean) {
        if (!queued.compareAndSet(false, true)) return // one is already waiting to run
        worker.execute {
            queued.set(false)
            try {
                if (!granted(app)) return@execute
                val prefs = app.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                val fp = runCatching { fingerprint() }.getOrDefault("")
                val recent = System.currentTimeMillis() - prefs.getLong(LAST_SYNC, 0) < STARTUP_SKIP_MS
                if (!force && recent && fp.isNotEmpty() && fp == prefs.getString(FINGERPRINT, null)) {
                    Log.i(TAG, "Phone contacts unchanged since the last sync; skipped")
                    return@execute
                }
                send(read(), region())
                prefs.edit().putString(FINGERPRINT, fp).putLong(LAST_SYNC, System.currentTimeMillis()).apply()
            } catch (e: Exception) {
                Log.w(TAG, "Phone contacts sync failed", e)
                runCatching { reportState("error", "Sync failed: " + (e.message ?: e.javaClass.simpleName)) }
            }
        }
    }

    /** Tells the core what it can't see itself: access off, or a failed sync (shown on Accounts). */
    private fun reportState(state: String, message: String) {
        AndroidCore.callBlocking("contacts.device_state", buildJsonObject {
            put("network", "androidcontacts"); put("state", state); put("message", message)
        })
    }

    private class Entry(val key: String, var name: String, val phones: MutableSet<String> = linkedSetOf(),
                        val emails: MutableSet<String> = linkedSetOf(), var photoUri: String? = null,
                        var structured: String = "", var company: String = "")

    private fun words(s: String) = s.trim().split(Regex("\\s+")).count { it.isNotEmpty() }

    /**
     * The card's full name (contacts.md): the display name, or the structured name when it has more
     * words, and a single-word name followed by the company in parentheses ("Dave's (Auto Repair)").
     */
    private fun fullName(e: Entry): String {
        var name = e.name.trim()
        if (words(e.structured) > words(name)) name = e.structured.trim()
        val company = e.company.trim()
        if (words(name) <= 1 && company.isNotEmpty() && !name.contains(company, ignoreCase = true)) {
            name = if (name.isEmpty()) company else "$name ($company)"
        }
        return name
    }

    /** Reads every contact's name, phones, emails and thumbnail. */
    private fun read(): List<Entry> {
        val byKey = LinkedHashMap<String, Entry>()
        val names = HashMap<String, Pair<String, String>>() // lookup key → (structured name, company)
        val cr = app.contentResolver
        val phoneType = ContactsContract.CommonDataKinds.Phone.CONTENT_ITEM_TYPE
        val emailType = ContactsContract.CommonDataKinds.Email.CONTENT_ITEM_TYPE
        val nameType = ContactsContract.CommonDataKinds.StructuredName.CONTENT_ITEM_TYPE
        val orgType = ContactsContract.CommonDataKinds.Organization.CONTENT_ITEM_TYPE
        val projection = arrayOf(
            ContactsContract.Data.LOOKUP_KEY, ContactsContract.Data.DISPLAY_NAME_PRIMARY, ContactsContract.Data.MIMETYPE,
            ContactsContract.Data.DATA1, ContactsContract.Data.PHOTO_THUMBNAIL_URI,
            // StructuredName: DATA4 prefix, DATA2 given, DATA5 middle, DATA3 family, DATA6 suffix.
            ContactsContract.Data.DATA2, ContactsContract.Data.DATA3, ContactsContract.Data.DATA4,
            ContactsContract.Data.DATA5, ContactsContract.Data.DATA6,
        )
        val selection = "${ContactsContract.Data.MIMETYPE} IN (?, ?, ?, ?)"
        val args = arrayOf(phoneType, emailType, nameType, orgType)
        cr.query(ContactsContract.Data.CONTENT_URI, projection, selection, args, null)?.use { c ->
            while (c.moveToNext()) {
                val key = c.getString(0) ?: continue
                when (c.getString(2)) {
                    nameType -> {
                        val parts = listOf(c.getString(7), c.getString(5), c.getString(8), c.getString(6), c.getString(9))
                            .mapNotNull { it?.trim()?.takeIf { s -> s.isNotEmpty() } }
                        val cur = names[key] ?: ("" to "")
                        names[key] = parts.joinToString(" ") to cur.second
                    }
                    orgType -> {
                        val cur = names[key] ?: ("" to "")
                        if (cur.second.isEmpty()) names[key] = cur.first to c.getString(3)?.trim().orEmpty()
                    }
                    else -> {
                        val e = byKey.getOrPut(key) { Entry(key, c.getString(1).orEmpty()) }
                        val value = c.getString(3)?.trim().orEmpty()
                        if (value.isNotEmpty()) {
                            if (c.getString(2) == phoneType) e.phones += value else e.emails += value
                        }
                        if (e.photoUri == null) e.photoUri = c.getString(4)
                    }
                }
            }
        }
        for (e in byKey.values) {
            names[e.key]?.let { (structured, company) -> e.structured = structured; e.company = company }
            e.name = fullName(e)
        }
        return byKey.values.toList()
    }

    private fun photo(uri: String?): String? {
        if (uri == null) return null
        return try {
            app.contentResolver.openInputStream(Uri.parse(uri))?.use { input ->
                val bytes = input.readBytes()
                if (bytes.size in 1..MAX_PHOTO_BYTES) Base64.encodeToString(bytes, Base64.NO_WRAP) else null
            }
        } catch (e: Exception) {
            null
        }
    }

    /** The country numbers without a country code are read in: the SIM's, else the locale's. */
    private fun region(): String {
        val tm = app.getSystemService(Context.TELEPHONY_SERVICE) as? TelephonyManager
        val sim = tm?.simCountryIso?.takeIf { it.length == 2 } ?: tm?.networkCountryIso?.takeIf { it.length == 2 }
        return (sim ?: Locale.getDefault().country).uppercase(Locale.ROOT)
    }

    private fun send(entries: List<Entry>, region: String) {
        val params = buildJsonObject {
            put("network", "androidcontacts")
            put("region", region)
            put("contacts", JsonArray(entries.map { e ->
                buildJsonObject {
                    put("key", e.key)
                    put("name", e.name)
                    put("phones", JsonArray(e.phones.map { JsonPrimitive(it) }))
                    put("emails", JsonArray(e.emails.map { JsonPrimitive(it) }))
                    photo(e.photoUri)?.let { put("photo", it) }
                }
            }))
        }
        AndroidCore.callBlocking("contacts.device_sync", params)
        app.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putBoolean(SYNCED, entries.isNotEmpty()).apply()
        Log.i(TAG, "Synced ${entries.size} phone contacts")
    }
}
