package io.most.shared

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.sp
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.layout.positionInRoot
import androidx.compose.ui.platform.LocalDensity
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
fun DialPadKeys(
    onKey: (Char) -> Unit,
    modifier: Modifier = Modifier,
    circular: Boolean = false,
    columnSpacing: Dp = 12.dp,
    rowSpacing: Dp = 8.dp,
    circularKeyDiameter: Dp = DialKeyMinHeight.dp,
) {
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(rowSpacing)) {
        for (row in DialKeys.chunked(3)) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(columnSpacing)) {
                for ((digit, letters) in row) {
                    BoxWithConstraints(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                        val shape = if (circular) CircleShape else RoundedCornerShape(percent = 50)
                        val size = if (circular) Modifier.size(minOf(maxWidth, circularKeyDiameter))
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
fun DialCallButton(
    enabled: Boolean,
    onCall: () -> Unit,
    onLongCall: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
    showLabel: Boolean = false,
) {
    Surface(
        shape = CircleShape,
        color = if (enabled) CallGreen else MaterialTheme.colorScheme.surfaceVariant,
        modifier = modifier.size(DialCallDiameter.dp).clip(CircleShape)
            .combinedClickable(enabled = enabled, role = Role.Button, onClick = onCall, onLongClick = onLongCall)
            .semantics { contentDescription = "Call" },
    ) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
            val tint = if (enabled) Color.White else MaterialTheme.colorScheme.onSurfaceVariant
            Icon(Glyphs.Phone, contentDescription = null, tint = tint, modifier = Modifier.size(if (showLabel) 24.dp else 30.dp))
            if (showLabel) Text("Call", color = tint, style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.clearAndSetSemantics {})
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
private val PhoneDialPadGap = 8.dp
private val PhoneDialInset = 16.dp
private val PhoneDialKeyDiameter = 72.dp
private val PhoneDialKeyGap = 12.dp
internal val PhoneDialCardWidth = PhoneDialKeyDiameter * 3 + PhoneDialKeyGap * 2 + PhoneDialInset * 2
private val PhoneDialMinAreaHeight = 540.dp

// On a wide viewport, keep the bottom gutter from growing taller than the Call control.
private fun phoneDialBottomTarget(width: Dp): Dp =
    ((width - PhoneDialCardWidth) / 2).coerceIn(PhoneDialPadGap, DialCallDiameter.dp)

/**
 * The dial pad has an optional number display for screens without an editable dial field,
 * [matches], the keys or rotary phone, and a bottom row with Contact, Call and ⌫ (hold to clear).
 * [onCall] gets the number and whether the user held Call to pick a SIM.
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
    compact: Boolean = false,
    showNumber: Boolean = true,
    matches: (@Composable ColumnScope.() -> Unit)? = null,
) {
    // Keys pressed before the next redraw build on each other, not on the number last drawn.
    val entry = remember { DialEntry(number) }
    SideEffect { entry.number = number }
    fun enter(value: String) {
        entry.number = value
        onNumber(value)
    }
    fun call(pick: Boolean) {
        if (entry.number.isNotEmpty()) onCall(entry.number, pick)
    }
    // The panel is removed when the Hub closes its pad or DialActivity finishes.
    var useKeypad by rememberSaveable { mutableStateOf(false) }
    val visibleStyle = if (useKeypad) DialPadStyle.Keypad else style
    val sides = Modifier.fillMaxWidth().padding(horizontal = if (compact) PhoneDialInset else DialPadSidePadding.dp)
    val columnGap = if (compact) PhoneDialKeyGap else 12.dp

    @Composable
    fun NumberText(modifier: Modifier) {
        Text(number.ifEmpty { " " }, fontSize = 32.sp, maxLines = 1,
            textAlign = TextAlign.Center, overflow = TextOverflow.Ellipsis,
            modifier = modifier.padding(vertical = 8.dp).dialProbe("number"))
    }

    @Composable
    fun Keypad() {
        DialPadKeys(onKey = { enter(dialable(entry.number + it)) }, modifier = sides.dialProbe("keypad"),
            circular = true, columnSpacing = columnGap, rowSpacing = if (compact) PhoneDialKeyGap else 8.dp,
            circularKeyDiameter = if (compact) PhoneDialKeyDiameter else DialKeyMinHeight.dp)
    }

    @Composable
    fun Phone(modifier: Modifier, controls: (@Composable () -> Unit)? = null) {
        RotaryPhone(number.isNotEmpty(), onDigit = { enter(dialable(entry.number + it)) },
            onCall = { pick -> call(pick) }, modifier = modifier.dialProbe("rotary"),
            controls = controls)
    }

    @Composable
    fun RegularStyle(modifier: Modifier = Modifier) {
        TextButton(onClick = { useKeypad = true }, modifier = modifier.dialProbe("regular-style")) {
            Text("Regular dial pad")
        }
    }

    val showCall = dialCallButtonVisible(visibleStyle, touchExploration)

    @Composable
    fun BottomControls(rotaryFallback: Boolean = false) {
        Row(if (compact && showCall) sides.heightIn(min = DialCallDiameter.dp) else sides,
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(columnGap)) {
            Box(Modifier.size(DialSideButton.dp), contentAlignment = Alignment.Center) {
                if (number.any(Char::isDigit) && onOpenContact != null) {
                    IconButton(onClick = { onOpenContact(entry.number) }, modifier = Modifier.size(DialSideButton.dp).dialProbe("contact")) {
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
                    enabled = number.isNotEmpty(), onCall = { call(false) }, onLongCall = { call(true) },
                    modifier = Modifier.dialProbe("call"), showLabel = compact,
                ) else if (rotaryFallback) RegularStyle()
            }
            DialBackspace(onDelete = { enter(entry.number.dropLast(1)) }, onClear = { enter("") }, enabled = number.isNotEmpty(),
                modifier = Modifier.dialProbe("backspace"))
        }
    }

    if (compact && showControls) {
        if (visibleStyle == DialPadStyle.Rotary) {
            Phone(modifier) {
                Column(Modifier.fillMaxWidth().padding(bottom = PhoneDialInset)) {
                    // Touch exploration keeps Call and the keypad switch separately reachable.
                    if (showCall) RegularStyle(Modifier.align(Alignment.CenterHorizontally))
                    BottomControls(rotaryFallback = true)
                }
            }
        } else {
            Surface(modifier.dialProbe("floating-keypad-surface"), shape = RoundedCornerShape(16.dp),
                tonalElevation = 3.dp, shadowElevation = 4.dp) {
                Column(Modifier.fillMaxWidth().padding(vertical = PhoneDialInset)) {
                    Keypad()
                    Spacer(Modifier.height(PhoneDialPadGap))
                    BottomControls()
                }
            }
        }
        return
    }

    Column(modifier.fillMaxWidth().padding(vertical = 8.dp)) {
        if (showControls) Row(sides, verticalAlignment = Alignment.CenterVertically) {
            Spacer(Modifier.width(DialSideButton.dp))
            Box(Modifier.weight(1f)) {
                if (showNumber) NumberText(Modifier.fillMaxWidth())
            }
            Box(Modifier.width(DialSideButton.dp), contentAlignment = Alignment.Center) {
                if (onMessage != null) TextButton(onClick = { onMessage(entry.number) }, enabled = number.isNotEmpty(),
                    modifier = Modifier.dialProbe("message")) { Text("Text") }
            }
        }
        matches?.invoke(this)
        if (showControls) {
            Spacer(Modifier.height(8.dp))
            if (visibleStyle == DialPadStyle.Rotary) Phone(sides) else Keypad()
            Spacer(Modifier.height(16.dp))
            BottomControls()
            if (visibleStyle == DialPadStyle.Rotary) RegularStyle(Modifier.align(Alignment.CenterHorizontally))
        }
    }
}

/** The number on the dial pad, including keys pressed since it was last drawn. */
private class DialEntry(var number: String)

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
    val data = rememberDialSearchData(api, profiles.scopeId, profiles.loaded, callAccess, contactAccess,
        pauseInBackground = false)
    DialSearch(query, onQuery, modifier = modifier, onOpenContact = onOpenContact, onCall = onCall,
        knownContact = rememberKnownDialContact(api, dialInput(query), profiles), data = data)
}

internal fun RailChannel?.isPhonePage(): Boolean = this?.key == PhoneChannel.key || this?.group == RailGroup.Phone

internal fun placeMuxDialCall(number: String, pickSim: Boolean) {
    PhoneAppHook.placeCall?.invoke(number, pickSim) ?: PhoneAppHook.openDialPad?.invoke(number)
}

/** Phone opens the saved dial pad style, with the call list available in the same page. */
@Composable
internal fun PhonePageDialPad(
    query: String,
    onQuery: (String) -> Unit,
    onKeypadQuery: (String) -> Unit,
    onHistory: () -> Unit,
    onCall: (String, Boolean) -> Unit,
    onMessage: (String) -> Unit,
    onOpenContact: ((String) -> Unit)?,
    knownContact: Boolean,
    data: DialSearchData,
) {
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            SharedSearchField(query, onQuery, "Search or dial a number", modifier = Modifier.weight(1f).dialProbe("phone-query"))
            TextButton(onClick = onHistory, modifier = Modifier.dialProbe("call-history")) { Text("Call history") }
        }
        BoxWithConstraints(Modifier.weight(1f).fillMaxWidth()) {
            // Keep the top of the keypad visible and let short windows scroll to its bottom controls.
            val scrollHeight = PhoneDialMinAreaHeight + phoneDialBottomTarget(maxWidth) - PhoneDialPadGap
            val canMatchSideGutters = maxWidth <= PhoneDialCardWidth + DialCallDiameter.dp * 2
            val minimumHeight = if (canMatchSideGutters) scrollHeight else PhoneDialMinAreaHeight
            val short = maxHeight < minimumHeight
            Box(if (short) Modifier.fillMaxSize().verticalScroll(rememberScrollState()) else Modifier.fillMaxSize()) {
                DialSearch(query, onKeypadQuery, onMessage = onMessage,
                    modifier = if (short) Modifier.height(scrollHeight) else Modifier.fillMaxSize(),
                    onOpenContact = onOpenContact, knownContact = knownContact, data = data,
                    onCall = onCall, floating = true)
            }
        }
    }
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
    onCall: (String, Boolean) -> Unit = ::placeMuxDialCall,
    style: DialPadStyle = rememberDialPadStyle(),
    floating: Boolean = false,
    numberInSearchField: Boolean = false,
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
    val showControls = recent || input.isNotEmpty()
    val empty = matches?.isEmpty() == true
    if (floating) {
        var padHeight by remember { mutableStateOf(0) }
        BoxWithConstraints(modifier.fillMaxWidth().dialProbe("phone-dial-area")) {
            val availableBottom = maxOf(PhoneDialPadGap, maxHeight - PhoneDialMinAreaHeight + PhoneDialPadGap)
            val bottomInset = minOf(phoneDialBottomTarget(maxWidth), availableBottom)
            val reserved = if (showControls) with(LocalDensity.current) { padHeight.toDp() } + bottomInset + PhoneDialPadGap else 0.dp
            // The tail padding lets even the last row scroll above the card.
            DialSearchResults(rows, recent, empty, onQuery, onMessage, onCall,
                Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = reserved))
            if (showControls) DialPadPanel(
                input, onNumber = onQuery, onCall = onCall, style = style,
                onOpenContact = onOpenContact, knownContact = knownContact, compact = true, showNumber = false,
                modifier = Modifier.align(Alignment.BottomCenter)
                    .padding(start = PhoneDialPadGap, end = PhoneDialPadGap, bottom = bottomInset)
                    .widthIn(max = PhoneDialCardWidth).fillMaxWidth().onSizeChanged { padHeight = it.height }.dialProbe("floating-dial"),
            )
        }
    } else {
        Column(modifier.fillMaxWidth()) {
            DialPadPanel(input, onNumber = onQuery, onCall = onCall, modifier = Modifier.weight(1f), onMessage = onMessage,
                style = style, onOpenContact = onOpenContact, knownContact = knownContact, showControls = showControls,
                showNumber = !numberInSearchField) {
                DialSearchResults(rows, recent, empty, onQuery, onMessage, onCall, Modifier.weight(1f))
            }
        }
    }
}

@Composable
private fun DialSearchResults(
    rows: List<DialNumber>,
    recent: Boolean,
    empty: Boolean,
    onQuery: (String) -> Unit,
    onMessage: ((String) -> Unit)?,
    onCall: (String, Boolean) -> Unit,
    modifier: Modifier,
    contentPadding: PaddingValues = PaddingValues(),
) {
    LazyColumn(modifier.fillMaxWidth().dialProbe("matches"), contentPadding = contentPadding) {
        if (recent && rows.isNotEmpty()) item {
            Text("Recent numbers", style = MaterialTheme.typography.labelMedium,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp))
        }
        if (!recent && empty) item {
            Text("No matching contacts", style = MaterialTheme.typography.bodyMedium,
                modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
        }
        items(rows, key = { "${it.personId}:${it.number}" }) { row ->
            val number = dialInput(row.number)
            Row(Modifier.fillMaxWidth().dialProbe("dial-result").clickable { onQuery(number) }
                .padding(horizontal = 16.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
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
