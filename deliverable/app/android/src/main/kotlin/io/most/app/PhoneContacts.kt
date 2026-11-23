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

    private val worker = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private var observer: ContentObserver? = null
    private val pending = Runnable { syncNow() }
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
            schedule(0)
        } else if (app.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getBoolean(SYNCED, false)) {
            // Access was revoked: the cards go too.
            worker.execute { send(emptyList(), region()) }
        }
    }

    /** Address-book changes come in bursts; sync once they settle. */
    private fun schedule(delayMs: Long = 3000) {
        main.removeCallbacks(pending)
        main.postDelayed(pending, delayMs)
    }

    private fun syncNow() {
        worker.execute {
            try {
                if (granted(app)) send(read(), region())
            } catch (e: Exception) {
                Log.w(TAG, "Phone contacts sync failed", e)
            }
        }
    }

    private class Entry(val key: String, var name: String, val phones: MutableSet<String> = linkedSetOf(),
                        val emails: MutableSet<String> = linkedSetOf(), var photoUri: String? = null)

    /** Reads every contact's name, phones, emails and thumbnail. */
    private fun read(): List<Entry> {
        val byKey = LinkedHashMap<String, Entry>()
        val cr = app.contentResolver
        val projection = arrayOf(
            ContactsContract.Data.LOOKUP_KEY, ContactsContract.Data.DISPLAY_NAME_PRIMARY, ContactsContract.Data.MIMETYPE,
            ContactsContract.Data.DATA1, ContactsContract.Data.PHOTO_THUMBNAIL_URI,
        )
        val selection = "${ContactsContract.Data.MIMETYPE} IN (?, ?)"
        val args = arrayOf(ContactsContract.CommonDataKinds.Phone.CONTENT_ITEM_TYPE, ContactsContract.CommonDataKinds.Email.CONTENT_ITEM_TYPE)
        cr.query(ContactsContract.Data.CONTENT_URI, projection, selection, args, null)?.use { c ->
            while (c.moveToNext()) {
                val key = c.getString(0) ?: continue
                val e = byKey.getOrPut(key) { Entry(key, c.getString(1).orEmpty()) }
                val value = c.getString(3)?.trim().orEmpty()
                if (value.isNotEmpty()) {
                    if (c.getString(2) == ContactsContract.CommonDataKinds.Phone.CONTENT_ITEM_TYPE) e.phones += value else e.emails += value
                }
                if (e.photoUri == null) e.photoUri = c.getString(4)
            }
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
