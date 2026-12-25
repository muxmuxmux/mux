package io.most.shared

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals

/** Keys pressed faster than the dial pad redraws (phone.md). */
class DialPadQuickKeysOffscreenTest {
    @Test
    fun keysPressedBeforeARedrawAreAllEnteredAndCalled() = runTest {
        var number by mutableStateOf("")
        val calls = mutableListOf<String>()
        frameScene(content = {
            DialPadPanel(number, onNumber = { number = it }, onCall = { value, _ -> calls += value },
                style = DialPadStyle.Keypad, touchExploration = false)
        }) {
            click("5 JKL")
            click("6 MNO")
            click("5 JKL")
            assertEquals("565", number)
            frame()
            click("6 MNO")
            click("Call")
            assertEquals("5656", number)
            assertEquals(listOf("5656"), calls)
            frame()
            // A number set elsewhere replaces what the keys entered.
            number = "+1613555010"
            frame()
            click("1")
            assertEquals("+16135550101", number)
        }
    }
}
