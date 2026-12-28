package io.most.shared

import kotlinx.coroutines.test.runTest
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class ContactCallOffscreenTest {
    @Test fun choosingAPhoneNumberRequestsOneDirectCallToThatNumber() = runTest {
        val calls = mutableListOf<Pair<String, Boolean>>()
        val previous = PhoneAppHook.placeCall
        PhoneAppHook.placeCall = { number, pickSim -> calls += number to pickSim }
        try {
            frameScene(content = {
                CallButton("Alice Example", listOf(
                    CallOption("phone", "Phone", "+1 613 555 0100", dial = "+1 613 555 0100"),
                    CallOption("phone", "Phone", "+1 613 555 0101", dial = "+1 613 555 0101"),
                ))
            }) {
                click("Call")
                frame()
                assertTrue(calls.isEmpty())
                click("+1 613 555 0101")
                frame()
                assertEquals(listOf("+16135550101" to false), calls)
            }
        } finally {
            PhoneAppHook.placeCall = previous
        }
    }
}
