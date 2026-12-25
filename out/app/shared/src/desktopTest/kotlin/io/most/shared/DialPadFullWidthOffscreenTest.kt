package io.most.shared

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.InternalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.graphics.asComposeCanvas
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.platform.PlatformContext
import androidx.compose.ui.scene.CanvasLayersComposeScene
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.semantics.SemanticsNode
import androidx.compose.ui.semantics.SemanticsOwner
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.semantics.getOrNull
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntSize
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.jetbrains.skia.Surface
import kotlin.math.abs
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertTrue

/**
 * The dial pad spans the screen's width (views.md "Hub search", phone.md "Placing a call"): twelve
 * equal keys in three columns from one side padding to the other, each at least 64 dp tall, with the
 * number and ⌫ above them and Call and Message below.
 */
@OptIn(ExperimentalComposeUiApi::class, InternalComposeUiApi::class, ExperimentalCoroutinesApi::class)
class DialPadFullWidthOffscreenTest {
    private fun layout(
        width: Int, height: Int, onProbe: (String, Rect) -> Unit = { _, _ -> },
        content: @androidx.compose.runtime.Composable () -> Unit,
    ): Map<String, Rect> {
        val seen = mutableMapOf<String, Rect>()
        val scene = ImageComposeScene(width, height, Density(1f)) {
            CompositionLocalProvider(LocalDialPadProbe provides { tag, r -> seen[tag] = r; onProbe(tag, r) }) { MostTheme { content() } }
        }
        try {
            scene.render(0).close()
            scene.render(1_000_000_000L).close()
        } finally {
            scene.close()
        }
        return seen
    }

    private fun check(width: Int, height: Int, seen: Map<String, Rect>, message: Boolean) {
        val keys = DialKeys.map { (digit, _) -> assertNotNull(seen["key:$digit"], "key $digit at $width dp") }
        assertEquals(12, keys.size)
        val pad = DialPadSidePadding.toFloat()
        val tolerance = 1f
        val keyWidth = keys.first().width
        for ((i, rect) in keys.withIndex()) {
            assertTrue(abs(rect.width - keyWidth) <= tolerance, "key $i width ${rect.width} != $keyWidth at $width dp")
            assertTrue(rect.height >= DialKeyMinHeight - tolerance, "key $i is ${rect.height} dp tall at $width dp")
            assertTrue(rect.left >= -tolerance && rect.right <= width + tolerance, "key $i off screen at $width dp")
        }
        for (row in keys.chunked(3)) {
            assertEquals(3, row.size)
            // Three columns, in order, sharing one row.
            assertTrue(row[0].right <= row[1].left && row[1].right <= row[2].left, "keys overlap at $width dp")
            assertTrue(row.all { abs(it.top - row[0].top) <= tolerance }, "row not aligned at $width dp")
            val mid = row[1].center.x
            assertTrue(abs(mid - width / 2f) <= tolerance, "middle key is not centred at $width dp")
            assertTrue(abs((mid - row[0].center.x) - (row[2].center.x - mid)) <= tolerance)
            assertTrue(row.all { abs(it.width - it.height) <= tolerance }, "keys are circular")
        }
        val gaps = keys.chunked(3).map { it[0].top }.zipWithNext { a, b -> b - a }
        assertTrue(gaps.all { abs(it - gaps[0]) <= tolerance }, "rows unevenly spaced at $width dp: $gaps")
        val bottomKey = keys.maxOf { it.bottom }
        val number = assertNotNull(seen["number"], "number line at $width dp")
        assertTrue(number.bottom <= keys.minOf { it.top } + tolerance, "number not above the keys at $width dp")
        // The bottom row (phone.md "Placing a call"): the contact button's slot, Call in the centre, ⌫ on the right.
        val call = assertNotNull(seen["call"], "Call at $width dp")
        val backspace = assertNotNull(seen["backspace"], "⌫ at $width dp")
        assertTrue(call.top >= bottomKey, "Call at ${call.top} is not below the keys (${bottomKey}) at $width dp")
        assertTrue(call.bottom <= height + tolerance, "Call off screen at $width dp")
        assertTrue(call.height > keyWidth && abs(call.height - call.width) <= tolerance,
            "Call should be a slightly larger circle at $width dp")
        assertTrue(abs((call.left + call.right) / 2 - width / 2f) <= tolerance, "Call is not centred at $width dp")
        assertTrue(backspace.top >= bottomKey && backspace.left >= call.right, "⌫ not right of Call at $width dp")
        assertTrue(abs(backspace.right - (width - pad)) <= tolerance, "⌫ does not end at the side padding at $width dp")
        if (message) {
            val msg = assertNotNull(seen["message"], "Message at $width dp")
            assertTrue(msg.bottom <= keys.minOf { it.top } + tolerance, "Message not on the number row at $width dp")
        }
    }

    @Test
    fun dialSearchSpansTheWidthAt360And412() {
        for (width in listOf(280, 360, 412)) {
            val seen = layout(width, 720) {
                DialSearch("6135550101", onQuery = {}, onMessage = {}, modifier = Modifier.fillMaxSize())
            }
            check(width, 720, seen, message = true)
            val matches = assertNotNull(seen["matches"], "matches at $width dp")
            assertTrue(matches.bottom <= seen.getValue("key:1").top, "matches not above the keys at $width dp")
        }
    }

    @Test
    fun phonePageOpensOnNumericKeysAndKeepsCallHistoryWithinReach() {
        val previousStyle = DialPadStyleHook.style.value
        DialPadStyleHook.style.value = DialPadStyle.Keypad
        try {
            for ((width, height) in listOf(320 to 720, 390 to 720, 414 to 720, 414 to 640, 820 to 640, 320 to 400)) {
                val bounds = mutableMapOf<String, Rect>()
                var history = false
                val picked = mutableListOf<String>()
                val calls = mutableListOf<String>()
                val scene = ImageComposeScene(width, height, Density(1f)) {
                    CompositionLocalProvider(LocalDialPadProbe provides { tag, rect -> bounds[tag] = rect }) {
                        MostTheme {
                            var query by remember { mutableStateOf("") }
                            PhonePageDialPad(query, onQuery = { query = it }, onKeypadQuery = { query = it; picked += it },
                                onHistory = { history = true }, onCall = { number, _ -> calls += number }, onMessage = {},
                                onOpenContact = null, knownContact = false,
                                data = DialSearchData(recents = listOf(DialNumber("Alice", "+16135550101"))))
                        }
                    }
                }
                try {
                    scene.render(0).close()
                    scene.render(16_000_000).close()
                    assertTrue(DialKeys.all { (key, _) -> "key:$key" in bounds })
                    assertTrue("rotary" !in bounds)
                    assertTrue(picked.isEmpty() && calls.isEmpty() && !history)
                    val area = assertNotNull(bounds["phone-dial-area"])
                    val pad = assertNotNull(bounds["floating-dial"])
                    assertTrue(abs(pad.width - PhoneDialCardWidth.value) <= 1f)
                    assertTrue(abs(pad.center.x - area.center.x) <= 1f)
                    val leftGutter = pad.left - area.left
                    val rightGutter = area.right - pad.right
                    val bottomGutter = area.bottom - pad.bottom
                    assertEquals(leftGutter, rightGutter, 1f)
                    if (width <= 414) {
                        assertEquals(leftGutter, bottomGutter, 1f, "The card has even outer spacing at $width×$height")
                    } else {
                        assertTrue(bottomGutter in 7f..(DialCallDiameter + 1f))
                    }
                    val entry = assertNotNull(bounds["phone-query"])
                    assertTrue(entry.bottom <= area.top + 1f)
                    assertTrue("number" !in bounds)
                    assertTrue("message" !in bounds, "The floating keypad has no Text row")
                    val call = bounds.getValue("call")
                    val backspace = bounds.getValue("backspace")
                    val actionInset = pad.right - backspace.right
                    assertTrue(actionInset >= 12f && backspace.left >= call.right)
                    assertTrue(abs(call.center.x - pad.center.x) <= 1f)
                    assertEquals(actionInset, pad.bottom - call.bottom, 1f, "The card has even inner spacing")
                    if (height >= 640) assertTrue(call.bottom <= height && backspace.bottom <= height)
                    val recent = assertNotNull(bounds["dial-result"])
                    assertTrue(recent.height > 0 && recent.bottom < height)
                    assertTrue(recent.top < pad.top, "The first recent number starts above the floating keypad")
                    val key = assertNotNull(bounds["key:1"])
                    assertTrue(key.height >= DialKeyMinHeight - 1f)
                    assertEquals(actionInset, key.top - pad.top, 1f, "The keys start at the card inset")
                    val horizontalGap = bounds.getValue("key:2").left - key.right
                    val verticalGap = bounds.getValue("key:4").top - key.bottom
                    assertTrue(horizontalGap >= 11f, "Keys need breathing room at $width dp")
                    assertEquals(horizontalGap, verticalGap, 1f)
                    assertTrue(key.bottom < height)
                    scene.sendPointerEvent(PointerEventType.Press, key.center, timeMillis = 24,
                        type = PointerType.Mouse, buttons = PointerButtons(isPrimaryPressed = true))
                    scene.sendPointerEvent(PointerEventType.Release, key.center, timeMillis = 32, type = PointerType.Mouse)
                    scene.render(48_000_000).close()
                    assertEquals(listOf("1"), picked)
                    val control = assertNotNull(bounds["call-history"])
                    scene.sendPointerEvent(PointerEventType.Press, control.center, timeMillis = 56,
                        type = PointerType.Mouse, buttons = PointerButtons(isPrimaryPressed = true))
                    scene.sendPointerEvent(PointerEventType.Release, control.center, timeMillis = 64, type = PointerType.Mouse)
                    scene.render(80_000_000).close()
                    assertTrue(history)
                    if (height < 540) {
                        repeat(3) { index ->
                            scene.sendPointerEvent(PointerEventType.Scroll, Offset(width - 12f, height - 12f),
                                scrollDelta = Offset(0f, 24f), timeMillis = 96L + index * 16,
                                type = PointerType.Mouse)
                            scene.render(112_000_000L + index * 16_000_000L).close()
                        }
                        repeat(12) { index -> scene.render(160_000_000L + index * 16_000_000L).close() }
                        assertTrue(bounds.getValue("call").bottom <= height, "The short view scrolls to Call")
                        assertTrue(bounds.getValue("backspace").bottom <= height, "The short view scrolls to Delete")
                    }
                    assertTrue(calls.isEmpty())
                } finally {
                    scene.close()
                }
            }
        } finally {
            DialPadStyleHook.style.value = previousStyle
        }
    }

    @Test
    fun phoneStylesKeepCenteredGuttersAndUseTheirOwnFloatingSurface() {
        val previousStyle = DialPadStyleHook.style.value
        val previousHint = DialPadStyleHook.liftHintSeen.value
        try {
            DialPadStyleHook.liftHintSeen.value = false
            val data = DialSearchData(recents = (1..18).map { index ->
                DialNumber("Fixture $index", "+1613555" + index.toString().padStart(4, '0'))
            })
            for (width in listOf(280, 360, 820)) {
                val cards = DialPadStyle.entries.map { style ->
                    DialPadStyleHook.style.value = style
                    val rows = mutableListOf<Rect>()
                    val seen = layout(width, 720, onProbe = { tag, rect -> if (tag == "dial-result") rows += rect }) {
                        PhonePageDialPad("", onQuery = {}, onKeypadQuery = {}, onHistory = {},
                            onCall = { _, _ -> error("Rendering must not call") }, onMessage = {}, onOpenContact = null,
                            knownContact = false, data = data)
                    }
                    val card = assertNotNull(seen["floating-dial"])
                    assertEquals(minOf(PhoneDialCardWidth.value, width - 16f), card.width, 1f)
                    assertEquals(card.left, width - card.right, 1f)
                    assertTrue(card.left >= if (width >= 320) 24f else 8f, "Both gutters are visible at $width dp")
                    assertTrue(rows.any { it.left < card.left && it.right > card.right && it.top < card.bottom && it.bottom > card.top },
                        "History extends into both gutters beside $style at $width dp")
                    assertTrue("message" !in seen)
                    if (style == DialPadStyle.Rotary) {
                        assertTrue("floating-keypad-surface" !in seen)
                        val body = assertNotNull(seen["floating-rotary-body"])
                        val dial = assertNotNull(seen["dial"])
                        val switch = assertNotNull(seen["regular-style"])
                        val backspace = assertNotNull(seen["backspace"])
                        assertEquals(card.width, body.width, 1f)
                        assertEquals(card.bottom, body.bottom, 1f)
                        assertEquals(dial.width, dial.height, 1f)
                        assertTrue(body.top <= dial.top && dial.bottom <= switch.top)
                        assertEquals(body.right - backspace.right, body.bottom - backspace.bottom, 1f)
                        assertTrue(RotaryDigits.all { "hole:$it" in seen })
                    } else {
                        assertNotNull(seen["floating-keypad-surface"])
                        assertTrue("floating-rotary-body" !in seen)
                        assertTrue(DialKeys.all { (key, _) -> "key:$key" in seen })
                    }
                    card
                }
                assertEquals(cards[0].bottom, cards[1].bottom, 1f)
            }
        } finally {
            DialPadStyleHook.style.value = previousStyle
            DialPadStyleHook.liftHintSeen.value = previousHint
        }
    }

    @Test
    fun floatingRotaryBodyKeepsAccessibleCallAndKeypadSwitch() {
        val bounds = layout(320, 720) {
            DialPadPanel("6135550101", onNumber = {}, onCall = { _, _ -> error("Rendering must not call") },
                modifier = Modifier.width(PhoneDialCardWidth), style = DialPadStyle.Rotary,
                touchExploration = true, compact = true, showNumber = false)
        }
        val body = assertNotNull(bounds["floating-rotary-body"])
        val switch = assertNotNull(bounds["regular-style"])
        val call = assertNotNull(bounds["call"])
        assertTrue(switch.bottom <= call.top && call.bottom <= body.bottom)
        assertEquals(body.center.x, call.center.x, 1f)
        assertTrue("floating-keypad-surface" !in bounds && "number" !in bounds)
    }

    @Test
    fun phonePageUsesOneEditableDialEntryAndCallsTheNormalizedNumber() = runTest {
        val previousStyle = DialPadStyleHook.style.value
        DialPadStyleHook.style.value = DialPadStyle.Keypad
        try {
            val initial = "(613) 555-0101"
            val edited = "(613) 555-0102"
            val calls = mutableListOf<Pair<String, Boolean>>()
            val owners = mutableSetOf<SemanticsOwner>()
            val platform = object : PlatformContext by PlatformContext.Empty {
                override val semanticsOwnerListener = object : PlatformContext.SemanticsOwnerListener {
                    override fun onSemanticsOwnerAppended(semanticsOwner: SemanticsOwner) { owners.add(semanticsOwner) }
                    override fun onSemanticsOwnerRemoved(semanticsOwner: SemanticsOwner) { owners.remove(semanticsOwner) }
                    override fun onSemanticsChange(semanticsOwner: SemanticsOwner) {}
                    override fun onLayoutChange(semanticsOwner: SemanticsOwner, semanticsNodeId: Int) {}
                }
            }
            val scene = CanvasLayersComposeScene(Density(1f), size = IntSize(390, 720),
                coroutineContext = coroutineContext, platformContext = platform)
            Surface.makeRasterN32Premul(390, 720).use { surface ->
                var time = 0L
                fun frame() = repeat(3) {
                    scene.render(surface.canvas.asComposeCanvas(), time)
                    time += 16_000_000L
                    runCurrent()
                }
                fun SemanticsNode.nodes(): Sequence<SemanticsNode> = sequence {
                    yield(this@nodes)
                    children.forEach { yieldAll(it.nodes()) }
                }
                fun nodes() = owners.asSequence().flatMap { it.rootSemanticsNode.nodes() }
                fun dialEntry(value: String): SemanticsNode {
                    val matching = nodes().filter { node ->
                        node.config.getOrNull(SemanticsProperties.EditableText)?.text == value ||
                            node.config.getOrNull(SemanticsProperties.Text).orEmpty().any {
                                it.text == value || it.text == dialInput(value)
                            }
                    }.toList()
                    assertEquals(1, matching.size, "The number should be shown only once")
                    val entry = matching.single()
                    assertEquals(value, entry.config.getOrNull(SemanticsProperties.EditableText)?.text)
                    return entry
                }
                fun click(description: String) {
                    val action = nodes().mapNotNull { node ->
                        if (description in node.config.getOrNull(SemanticsProperties.ContentDescription).orEmpty())
                            node.config.getOrNull(SemanticsActions.OnClick)?.action else null
                    }.firstOrNull()
                    assertTrue(assertNotNull(action, description).invoke())
                    frame()
                }
                try {
                    scene.setContent {
                        MostTheme {
                            var query by remember { mutableStateOf(initial) }
                            PhonePageDialPad(query, onQuery = { query = it }, onKeypadQuery = { query = it },
                                onHistory = {}, onCall = { number, pickSim -> calls.add(number to pickSim) }, onMessage = {},
                                onOpenContact = null, knownContact = false, data = DialSearchData())
                        }
                    }
                    frame()
                    val entry = dialEntry(initial)
                    val setText = assertNotNull(entry.config.getOrNull(SemanticsActions.SetText)?.action)
                    assertTrue(setText(AnnotatedString(edited)))
                    frame()
                    dialEntry(edited)
                    click("Call")
                    assertEquals(listOf("6135550102" to false), calls)
                    click("Delete")
                    dialEntry("613555010")
                } finally {
                    scene.close()
                }
            }
        } finally {
            DialPadStyleHook.style.value = previousStyle
        }
    }

    @Test
    fun hubDialSearchKeepsItsActionsWithTheNumberInTheSearchField() {
        val bounds = layout(390, 720) {
            DialSearch("6135550101", onQuery = {}, onMessage = {}, modifier = Modifier.fillMaxSize(),
                numberInSearchField = true)
        }
        assertTrue("number" !in bounds)
        assertTrue(listOf("message", "key:1", "call", "backspace").all { it in bounds })
    }

    @Test
    fun recentDialRowFillsNumberWithoutCalling() {
        val selected = mutableListOf<String>()
        val calls = mutableListOf<String>()
        var result: Rect? = null
        val scene = ImageComposeScene(360, 720, Density(1f)) {
            CompositionLocalProvider(LocalDialPadProbe provides { tag, rect ->
                if (tag == "dial-result") result = rect
            }) {
                MostTheme {
                    DialSearch("", onQuery = { selected.add(it) }, modifier = Modifier.fillMaxSize(),
                        data = DialSearchData(recents = listOf(DialNumber("Alice", "+16135550101"))),
                        onCall = { number, _ -> calls.add(number) })
                }
            }
        }
        try {
            scene.render(0).close()
            scene.render(16_000_000).close()
            val row = assertNotNull(result)
            assertTrue(row.height > 0)
            assertTrue(selected.isEmpty() && calls.isEmpty())
            val name = Offset(row.left + 24, row.center.y)
            scene.sendPointerEvent(PointerEventType.Press, name, timeMillis = 24,
                type = PointerType.Mouse, buttons = PointerButtons(isPrimaryPressed = true))
            scene.sendPointerEvent(PointerEventType.Release, name, timeMillis = 32,
                type = PointerType.Mouse, buttons = PointerButtons())
            scene.render(32_000_000).close()
            assertEquals(listOf("+16135550101"), selected)
            assertTrue(calls.isEmpty())
        } finally {
            scene.close()
        }
    }

    @Test
    fun dialScreenSpansTheWidthAt360And412() {
        for (width in listOf(280, 360, 412)) {
            val seen = layout(width, 640) { DialPadPanel("", onNumber = {}, onCall = { _, _ -> }) }
            check(width, 640, seen, message = false)
        }
    }
    @Test
    fun typedNumberOpensContactFromBothPadsAndStyles() {
        val priorStyle = DialPadStyleHook.style.value
        val number = "6135550101"
        try {
            for (style in DialPadStyle.entries) for (hub in listOf(false, true)) {
                DialPadStyleHook.style.value = style
                val opened = mutableListOf<String>()
                var contact: Rect? = null
                val scene = ImageComposeScene(360, 640, Density(1f)) {
                    CompositionLocalProvider(LocalDialPadProbe provides { tag, rect ->
                        if (tag == "contact") contact = rect
                    }) {
                        MostTheme {
                            if (hub) DialSearch(number, onQuery = {}, onMessage = {},
                                modifier = Modifier.fillMaxSize(), onOpenContact = { opened += it })
                            else DialPadPanel(number, onNumber = {}, onCall = { _, _ -> }, onOpenContact = { opened += it })
                        }
                    }
                }
                try {
                    scene.render(0).close()
                    scene.render(16_000_000).close()
                    val button = assertNotNull(contact, "$style, hub=$hub")
                    assertTrue(button.left >= 0 && button.top >= 0 && button.right <= 360 && button.bottom <= 640)
                    assertTrue(opened.isEmpty())
                    scene.sendPointerEvent(PointerEventType.Press, button.center, timeMillis = 24,
                        type = PointerType.Mouse, buttons = PointerButtons(isPrimaryPressed = true))
                    scene.sendPointerEvent(PointerEventType.Release, button.center, timeMillis = 32,
                        type = PointerType.Mouse, buttons = PointerButtons())
                    scene.render(48_000_000).close()
                    assertEquals(listOf(number), opened, "$style, hub=$hub")
                } finally {
                    scene.close()
                }
            }
        } finally {
            DialPadStyleHook.style.value = priorStyle
        }
    }

}
