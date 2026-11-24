package io.most.shared

import kotlinx.serialization.decodeFromString
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** A hub row's call preview (views.md "Hub list"): the call mark and the text. */
class CallPreviewTest {
    @Test
    fun outgoingCallWithItsLength() {
        val line = callPreviewLine(CallPreview(state = "ended", direction = "outgoing", durationSec = 245))
        assertEquals(CallPreviewLine("↗︎", video = false, missed = false, text = "Outgoing call · 4 min"), line)
    }

    @Test
    fun incomingCallWithoutALengthHasNone() {
        assertEquals(CallPreviewLine("↙︎", false, false, "Incoming call"), callPreviewLine(CallPreview(direction = "incoming")))
        assertEquals("Incoming call", callPreviewLine(CallPreview(state = "ringing")).text)
    }

    @Test
    fun missedDeclinedAndBlockedAreMissed() {
        val missed = callPreviewLine(CallPreview(state = "missed", direction = "incoming"))
        assertEquals(CallPreviewLine("↙︎", false, true, "Missed call"), missed)
        assertTrue(callPreviewLine(CallPreview(state = "rejected")).missed)
        assertEquals("Declined call", callPreviewLine(CallPreview(state = "rejected")).text)
        assertEquals("Blocked call", callPreviewLine(CallPreview(state = "blocked")).text)
        // A missed call is ↙ even when the record says outgoing.
        assertEquals("↙︎", callPreviewLine(CallPreview(state = "missed", direction = "outgoing")).arrow)
        assertFalse(callPreviewLine(CallPreview(state = "voicemail")).missed)
        assertEquals("Voicemail", callPreviewLine(CallPreview(state = "voicemail")).text)
    }

    @Test
    fun videoCallsSayVideoAndUseTheVideoGlyph() {
        val line = callPreviewLine(CallPreview(state = "missed", video = true))
        assertTrue(line.video)
        assertEquals("Missed video call", line.text)
        assertEquals("Outgoing video call · 1 h 5 min",
            callPreviewLine(CallPreview(direction = "outgoing", video = true, durationSec = 3900)).text)
    }

    @Test
    fun durations() {
        assertEquals("45 s", callDuration(45))
        assertEquals("1 min", callDuration(60))
        assertEquals("4 min", callDuration(252))
        assertEquals("1 h", callDuration(3600))
        assertEquals("1 h 5 min", callDuration(3900))
    }

    @Test
    fun theTimelineAndTheHubShareTheArrow() {
        assertEquals("↗︎", callArrow("ended", "outgoing"))
        assertEquals("↙︎", callArrow("ended", "incoming"))
        assertEquals("↙︎", callArrow("rejected", "outgoing"))
    }

    @Test
    fun threadsReadTheCoresCallPreview() {
        val t = MostJson.decodeFromString<Thread>(
            """{"id":"p:1","preview":"Missed video call","preview_call":{"state":"missed","direction":"incoming","video":true}}""")
        assertEquals(CallPreview(state = "missed", direction = "incoming", video = true), t.previewCall)
        val outgoing = MostJson.decodeFromString<Thread>("""{"id":"p:2","preview_call":{"direction":"outgoing","duration_sec":245}}""")
        assertEquals(245, outgoing.previewCall?.durationSec)
        assertNull(MostJson.decodeFromString<Thread>("""{"id":"p:3","preview":"hi"}""").previewCall)
    }
}
