package io.most.shared

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.onStart
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put

private const val DialMatchLimit = 30
private val dialWords = Regex("[\\p{L}\\p{N}]+")
private fun nameWords(name: String): List<String> = dialWords.findAll(foldName(name)).map { it.value }.toList()

@Serializable
internal data class DialNumber(
    val name: String,
    val number: String,
    val personId: Long = 0,
    @SerialName("national_search") val nationalSearch: String = "",
)

internal data class DialMatch(val contact: DialNumber, val byNumber: Boolean)

/** Offsets into original tokens avoid allocating all the substrings of every phone number. */
private data class DialToken(val text: String, val offset: Int, val row: Int) {
    fun compare(other: String, start: Int = 0, prefix: Boolean = false): Int {
        val length = minOf(text.length - offset, other.length - start)
        for (i in 0 until length) {
            val cmp = text[offset + i].compareTo(other[start + i])
            if (cmp != 0) return cmp
        }
        return if (prefix && length == other.length - start) 0 else
            (text.length - offset).compareTo(other.length - start)
    }
}

private class DialPrefixIndex(tokens: List<DialToken>) {
    private val entries = tokens.sortedWith { a, b ->
        a.compare(b.text, b.offset).takeIf { it != 0 } ?: a.row.compareTo(b.row)
    }

    fun matches(query: String): Sequence<Int> = sequence {
        var low = 0
        var high = entries.size
        while (low < high) {
            val mid = low + (high - low) / 2
            if (entries[mid].compare(query, prefix = true) < 0) low = mid + 1 else high = mid
        }
        while (low < entries.size && entries[low].compare(query, prefix = true) == 0) {
            yield(entries[low++].row)
        }
    }
}

/** One prepared roster serves any number of keystrokes. Prefix searches enter a matching range
 * directly, without visiting unrelated contacts, and stop when the visible result cap is full. */
internal class DialSearchIndex(numbers: List<DialNumber>) {
    private val rows = numbers.filter { dialInput(it.number).any { ch -> ch in '0'..'9' } }
    private val names = rows.map { nameWords(it.name) }
    private val numberKeys = rows.map { dialSearchNumber(it.number) }
    private val numberIndex = DialPrefixIndex(buildList {
        for ((row, number) in numberKeys.withIndex()) {
            for (start in number.digits.indices) add(DialToken(number.digits, start, row))
            val national = rows[row].nationalSearch
            if (national.isNotEmpty() && national != number.digits) add(DialToken(national, 0, row))
        }
    })
    private val internationalIndex = DialPrefixIndex(buildList {
        for ((row, number) in numberKeys.withIndex()) {
            if (number.international) add(DialToken(number.digits, 0, row))
        }
    })
    private val nameIndex = DialPrefixIndex(buildList {
        names.forEachIndexed { row, words ->
            for (word in words.distinct()) add(DialToken(word, 0, row))
        }
    })
    private val t9Index = DialPrefixIndex(buildList {
        names.forEachIndexed { row, words ->
            for (token in words.map(::t9Word).filter(String::isNotEmpty).distinct()) add(DialToken(token, 0, row))
        }
    })

    fun search(query: String, limit: Int = DialMatchLimit): List<DialMatch> {
        if (query.isBlank() || limit <= 0) return emptyList()
        val cap = minOf(limit, DialMatchLimit)
        val hits = ArrayList<DialMatch>(cap)
        val seen = HashSet<Long>()
        fun emit(candidates: Sequence<Int>, byNumber: Boolean, eligible: (Int) -> Boolean = { true }) {
            for (i in candidates) {
                if (hits.size == cap) break
                val row = rows[i]
                if (eligible(i) && seen.add(row.personId)) hits.add(DialMatch(row, byNumber))
            }
        }
        val number = dialSearchNumber(query)
        val digits = number.digits
        if (digits.any { it in '0'..'9' }) {
            if (number.international) {
                emit(internationalIndex.matches(digits), byNumber = true)
            } else {
                emit(numberIndex.matches(digits), byNumber = true) {
                    rows[it].nationalSearch == digits || numberKeys[it].digits == digits
                }
                emit(numberIndex.matches(digits), byNumber = true)
                if (digits.all { it in '0'..'9' }) emit(t9Index.matches(digits), byNumber = false)
            }
        } else if (dialInput(query).isEmpty()) {
            val terms = nameWords(query)
            val anchor = terms.maxByOrNull { it.length } ?: return emptyList()
            emit(nameIndex.matches(anchor), byNumber = false) { row ->
                terms.all { term -> names[row].any { it.startsWith(term) } }
            }
        }
        return hits
    }
}

private data class DialSearchNumber(val digits: String, val international: Boolean)

private fun dialSearchNumber(query: String): DialSearchNumber {
    val input = dialInput(query)
    val accessPrefix = input.startsWith("00") && input.all { it in '0'..'9' }
    val digits = input.filter { it in '0'..'9' || it == '#' || it == '*' }
    return DialSearchNumber(if (accessPrefix) digits.drop(2) else digits, accessPrefix || input.startsWith('+'))
}

/** Do not turn a name with digits into a number when offering Call, Text, or Add contact. */
internal fun dialInput(query: String): String {
    val spelling = buildString {
        for (character in query) {
            val digit = character.digitToIntOrNull()
            when {
                digit != null -> append(digit)
                character in "+*#,;().-\u2010\u2011\u2012\u2013\u2014" || character.isWhitespace() -> append(character)
                else -> return ""
            }
        }
    }
    return dialable(spelling)
}

internal data class DialSearchData(val recents: List<DialNumber> = emptyList(), val contacts: DialSearchIndex? = null)

private const val CallHistoryAccount = "androidcalllog:device"
private const val DeviceContactsAccount = "androidcontacts:device"

private fun JsonObject.dialAccountChanged(account: String): Boolean =
    type() == "account.changed" && ((this["account"] as? JsonObject)?.get("id") as? JsonPrimitive)?.content == account

/** Recents never wait for roster assembly. One scope's data goes away synchronously when the
 * profile, permissions, or owner changes, and preloading is shared by repeated Hub openings. */
@Composable
internal fun rememberDialSearchData(
    api: Api,
    profileId: String?,
    enabled: Boolean,
    callAccess: Boolean = CallHistoryHook.access.collectAsState().value == CallHistoryAccess.On,
    contactAccess: Boolean = PhoneContactsHook.access.collectAsState().value == ContactsAccess.On,
    /** False for a screen that [AppForeground] does not describe. */
    pauseInBackground: Boolean = true,
): DialSearchData {
    var recents by remember(api, profileId, enabled, callAccess) { mutableStateOf(emptyList<DialNumber>()) }
    var contacts by remember(api, profileId, enabled, contactAccess) { mutableStateOf<DialSearchIndex?>(null) }
    LaunchedEffect(api, profileId, enabled, callAccess) {
        if (!enabled || !callAccess) return@LaunchedEffect
        api.client.events.filter { it.dialAccountChanged(CallHistoryAccount) || it.type() == "profiles.changed" }
            .onStart { emit(JsonObject(emptyMap())) }.collectLatest { event ->
                if (event.type() == "profiles.changed") recents = emptyList()
                if (pauseInBackground) AppForeground.await() // no core reads while the app is in the background; one refresh on return
                try {
                    recents = withContext(Dispatchers.Default) {
                        api.client.request<List<DialNumber>>("calllog.recent_dial_numbers", buildJsonObject {
                            profileId?.let { put("profile_id", it) }
                        })
                    }
                } catch (e: Exception) {
                    e.rethrowCancellation()
                    recents = emptyList()
                }
            }
    }
    LaunchedEffect(api, profileId, enabled, contactAccess) {
        if (!enabled) return@LaunchedEffect
        api.client.events.filter { it.dialAccountChanged(DeviceContactsAccount) ||
            it.type() in setOf("directory.changed", "people.changed", "profiles.changed")
        }.onStart { emit(JsonObject(emptyMap())) }.collectLatest { event ->
            if (event.type() == "profiles.changed") contacts = null
            if (pauseInBackground) AppForeground.await()
            try {
                contacts = withContext(Dispatchers.Default) {
                    val rows = api.client.request<List<DialNumber>>("contacts.dial_numbers", buildJsonObject {
                        profileId?.let { put("profile_id", it) }
                        put("device_contacts", contactAccess)
                    })
                    DialSearchIndex(rows)
                }
            } catch (e: Exception) {
                e.rethrowCancellation()
                contacts = null
            }
        }
    }
    return DialSearchData(recents, contacts)
}
