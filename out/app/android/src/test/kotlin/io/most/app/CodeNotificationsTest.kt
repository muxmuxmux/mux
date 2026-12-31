package io.most.app

import io.most.shared.OneTimeCode
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class CodeNotificationsTest {
    private val code = OneTimeCode(
        conversationId = 91, itemId = 72, code = "000000", display = "000 000", issuer = "Example",
        network = "gmessages", title = "Sender", expiresAt = 61_000, confidence = "high", autoCopy = true,
    )

    @Test fun requiresExactFreshSource() {
        assertTrue(matchesNotificationCode(code, 72, 91, "gmessages", 60_999))
        assertFalse(matchesNotificationCode(code, 73, 91, "gmessages", 60_999))
        assertFalse(matchesNotificationCode(code, 72, 92, "gmessages", 60_999))
        assertFalse(matchesNotificationCode(code, 72, 91, "signal", 60_999))
        assertFalse(matchesNotificationCode(code, 72, 91, "gmessages", 61_000))
    }

    @Test fun preferenceAloneDoesNotSayCopied() {
        assertEquals("000 000 · Example · SMS · Expires in 1 min", NotificationCode(code, copied = false).text(1_000))
        assertEquals("000 000 · Example · SMS · Copied", NotificationCode(code, copied = true).text(1_000))
    }
}
