package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.toSize
import androidx.compose.material3.IconButton
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

// The dial pad (phone.md "Placing a call", views.md "Hub search"): its keys, T9 matching of names
// and numbers, and the composables the dial screen, the in-call keypad and the empty search share.
// In the Rotary style the dial screen and the empty search show RotaryPhone instead of the keys.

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

/** Only the characters a phone number can be dialled with: digits, *, #, a leading + and pauses. */
fun dialable(input: String): String = buildString {
    for (c in input.trim()) when {
        c in '0'..'9' || c == '*' || c == '#' || c == ',' || c == ';' -> append(c)
        c == '+' && isEmpty() -> append(c)
    }
}

/** Reports where the dial pad's parts are laid out, for the layout tests; null in the app. */
val LocalDialPadProbe = staticCompositionLocalOf<((String, Rect) -> Unit)?> { null }

@Composable
internal fun Modifier.dialProbe(tag: String): Modifier {
    val probe = LocalDialPadProbe.current ?: return this
    return this.onGloballyPositioned { probe(tag, Rect(it.positionInRoot(), it.size.toSize())) }
}

/** The smallest height of a key, so each is an easy touch target. */
const val DialKeyMinHeight = 64

/**
 * The 3×4 grid of keys. The keys share the width they are given in three equal columns, and are at
 * least [DialKeyMinHeight] dp tall. Holding 0 types + (views.md "Hub search").
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DialPadKeys(onKey: (Char) -> Unit, modifier: Modifier = Modifier, circular: Boolean = false) {
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (row in DialKeys.chunked(3)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                for ((digit, letters) in row) {
                    BoxWithConstraints(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                        val shape = if (circular) CircleShape else RoundedCornerShape(percent = 50)
                        val size = if (circular) Modifier.size(minOf(maxWidth, DialKeyMinHeight.dp))
                            else Modifier.fillMaxWidth().heightIn(min = DialKeyMinHeight.dp)
                        Surface(
                            shape = shape,
                            color = MaterialTheme.colorScheme.surfaceVariant,
                            modifier = size.dialProbe("key:$digit").clip(shape)
                                .combinedClickable(
                                    onClick = { onKey(digit) },
                                    onLongClick = if (digit == '0') ({ onKey('+') }) else null,
                                )
                                .semantics { contentDescription = if (letters.isBlank()) "$digit" else "$digit $letters" },
                        ) {
                            Column(Modifier.heightIn(min = DialKeyMinHeight.dp), horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.Center) {
                                Text(digit.toString(), fontSize = 28.sp, fontWeight = FontWeight.Medium)
                                if (letters.isNotEmpty()) {
                                    Text(letters, fontSize = 11.sp, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

private val CallGreen = Color(0xFF137333)
internal const val DialCallDiameter = 76

/** The big green Call button; holding it asks for the SIM (phone.md "Placing a call"). */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DialCallButton(enabled: Boolean, onCall: () -> Unit, onLongCall: (() -> Unit)? = null, modifier: Modifier = Modifier) {
    Surface(
        shape = CircleShape,
        color = if (enabled) CallGreen else MaterialTheme.colorScheme.surfaceVariant,
        modifier = modifier.size(DialCallDiameter.dp).clip(CircleShape)
            .combinedClickable(enabled = enabled, onClick = onCall, onLongClick = onLongCall)
            .semantics { contentDescription = "Call" },
    ) {
        Box(contentAlignment = Alignment.Center) {
            val tint = if (enabled) Color.White else MaterialTheme.colorScheme.onSurfaceVariant
            Icon(Glyphs.Phone, contentDescription = null, tint = tint, modifier = Modifier.size(30.dp))
        }
    }
}

/** The Message button beside Call: it searches for the typed number (views.md "Hub search"). */
@Composable
fun DialMessageButton(enabled: Boolean, onMessage: () -> Unit, modifier: Modifier = Modifier) {
    Surface(
        shape = RoundedCornerShape(percent = 50),
        color = MaterialTheme.colorScheme.secondaryContainer,
        modifier = modifier.height(DialKeyMinHeight.dp).clip(RoundedCornerShape(percent = 50))
            .clickable(enabled = enabled, onClick = onMessage),
    ) {
        Box(contentAlignment = Alignment.Center) {
            Text("Message", fontSize = 18.sp, fontWeight = FontWeight.Medium,
                color = MaterialTheme.colorScheme.onSecondaryContainer.copy(alpha = if (enabled) 1f else 0.5f))
        }
    }
}

/** The ⌫ key: a tap deletes one character, holding clears them all. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun DialBackspace(onDelete: () -> Unit, onClear: () -> Unit, enabled: Boolean, modifier: Modifier = Modifier) {
    Box(
        modifier.size(56.dp).clip(CircleShape)
            .combinedClickable(enabled = enabled, onClick = onDelete, onLongClick = onClear)
            .semantics { contentDescription = "Delete" },
        contentAlignment = Alignment.Center,
    ) {
        Text("⌫", fontSize = 22.sp, color = if (enabled) MaterialTheme.colorScheme.onSurface else Color.Transparent)
    }
}

/** Side padding of the dial pad: the keys and buttons span the width inside it. */
const val DialPadSidePadding = 16

/**
 * The full-width dial pad: the typed number at the top ([onMessage]'s Message beside it),
 * [matches] under it (given the remaining height when the panel has a bounded height), the keys or
 * the rotary phone, and the bottom row: the contact button, Call in the centre and ⌫ (hold to
 * clear). [onCall] gets the number and whether the user held Call to pick a SIM. The dial screen
 * and the empty search both use it.
 */
@Composable
fun DialPadPanel(
    number: String,
    onNumber: (String) -> Unit,
    onCall: (String, Boolean) -> Unit,
    modifier: Modifier = Modifier,
    onMessage: ((String) -> Unit)? = null,
    style: DialPadStyle = rememberDialPadStyle(),
    touchExploration: Boolean = rememberTouchExplorationOn(),
    /** The contact button left of Call: Add contact for an unsaved number, the profile for a known one. */
    onOpenContact: ((String) -> Unit)? = null,
    knownContact: Boolean = false,
    showControls: Boolean = true,
    matches: (@Composable ColumnScope.() -> Unit)? = null,
) {
    // The panel is removed when the Hub closes its pad or DialActivity finishes.
    var useKeypad by rememberSaveable { mutableStateOf(false) }
    val visibleStyle = if (useKeypad) DialPadStyle.Keypad else style
    val sides = Modifier.fillMaxWidth().padding(horizontal = DialPadSidePadding.dp)
    Column(modifier.fillMaxWidth().padding(vertical = 8.dp)) {
        if (showControls) Row(sides.dialProbe("number"), verticalAlignment = Alignment.CenterVertically) {
            Spacer(Modifier.width(DialSideButton.dp))
            Text(
                number.ifEmpty { " " }, fontSize = 32.sp, maxLines = 1, textAlign = TextAlign.Center,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).padding(vertical = 8.dp),
            )
            Box(Modifier.width(DialSideButton.dp), contentAlignment = Alignment.Center) {
                if (onMessage != null) TextButton(onClick = { onMessage(number) }, enabled = number.isNotEmpty(),
                    modifier = Modifier.dialProbe("message")) { Text("Text") }
            }
        }
        matches?.invoke(this)
        if (showControls) {
            Spacer(Modifier.height(8.dp))
            if (visibleStyle == DialPadStyle.Rotary) {
                // The rotary phone (phone.md "Rotary dial"): the wheel enters digits, the handset calls.
                RotaryPhone(
                    canCall = number.isNotEmpty(), onDigit = { onNumber(dialable(number + it)) },
                    onCall = { pick -> onCall(number, pick) }, modifier = sides.dialProbe("rotary"),
                )
            } else {
                DialPadKeys(onKey = { onNumber(dialable(number + it)) }, modifier = sides.dialProbe("keypad"), circular = true)
            }
            val showCall = dialCallButtonVisible(visibleStyle, touchExploration)
            Spacer(Modifier.height(16.dp))
            Row(sides, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Box(Modifier.size(DialSideButton.dp), contentAlignment = Alignment.Center) {
                    if (number.any(Char::isDigit) && onOpenContact != null) {
                        IconButton(onClick = { onOpenContact(number) }, modifier = Modifier.size(DialSideButton.dp).dialProbe("contact")) {
                            Icon(
                                if (knownContact) Glyphs.Contact else Glyphs.PersonAdd,
                                contentDescription = if (knownContact) "Open contact profile" else "Add contact",
                                modifier = Modifier.size(26.dp),
                            )
                        }
                    }
                }
                Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                    if (showCall) DialCallButton(
                        enabled = number.isNotEmpty(), onCall = { onCall(number, false) }, onLongCall = { onCall(number, true) },
                        modifier = Modifier.dialProbe("call"),
                    )
                }
                DialBackspace(onDelete = { onNumber(number.dropLast(1)) }, onClear = { onNumber("") }, enabled = number.isNotEmpty(),
                    modifier = Modifier.dialProbe("backspace"))
            }
            if (visibleStyle == DialPadStyle.Rotary) {
                TextButton(
                    onClick = { useKeypad = true },
                    modifier = Modifier.align(Alignment.CenterHorizontally).dialProbe("regular-style"),
                ) { Text("Regular dial pad") }
            }
        }
    }
}

/** The side buttons' size on the dial pad's bottom row. */
const val DialSideButton = 56

/** The dedicated Android screen shares the same recent numbers and keypad contact matches. */
@Composable
fun StandaloneDialPad(
    api: Api,
    query: String,
    profiles: ProfileState,
    callAccess: Boolean,
    contactAccess: Boolean,
    onQuery: (String) -> Unit,
    onCall: (String, Boolean) -> Unit,
    onOpenContact: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val data = rememberDialSearchData(api, profiles.scopeId, profiles.loaded, callAccess, contactAccess)
    DialSearch(query, onQuery, modifier = modifier, onOpenContact = onOpenContact, onCall = onCall,
        knownContact = rememberKnownDialContact(api, dialInput(query), profiles), data = data)
}

/** The Hub's phone-only search, with a shared keypad and local result presentation. */
@Composable
internal fun DialSearch(
    query: String,
    onQuery: (String) -> Unit,
    onMessage: ((String) -> Unit)? = null,
    modifier: Modifier = Modifier,
    onOpenContact: ((String) -> Unit)? = null,
    knownContact: Boolean = false,
    data: DialSearchData = DialSearchData(),
    onCall: (String, Boolean) -> Unit = { number, pick ->
        PhoneAppHook.placeCall?.invoke(number, pick) ?: PhoneAppHook.openDialPad?.invoke(number)
    },
) {
    var matches by remember(data.contacts, query) { mutableStateOf<List<DialNumber>?>(null) }
    val recent = query.isBlank()
    LaunchedEffect(data.contacts, query) {
        if (!recent) matches = withContext(Dispatchers.Default) {
            data.contacts?.search(query)?.map { it.contact }
        }
    }
    val rows = if (recent) data.recents else matches.orEmpty()
    val input = dialInput(query)
    Column(modifier.fillMaxWidth()) {
        DialPadPanel(input, onNumber = onQuery, onCall = onCall, modifier = Modifier.weight(1f), onMessage = onMessage,
            onOpenContact = onOpenContact, knownContact = knownContact, showControls = recent || input.isNotEmpty()) {
            LazyColumn(Modifier.weight(1f).fillMaxWidth().dialProbe("matches")) {
                if (recent && rows.isNotEmpty()) item {
                    Text("Recent numbers", style = MaterialTheme.typography.labelMedium,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
                }
                if (!recent && matches?.isEmpty() == true) item {
                    Text("No matching contacts", style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                }
                items(rows, key = { "${it.personId}:${it.number}" }) { row ->
                    val number = dialInput(row.number)
                    Row(Modifier.fillMaxWidth().dialProbe("dial-result").clickable { onQuery(number) }
                        .padding(horizontal = 16.dp, vertical = 4.dp),
                        verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(row.name.ifBlank { row.number }, style = MaterialTheme.typography.bodyLarge, maxLines = 1)
                            if (row.name.isNotBlank() && row.name != row.number) {
                                Text(row.number, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                        if (onMessage != null) TextButton(onClick = { onMessage(number) }) { Text("Message") }
                        TextButton(onClick = { onCall(number, false) }) { Text("Call") }
                    }
                }
            }
        }
    }
}
