package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

class PinPreferencesTest {
    @Test
    fun defaultsAndSavedShortcutChoicesRoundTrip() {
        val defaults = PinPreferences.decode(null)
        assertEquals(PinLayout.AvatarStrip, defaults.layout)
        assertEquals(PinAvatarSize.Standard, defaults.avatarSize)
        assertEquals(listOf(PinShortcutCategory.Nearby, PinShortcutCategory.Online, PinShortcutCategory.Stories,
            PinShortcutCategory.Activity), defaults.categories)
        assertTrue(defaults.hiddenCategories.isEmpty())
        assertEquals(defaults, PinPreferences.decode("malformed"))
        val reordered = defaults.copy(
            layout = PinLayout.PinnedRows, avatarSize = PinAvatarSize.Compact,
            hiddenCategories = setOf(PinShortcutCategory.Activity),
        ).moved(PinShortcutCategory.Online, -1)
        assertEquals(PinShortcutCategory.Online, reordered.categories.first())
        assertEquals(reordered, PinPreferences.decode(reordered.encode()))
        assertEquals(reordered.categories,
            PinPreferences.decode("""{"categories":["online","online","nearby"]}""").categories)
    }

    @Test
    fun pinnedRowsPreserveSavedOrderAndAppearOnce() {
        val later = Thread("person:1", pinned = true, lastActivityTs = 400)
        val quiet = Thread("person:2", pinned = true, lastActivityTs = 10)
        val chat = Thread("person:3", lastActivityTs = 300)
        val saved = listOf(quiet, later)
        val activityOrder = listOf(later, chat, quiet)
        assertEquals(saved to listOf(chat), inboxPinRows(saved + chat, emptyList(), pinsInActivityOrder = false))
        assertEquals(saved to listOf(chat), inboxPinRows(activityOrder, saved, pinsInActivityOrder = false))
        assertEquals(saved to activityOrder, inboxPinRows(activityOrder, saved, pinsInActivityOrder = true))
    }
}
