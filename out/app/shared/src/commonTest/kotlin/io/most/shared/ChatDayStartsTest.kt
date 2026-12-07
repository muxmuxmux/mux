package io.most.shared

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals

class ChatDayStartsTest {
    @Test
    fun olderPageMovesTheDayStartWithoutChangingMessageKeys() {
        // New York midnight after the spring clock change is 04:00 UTC.
        val midnight = 1773028800000L
        val older = Item(id = 1, ts = midnight - 1)
        val first = Item(id = 2, ts = midnight)
        val next = Item(id = 3, ts = midnight + 1)
        val unknown = Item(id = 4, ts = 0)
        fun days(items: List<Item>) = chatDayStarts(items, Item::id, Item::ts) {
            zoneParts(it, "America/New_York").epochDay
        }
        assertEquals(mapOf(3L to next.ts), days(listOf(next)))
        val loaded = withOlderPage(listOf(older, first), listOf(next))
        assertEquals(listOf(1L, 2L, 3L), loaded.map(Item::id))
        assertEquals(mapOf(1L to older.ts, 2L to first.ts), days(loaded + unknown))
    }

    @Test
    fun aHiddenAlbumMemberDoesNotCreateADivider() {
        fun photo(id: Long, timestamp: Long) = Item(id = id, kind = "message", ts = timestamp,
            blobRef = "fixture-$id", payload = buildJsonObject { put("msgtype", "m.image") })
        val midnight = 1773028800000L
        val first = photo(1, midnight - 1)
        val hidden = photo(2, midnight)
        val next = Item(id = 3, ts = midnight + 1_000)
        val items = listOf(first, hidden, next)
        val albums = groupAlbums(items)
        assertEquals(first.id, albums.visibleRowId(hidden))
        val starts = chatDayStarts(items, Item::id, { if (albums.hides(it)) null else it.ts }) {
            zoneParts(it, "America/New_York").epochDay
        }
        assertEquals(mapOf(first.id to first.ts, next.id to next.ts), starts)
    }
}
