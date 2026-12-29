package io.most.shared

import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** Which of a sign-in page's requests a cookie field reads (login-and-health.md). */
class UrlPatternsTest {
    @Test
    fun matchesTheSameWayEachTime() {
        val patterns = UrlPatterns()
        repeat(2) {
            assertTrue(patterns.matches("^https://api\\.example\\.com/", "https://api.example.com/v1/me"))
            assertFalse(patterns.matches("^https://api\\.example\\.com/", "https://example.com/https://api.example.com/"))
            assertTrue(patterns.matches("", "https://example.com/"))
            assertFalse(patterns.matches("(unclosed", "https://example.com/(unclosed"))
        }
    }
}
