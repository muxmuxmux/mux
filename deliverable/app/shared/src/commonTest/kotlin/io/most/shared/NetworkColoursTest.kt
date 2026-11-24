package io.most.shared

import androidx.compose.ui.graphics.Color
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotEquals
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue

/** The colour network icons and the hub's avatar badge (views.md "Network branding", "Hub list"). */
class NetworkColoursTest {
    @Test
    fun brandsTakeSimpleIconsColours() {
        val expected = mapOf(
            "whatsapp" to 0xFF25D366, "telegram" to 0xFF26A5E4, "messenger" to 0xFF0866FF, "instagram" to 0xFFFF0069,
            "gmessages" to 0xFF1A73E8, "signal" to 0xFF3B45FD, "discord" to 0xFF5865F2, "reddit" to 0xFFFF4500,
            "x" to 0xFF000000, "github" to 0xFF181717, "gmail" to 0xFFEA4335,
        )
        for ((network, argb) in expected) {
            assertEquals(Color(argb), networkColours(network)?.background, network)
            assertEquals(Color.White, networkColours(network)?.mark, network)
        }
        assertTrue(networkColours("instagram")!!.gradient.size > 1)
        assertTrue(networkColours("telegram")!!.encircled)
        assertFalse(networkColours("whatsapp")!!.encircled)
    }

    @Test
    fun ownGlyphsAndNonBrandsHaveColours() {
        assertEquals(Color(0xFF0A66C2), networkColours("linkedin")?.background)
        assertEquals(Color(0xFF4A154B), networkColours("slack")?.background)
        assertEquals(Color(0xFFEA4335), networkColours("imap")?.background)
        assertEquals(Color(0xFF34A853), networkColours("androidcalllog")?.background)
        assertEquals(Color(0xFF4285F4), networkColours("gcal")?.background)
        for (n in listOf("bitchat", "email", "androidcontacts", "maccalendar", "marketplace")) assertNotNull(networkColours(n), n)
        // The generic glyph has no brand and stays neutral.
        assertNull(networkColours("somethingelse"))
        assertNull(networkColours(""))
    }

    @Test
    fun nearBlackBrandsLiftOnlyOnDark() {
        val x = networkColours("x")!!.background
        assertEquals(x, brandBackgroundOn(x, darkTheme = false))
        assertNotEquals(x, brandBackgroundOn(x, darkTheme = true))
        val wa = networkColours("whatsapp")!!.background
        assertEquals(wa, brandBackgroundOn(wa, darkTheme = true))
    }

    @Test
    fun oneChannelShowsItsNetwork() {
        val b = avatarBadgeOf(Thread(id = "p:1", networks = listOf("whatsapp"), conversationIds = listOf(7)))
        assertEquals(AvatarBadge("whatsapp", 1), b)
        assertFalse(b.many)
    }

    @Test
    fun severalNetworksShowTheManyBadge() {
        val b = avatarBadgeOf(Thread(id = "p:1", networks = listOf("whatsapp", "telegram", "gmail"),
            conversationIds = listOf(1, 2, 3), previewNetwork = "telegram"))
        assertTrue(b.many)
        assertEquals(3, b.channels)
        assertEquals("3 channels", channelsLabel(b.channels))
    }

    @Test
    fun twoChatsOnOneNetworkAreSeveralChannels() {
        val b = avatarBadgeOf(Thread(id = "p:1", networks = listOf("whatsapp", "whatsapp"), conversationIds = listOf(1, 2)))
        assertTrue(b.many)
        assertEquals(2, b.channels)
    }

    @Test
    fun latestItemsNetworkWinsAndEmptyHasNoBadge() {
        assertEquals("gmail", avatarBadgeOf(Thread(id = "s:1", networks = listOf("gmail"), previewNetwork = "gmail")).network)
        val empty = avatarBadgeOf(Thread(id = "s:2"))
        assertEquals(AvatarBadge("", 1), empty)
    }

    @Test
    fun theSwitchReadsItsPref() {
        assertTrue(NetworkLogos.DEFAULT)
        assertEquals(NetworkLogos.DEFAULT, NetworkLogos.colourFromPref(null))
        assertTrue(NetworkLogos.colourFromPref("colour"))
        assertFalse(NetworkLogos.colourFromPref("mono"))
    }

    @Test
    fun connectChipsTakeACallOrContactColour() {
        assertEquals("androidcalllog", chipColourNetwork("phone"))
        assertEquals("androidcontacts", chipColourNetwork("contact"))
        assertEquals("telegram", chipColourNetwork("telegram"))
    }
}
