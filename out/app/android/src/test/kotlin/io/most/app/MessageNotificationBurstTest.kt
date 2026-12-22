package io.most.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class MessageNotificationBurstTest {
    @Test
    fun tenPhotosSoundOnceEvenWhenTheStackLastsMoreThanFiveSeconds() {
        val bursts = MessageNotificationBurst()
        val shouldSound = (0L..9L).map { photo ->
            val arrival = 1_000 + photo * 900
            val audible = !bursts.continues(10, "work", arrival)
            bursts.posted(10, "work", arrival)
            audible
        }

        assertEquals(listOf(true) + List(9) { false }, shouldSound)
        assertTrue(bursts.continues(10, "work", 14_099))
        assertFalse(bursts.continues(10, "work", 14_100))
    }

    @Test
    fun conversationsAndDeliveryProfilesAlertIndependently() {
        val bursts = MessageNotificationBurst()
        bursts.posted(10, "work", 1_000)
        bursts.posted(11, "work", 1_100)

        assertTrue(bursts.continues(10, "work", 1_200))
        assertTrue(bursts.continues(11, "work", 1_200))
        assertFalse(bursts.continues(12, "work", 1_200))
        assertFalse(bursts.continues(10, "personal", 1_200))

        bursts.posted(10, "personal", 1_200)
        assertTrue(bursts.continues(10, "personal", 1_300))
        assertFalse(bursts.continues(10, "work", 1_300))
    }

    @Test
    fun skippedPostDoesNotStartABurstAndReadingOnlyClearsThatChat() {
        val bursts = MessageNotificationBurst()
        assertFalse(bursts.continues(10, "", 1_000))
        assertFalse(bursts.continues(10, "", 1_200))

        bursts.posted(10, "", 1_200)
        bursts.posted(11, "", 1_200)
        bursts.clear(10)

        assertFalse(bursts.continues(10, "", 1_300))
        assertTrue(bursts.continues(11, "", 1_300))
    }

    @Test
    fun leastRecentlyUsedConversationIsEvictedAtTheBound() {
        val bursts = MessageNotificationBurst()
        (1L..128L).forEach { bursts.posted(it, "", 1_000) }
        assertTrue(bursts.continues(1, "", 1_001))
        bursts.posted(129, "", 1_002)

        assertFalse(bursts.continues(2, "", 1_003))
        assertTrue(bursts.continues(1, "", 1_003))
        assertTrue(bursts.continues(129, "", 1_003))
    }
}
