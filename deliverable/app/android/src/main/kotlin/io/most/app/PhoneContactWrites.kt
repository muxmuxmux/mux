package io.most.app

import android.Manifest
import android.content.ContentProviderOperation
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.ContactsContract
import android.provider.ContactsContract.CommonDataKinds.Event
import android.provider.ContactsContract.Contacts
import android.provider.ContactsContract.Data
import android.provider.ContactsContract.RawContacts
import io.most.shared.PhoneContactTarget
import java.security.MessageDigest

/** Resolves only the exact local Android contact selected in the picker for a single field write. */
internal class PhoneContactWrites(private val context: Context, private val region: String) {
    private val cr get() = context.contentResolver

    private data class RawEntry(
        val id: Long,
        val contactId: Long,
        val version: Long,
        val accountName: String?,
        val accountType: String?,
        val dataSet: String?,
        val sourceId: String?,
    ) {
        fun token(lookupKey: String): String {
            val parts = listOf(lookupKey, id.toString(), contactId.toString(), accountName, accountType, dataSet, sourceId)
            val encoded = parts.joinToString("") { part -> part?.let { "${it.length}:$it" } ?: "-" }
            return MessageDigest.getInstance("SHA-256").digest(encoded.encodeToByteArray()).toHexString()
        }

        fun label(): String = listOfNotNull(
            accountName?.takeIf(String::isNotBlank),
            accountType?.takeIf(String::isNotBlank),
            dataSet?.takeIf(String::isNotBlank),
        ).joinToString(" · ").ifBlank { "On this phone" }
    }

    private data class FieldRow(
        val id: Long,
        val version: Long,
        val readOnly: Boolean,
        val value: String,
        val label: String,
        val structuredPostal: Boolean,
        val otherOrganizationField: Boolean,
    )

    fun targets(lookupKey: String): List<PhoneContactTarget> {
        val entries = rawEntries(lookupKey)
        val counts = entries.groupingBy(RawEntry::label).eachCount()
        val seen = mutableMapOf<String, Int>()
        return entries.map { entry ->
            val label = entry.label()
            val display = if (counts[label] == 1) label else {
                val n = seen.getOrDefault(label, 0) + 1
                seen[label] = n
                "$label · Entry $n"
            }
            PhoneContactTarget(lookupKey, entry.token(lookupKey), display)
        }
    }

    fun add(target: PhoneContactTarget, kind: String, value: String, label: String) {
        val field = field(kind)
        val raw = resolve(target)
        val values = field.validatedValues(value, label, context.resources, region)
        val expected = values.getAsString(field.column)
        val savedRows = rows(raw, field)
        if (savedRows.any { field.sameValue(it.value, expected, region) }) return
        values.put(Data.RAW_CONTACT_ID, raw.id)
        values.put(Data.MIMETYPE, field.mime)
        val mutation = ContentProviderOperation.newInsert(Data.CONTENT_URI).withValues(values).build()
        val saved = save(raw, target.lookupKey, mutation)
        val savedId = saved?.takeIf { it.authority == ContactsContract.AUTHORITY }
            ?.lastPathSegment?.toLongOrNull()
            ?: error("Android did not confirm the saved field. Refresh phone contacts before retrying.")
        verifySaved(raw, field, expected, values.getAsString(Data.DATA2)?.toIntOrNull(), values.getAsString(Data.DATA3), savedId)
    }

    fun edit(target: PhoneContactTarget, kind: String, oldValue: String, oldLabel: String, value: String, label: String) {
        val field = field(kind)
        val raw = resolve(target)
        val values = field.validatedValues(value, label, context.resources, region)
        val expected = values.getAsString(field.column)
        val savedRows = rows(raw, field)
        val original = savedRows.singleOrNull { it.value == oldValue.trim() && it.label == oldLabel.trim() }
            ?: error("The original phone contact field changed or is ambiguous.")
        check(!original.readOnly) { "That phone contact field is read-only." }
        check(!original.structuredPostal) { "Edit the structured address in Android Contacts." }
        if (savedRows.any { it.id != original.id && field.sameValue(it.value, expected, region) }) {
            error("This value is already saved in that phone contact.")
        }
        val preserveLabel = label.trim() == oldLabel.trim()
        if (preserveLabel && expected == original.value) return
        if (preserveLabel) {
            values.remove(Data.DATA2)
            values.remove(Data.DATA3)
        } else {
            check(!original.otherOrganizationField) { "The company and job title share a label in Android Contacts." }
        }
        val mutation = ContentProviderOperation.newUpdate(ContentUris.withAppendedId(Data.CONTENT_URI, original.id))
            .withSelection(
                "${Data.RAW_CONTACT_ID} = ? AND ${Data.DATA_VERSION} = ? AND ${Data.MIMETYPE} = ? AND ${Data.IS_READ_ONLY} = 0",
                arrayOf(raw.id.toString(), original.version.toString(), field.mime),
            )
            .withValues(values).withExpectedCount(1).build()
        save(raw, target.lookupKey, mutation)
        verifySaved(raw, field, expected, values.getAsString(Data.DATA2)?.toIntOrNull(), values.getAsString(Data.DATA3), original.id,
            if (preserveLabel) original.label else null)
    }

    private fun field(kind: String): PhoneContactField = PhoneContactField.entries.singleOrNull { it.kind == kind }
        ?: error("This detail cannot be saved to Android Contacts.")

    private fun resolve(target: PhoneContactTarget): RawEntry {
        check(PhoneContacts.granted(context) &&
            context.checkSelfPermission(Manifest.permission.WRITE_CONTACTS) == PackageManager.PERMISSION_GRANTED) {
            "Allow editing phone contacts before saving."
        }
        return rawEntries(target.lookupKey).singleOrNull { it.token(target.lookupKey) == target.id }
            ?: error("This phone contact changed. Choose an available entry again.")
    }

    private fun contactId(lookupKey: String): Long? {
        if (lookupKey.isBlank() || lookupKey.length > 4096 || '\u0000' in lookupKey) return null
        val cursor = cr.query(
            Contacts.CONTENT_URI, arrayOf(Contacts._ID), "${Contacts.LOOKUP_KEY} = ?", arrayOf(lookupKey), null,
        ) ?: error("Android Contacts is unavailable.")
        return cursor.use { row ->
            if (!row.moveToFirst()) return null
            val id = row.getLong(0)
            id.takeIf { id > 0 && !row.moveToNext() && !Contacts.isEnterpriseContactId(id) }
        }
    }

    private fun rawEntries(lookupKey: String): List<RawEntry> {
        val contactId = contactId(lookupKey) ?: return emptyList()
        val cursor = cr.query(
            RawContacts.CONTENT_URI,
            arrayOf(RawContacts._ID, RawContacts.CONTACT_ID, RawContacts.VERSION, RawContacts.ACCOUNT_NAME,
                RawContacts.ACCOUNT_TYPE, RawContacts.DATA_SET, RawContacts.SOURCE_ID),
            "${RawContacts.CONTACT_ID} = ? AND ${RawContacts.DELETED} = 0 AND ${RawContacts.RAW_CONTACT_IS_READ_ONLY} = 0",
            arrayOf(contactId.toString()),
            "${RawContacts._ID} ASC",
        ) ?: error("Android Contacts is unavailable.")
        return cursor.use { c ->
            if (c.count > 64) return emptyList()
            buildList {
                while (c.moveToNext()) {
                    add(RawEntry(c.getLong(0), c.getLong(1), c.getLong(2), c.getString(3),
                        c.getString(4), c.getString(5), c.getString(6)))
                }
            }
        }
    }

    private fun rows(raw: RawEntry, field: PhoneContactField, exactId: Long? = null): List<FieldRow> {
        val projection = arrayOf(Data._ID, Data.DATA_VERSION, Data.IS_READ_ONLY, Data.DATA1, Data.DATA2, Data.DATA3,
            Data.DATA4, Data.DATA5, Data.DATA6, Data.DATA7, Data.DATA8, Data.DATA9, Data.DATA10)
        val uri = exactId?.let { ContentUris.withAppendedId(Data.CONTENT_URI, it) } ?: Data.CONTENT_URI
        val cursor = cr.query(uri, projection, "${Data.RAW_CONTACT_ID} = ? AND ${Data.MIMETYPE} = ?",
            arrayOf(raw.id.toString(), field.mime), null) ?: error("Android Contacts is unavailable.")
        return cursor.use { c ->
            check(c.count <= 256) { "This phone contact contains too many matching fields." }
            buildList {
                while (c.moveToNext()) {
                    val type = c.getString(4)?.toIntOrNull()
                    if (field == PhoneContactField.Birthday && type != Event.TYPE_BIRTHDAY) continue
                    val parts = if (field == PhoneContactField.PostalAddress) (6..12).map(c::getString) else emptyList()
                    val value = when (field) {
                        PhoneContactField.Title -> c.getString(6)
                        PhoneContactField.PostalAddress -> contactPostalValue(c.getString(3), parts)
                        else -> c.getString(3)
                    }?.trim().orEmpty()
                    val sibling = when (field) {
                        PhoneContactField.Company -> !c.getString(6).isNullOrBlank()
                        PhoneContactField.Title -> !c.getString(3).isNullOrBlank()
                        else -> false
                    }
                    val label = field.label(context.resources, type, c.getString(5))
                    add(FieldRow(c.getLong(0), c.getLong(1), c.getInt(2) != 0, value, label,
                        parts.any { !it.isNullOrBlank() }, sibling))
                }
            }
        }
    }

    private fun save(raw: RawEntry, key: String, mutation: ContentProviderOperation): Uri? {
        val checkContact = ContentProviderOperation.newAssertQuery(ContentUris.withAppendedId(Contacts.CONTENT_URI, raw.contactId))
            .withSelection("${Contacts.LOOKUP_KEY} = ?", arrayOf(key)).withExpectedCount(1).build()
        val checkRaw = ContentProviderOperation.newAssertQuery(ContentUris.withAppendedId(RawContacts.CONTENT_URI, raw.id))
            .withSelection(
                "${RawContacts.CONTACT_ID} = ? AND ${RawContacts.VERSION} = ? AND ${RawContacts.DELETED} = 0 AND ${RawContacts.RAW_CONTACT_IS_READ_ONLY} = 0",
                arrayOf(raw.contactId.toString(), raw.version.toString()),
            ).withExpectedCount(1).build()
        return try {
            cr.applyBatch(ContactsContract.AUTHORITY, arrayListOf(checkContact, checkRaw, mutation)).getOrNull(2)?.uri
        } catch (_: Exception) {
            error("The selected phone contact changed or Android could not save this field. Refresh it before retrying.")
        }
    }

    private fun verifySaved(raw: RawEntry, field: PhoneContactField, expected: String, type: Int?, custom: String?,
                            id: Long, label: String? = null) {
        val saved = runCatching { rows(raw, field, id).singleOrNull() }.getOrNull()
        val expectedLabel = label ?: field.label(context.resources, type, custom)
        check(saved != null && field.sameValue(saved.value, expected, region) && saved.label == expectedLabel) {
            "Android did not confirm the saved field. Refresh phone contacts before retrying."
        }
    }
}
