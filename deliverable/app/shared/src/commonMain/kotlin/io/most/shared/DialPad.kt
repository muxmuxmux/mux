package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.foundation.clickable
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

// The dial pad (phone.md "Placing a call", views.md "Hub search"): its keys, T9 matching of names
// and numbers, and the composables the dial screen, the in-call keypad and the empty search share.

/** The twelve keys, in reading order, with the letters printed under each digit. */
val DialKeys: List<Pair<Char, String>> = listOf(
    '1' to "", '2' to "ABC", '3' to "DEF",
    '4' to "GHI", '5' to "JKL", '6' to "MNO",
    '7' to "PQRS", '8' to "TUV", '9' to "WXYZ",
    '*' to "", '0' to "+", '#' to "",
)

private val letterDigit: Map<Char, Char> = buildMap {
    for ((digit, letters) in DialKeys) if (letters != "+") for (l in letters) put(l.lowercaseChar(), digit)
}

/** The T9 digit of a letter or digit after accent folding, or null for anything else. */
fun t9Digit(c: Char): Char? = when {
    c in '0'..'9' -> c
    else -> foldName(c.toString()).singleOrNull()?.let { letterDigit[it] }
}

/** A name word as T9 digits; characters without a key are dropped. */
fun t9Word(word: String): String = buildString { for (c in word) t9Digit(c)?.let(::append) }

private val nameWords = Regex("[\\p{L}\\p{N}]+")

/** Whether a word of [name] starts with the letters on the keys [digits] (T9). */
fun t9NameMatches(name: String, digits: String): Boolean {
    if (digits.isEmpty() || digits.any { it !in '0'..'9' }) return false
    return nameWords.findAll(name).any { t9Word(it.value).startsWith(digits) }
}

/** Whether [number]'s digits contain the typed digits; a leading + is ignored on both sides. */
fun numberMatches(number: String, digits: String): Boolean {
    val typed = digits.filter { it in '0'..'9' }
    if (typed.isEmpty()) return false
    return number.filter { it in '0'..'9' }.contains(typed)
}

/** Only the characters a phone number can be dialled with: digits, *, #, a leading + and pauses. */
fun dialable(input: String): String = buildString {
    for (c in input.trim()) when {
        c in '0'..'9' || c == '*' || c == '#' || c == ',' || c == ';' -> append(c)
        c == '+' && isEmpty() -> append(c)
    }
}

/** Whether a search query is dial-pad input: only digits and dial symbols (views.md "Hub search"). */
fun isDialPadQuery(query: String): Boolean =
    query.isNotEmpty() && query.all { it in '0'..'9' || it == '*' || it == '#' || it == '+' }

/** One person matched by the typed digits, with the number to call. */
data class DialMatch(val name: String, val number: String, val byNumber: Boolean)

/**
 * The people matching [digits]: by number first, then by T9 name, each once, with the matching
 * number (or the first number for a name match). [people] pairs a name with its numbers.
 */
fun dialMatches(people: List<Pair<String, List<String>>>, digits: String, limit: Int = 30): List<DialMatch> {
    if (digits.isEmpty()) return emptyList()
    val byNumber = mutableListOf<DialMatch>()
    val byName = mutableListOf<DialMatch>()
    for ((name, numbers) in people) {
        if (numbers.isEmpty()) continue
        val hit = numbers.firstOrNull { numberMatches(it, digits) }
        when {
            hit != null -> byNumber += DialMatch(name, hit, byNumber = true)
            t9NameMatches(name, digits) -> byName += DialMatch(name, numbers.first(), byNumber = false)
        }
    }
    return (byNumber + byName).distinctBy { it.name to it.number }.take(limit)
}

/** The 4×3 grid of keys. Holding 0 types + (views.md "Hub search"). */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DialPadKeys(onKey: (Char) -> Unit, modifier: Modifier = Modifier, keySize: Int = 72) {
    Column(modifier, verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        for (row in DialKeys.chunked(3)) {
            Row(horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                for ((digit, letters) in row) {
                    Surface(
                        shape = CircleShape,
                        color = MaterialTheme.colorScheme.surfaceVariant,
                        modifier = Modifier.size(keySize.dp).clip(CircleShape)
                            .combinedClickable(
                                onClick = { onKey(digit) },
                                onLongClick = if (digit == '0') ({ onKey('+') }) else null,
                            )
                            .semantics { contentDescription = if (letters.isBlank()) "$digit" else "$digit $letters" },
                    ) {
                        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                            Text(digit.toString(), fontSize = 26.sp, fontWeight = FontWeight.Medium)
                            if (letters.isNotEmpty()) {
                                Text(letters, fontSize = 10.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
            }
        }
    }
}

/** The green round Call button; holding it asks for the SIM (phone.md "Placing a call"). */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DialCallButton(enabled: Boolean, onCall: () -> Unit, onLongCall: (() -> Unit)? = null, size: Int = 64) {
    Surface(
        shape = CircleShape,
        color = if (enabled) Color(0xFF34A853) else MaterialTheme.colorScheme.surfaceVariant,
        modifier = Modifier.size(size.dp).clip(CircleShape)
            .combinedClickable(enabled = enabled, onClick = onCall, onLongClick = onLongCall)
            .semantics { contentDescription = "Call" },
    ) {
        Box(contentAlignment = Alignment.Center) {
            Icon(Glyphs.Phone, contentDescription = null, tint = Color.White, modifier = Modifier.size(28.dp))
        }
    }
}

/** The ⌫ key: a tap deletes one character, holding clears them all. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DialBackspace(onDelete: () -> Unit, onClear: () -> Unit, enabled: Boolean) {
    Box(
        Modifier.size(56.dp).clip(CircleShape)
            .combinedClickable(enabled = enabled, onClick = onDelete, onLongClick = onClear)
            .semantics { contentDescription = "Delete" },
        contentAlignment = Alignment.Center,
    ) {
        Text("⌫", fontSize = 22.sp, color = if (enabled) MaterialTheme.colorScheme.onSurface else Color.Transparent)
    }
}

/**
 * The dial pad with its number line, ⌫ and Call: the dial screen and the empty search both use it.
 * [onCall] gets the number and whether the user held Call to pick a SIM.
 */
@Composable
fun DialPadPanel(number: String, onNumber: (String) -> Unit, onCall: (String, Boolean) -> Unit, modifier: Modifier = Modifier,
    showNumber: Boolean = true) {
    Column(modifier.fillMaxWidth().padding(vertical = 8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        if (showNumber) {
            Text(
                number.ifEmpty { " " }, fontSize = 32.sp, maxLines = 1,
                modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp),
            )
        }
        DialPadKeys(onKey = { onNumber(dialable(number + it)) })
        Spacer(Modifier.height(12.dp))
        Row(verticalAlignment = Alignment.CenterVertically) {
            Spacer(Modifier.width(56.dp))
            Spacer(Modifier.width(24.dp))
            DialCallButton(enabled = number.isNotEmpty(), onCall = { onCall(number, false) }, onLongCall = { onCall(number, true) })
            Spacer(Modifier.width(24.dp))
            DialBackspace(onDelete = { onNumber(number.dropLast(1)) }, onClear = { onNumber("") }, enabled = number.isNotEmpty())
        }
    }
}

/**
 * The dial pad as the empty All search while mux is the phone app (views.md "Hub search"): digits
 * go into the search field, the phone's contacts that match sit above the pad.
 */
@Composable
fun DialSearch(
    query: String,
    onQuery: (String) -> Unit,
    onMessage: (String) -> Unit,
    onHide: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val contacts by produceState<List<Pair<String, List<String>>>>(emptyList()) {
        value = runCatching { PhoneAppHook.dialContacts?.invoke() }.getOrNull().orEmpty()
    }
    val digits = query.filter { it in '0'..'9' }
    val matches = remember(contacts, digits) { dialMatches(contacts, digits) }
    fun call(number: String, pick: Boolean) {
        PhoneAppHook.placeCall?.invoke(number, pick) ?: PhoneAppHook.openDialPad?.invoke(number)
    }
    Column(modifier.fillMaxWidth()) {
        LazyColumn(Modifier.weight(1f).fillMaxWidth()) {
            items(matches, key = { it.name + "|" + it.number }) { m ->
                Row(Modifier.fillMaxWidth().clickable { onQuery(dialable(m.number)) }.padding(horizontal = 16.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(m.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1)
                        Text(m.number, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                    TextButton(onClick = { onMessage(m.number) }) { Text("Message") }
                    TextButton(onClick = { call(m.number, false) }) { Text("Call") }
                }
            }
        }
        DialPadPanel(query, onNumber = onQuery, onCall = ::call, showNumber = false)
        TextButton(onClick = onHide, modifier = Modifier.align(Alignment.CenterHorizontally)) { Text("Hide dial pad") }
    }
}
