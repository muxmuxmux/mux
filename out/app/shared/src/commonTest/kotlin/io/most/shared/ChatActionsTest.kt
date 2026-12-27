package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals

class ChatActionsTest {
    private fun status(send: String, fromMe: Boolean = true, error: String = "") =
        messageInfoStatus(Item(1, fromMe = fromMe, sendStatus = send, sendError = error))

    @Test
    fun messageInfoNeverCallsAnUnconfirmedSendSent() {
        assertEquals("Unconfirmed", status("uncertain"))
        assertEquals("Sending", status("pending"))
        assertEquals("Sending", status("sending"))
        assertEquals("Retrying", status("retrying"))
        assertEquals("Not sent: Alice is offline", status("failed", error = "Alice is offline"))
        assertEquals("Not sent: unknown error", status("failed"))
        assertEquals("Sent", status("sent"))
        assertEquals("Sent", status(""))
        assertEquals("Received", status("", fromMe = false))
        assertEquals("Delivered", status("delivered"))
        assertEquals("Read", status("read"))
    }
}
