package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull

class EndedCallTest {
    private val caller = CallUi("first", "Fixture", "+15145550100", CallPhase.Ringing)

    @Test
    fun immediateHangupKeepsCallerWithoutExtendingDeadline() {
        val ended = InCallUi().retainEndedCall(InCallUi(primary = caller), 400)
        assertEquals(caller, assertNotNull(ended.ended).caller)
        assertEquals(3_000L, assertNotNull(ended.ended).remainingMs(400))
        assertEquals(1L, assertNotNull(ended.ended).remainingMs(3_399))
        assertEquals(ended, InCallUi().retainEndedCall(ended, 1_100))
        assertNull(InCallUi().retainEndedCall(ended, 3_400).ended)
    }

    @Test
    fun noCallAndSuccessorCallDoNotShowTheEndedScreen() {
        assertNull(InCallUi().retainEndedCall(InCallUi(), 500).ended)
        val ended = InCallUi().retainEndedCall(InCallUi(primary = caller), 500)
        val next = caller.copy(id = "second")
        assertEquals(InCallUi(primary = next), InCallUi(primary = next).retainEndedCall(ended, 501))
    }
}
