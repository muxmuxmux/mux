package io.most.shared

import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.ImageComposeScene
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.input.pointer.PointerButtons
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.unit.Density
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
@OptIn(ExperimentalComposeUiApi::class)
class DialPadFullWidthOffscreenTest {
    private fun layout(width: Int, height: Int, content: @androidx.compose.runtime.Composable () -> Unit): Map<String, Rect> {
        val seen = mutableMapOf<String, Rect>()
        val scene = ImageComposeScene(width, height, Density(1f)) {
            CompositionLocalProvider(LocalDialPadProbe provides { tag, r -> seen[tag] = r }) { MostTheme { content() } }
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
