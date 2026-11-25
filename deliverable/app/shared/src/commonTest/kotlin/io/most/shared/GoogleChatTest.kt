package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNotEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** Google Chat in the app (chat-networks.md "Google Chat"): label, real mark, colour, rail, warning. */
class GoogleChatTest {
    @Test
    fun branding() {
        assertEquals("Google Chat", networkLabel("googlechat"))
        assertEquals(BrandMarks.GoogleChat, networkGlyph("googlechat"))
        assertNotEquals(Glyphs.Generic, networkGlyph("googlechat"))
        assertNotEquals(networkColor("unknown"), networkColor("googlechat"))
        assertEquals("googlechat", simpleIconsSlug("googlechat"))
        assertEquals(androidx.compose.ui.graphics.Color(0xFF34A853), networkColours("googlechat")?.background)
    }

    @Test
    fun railChatsGroup() {
        assertEquals(RailGroup.Chats, railGroupOf(RailChannel("net:googlechat", "Google Chat", "googlechat")))
    }

    @Test
    fun identityRowsAfterLine() {
        val rows = identityRows(listOf(
            IdentityInfo(id = 1, network = "googlechat", nativeId = "100"),
            IdentityInfo(id = 2, network = "line", nativeId = "u1"),
        ))
        assertEquals(listOf("line", "googlechat"), rows.map { it.network })
    }

    @Test
    fun webViewStepCarriesTheAccountWarning() {
        val warning = loginStepWarning("googlechat", "cookies")
        assertEquals(GoogleChatAccountWarning, warning)
        assertTrue(warning!!.contains("whole Google account") && warning.contains("secondary Google account"))
        // The paste step shows the core's instructions, which carry the warning themselves.
        assertNull(loginStepWarning("googlechat", "user_input"))
        assertNull(loginStepWarning("linkedin", "cookies"))
    }
}
