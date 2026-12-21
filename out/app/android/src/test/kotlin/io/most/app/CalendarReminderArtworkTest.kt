package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CalendarReminderArtworkTest {
    private val key = CalendarReminderAvatarKey(1, "work", "occurrence", 4)

    @Test fun coldAndChangedRemindersHaveNoPreparedPicture() {
        val cache = CalendarReminderArtwork<String>()
        assertNull(cache[key])
        cache.replace(cache.snapshot(), mapOf(key to "prepared picture"))
        assertEquals("prepared picture", cache[key])
        assertNull(cache[key.copy(itemId = 2)])
        assertNull(cache[key.copy(profileId = "global")])
        assertNull(cache[key.copy(revision = "updated")])
        assertNull(cache[key.copy(generation = 5)])
    }

    @Test fun resultFromBeforeInvalidationCannotReplaceTheCache() {
        val cache = CalendarReminderArtwork<String>()
        cache.replace(cache.snapshot(), mapOf(key to "prepared picture"))
        val inFlight = cache.snapshot()
        cache.invalidate()
        cache.replace(inFlight, mapOf(key to "stale picture"))
        assertNull(cache[key])
    }
}
