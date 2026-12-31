package io.most.shared

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class MergedFinderHistoryTest {
    private val laptop = FinderDeviceSummary("applefindmy:primary", "applefindmy", "laptop", "Example laptop",
        status = "online", recordedAt = 500, conversationId = 11, personId = 1, source = "provider",
        history = listOf(
            FinderStatusObservation("online", 480),
            FinderStatusObservation("offline", 250),
            FinderStatusObservation("online", 100),
        ))
    private val phone = FinderDeviceSummary("googlefindhub:primary", "googlefindhub", "phone", "Example phone",
        recordedAt = 400, status = "offline", conversationId = 12, personId = 1)

    @Test fun exactPersonAndChannelAccountAreRequired() {
        val channels = listOf(PersonChannel(11, laptop.accountId, laptop.provider), PersonChannel(12, phone.accountId, phone.provider))
        val devices = listOf(laptop.copy(personId = 9), phone.copy(accountId = "googlefindhub:other"),
            laptop.copy(provider = "googlefindhub"), laptop, laptop, phone)
        assertEquals(listOf(laptop, phone), scopedMergedFinderDevices(devices, 1, channels))
        assertEquals(listOf(laptop), scopedMergedFinderDevices(devices, 1, channels.take(1)))
        assertEquals(emptyList(), scopedMergedFinderDevices(devices, 1, channels.map { it.copy(archiveReadOnly = true) }))
        assertEquals(emptyList(), scopedMergedFinderDevices(devices, null, channels))
    }

    @Test fun recordedChangesInterleaveWithoutUsingMessageKeysOrMovingThePageBoundary() {
        val entries = listOf(
            TimelineEntry("item", ts = 200, item = Item(20, kind = "message")),
            TimelineEntry("item", ts = 300, item = Item(30, kind = "message")),
        )
        val rows = mergedPersonHistoryRows(entries, listOf(laptop, phone), hasOlder = true)
        assertEquals(listOf(200L, 250L, 300L, 400L, 500L), rows.map { it.ts })
        assertEquals(entries, rows.filterIsInstance<MergedPersonHistoryRow.Entry>().map { it.entry })
        assertEquals(rows.size, rows.map { it.key }.toSet().size)
        assertFalse(rows.any { it.ts == 480L })
        assertTrue(mergedPersonHistoryRows(entries, listOf(laptop, phone), hasOlder = false).any { it.ts == 100L })
    }
}
