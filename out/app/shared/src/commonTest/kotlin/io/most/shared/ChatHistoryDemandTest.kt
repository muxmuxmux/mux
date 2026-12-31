package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class ChatHistoryDemandTest {
    @Test
    fun mixedSixHundredMessagesGrowOnlyOnePagePerDemand() {
        val sources = listOf("matrix", "gmail", "reddit")
        val all = (1L..600L).map { id ->
            val route = (id % sources.size).toInt()
            TimelineEntry("item", id / 4 + 1, network = sources[route],
                item = Item(id, conversationId = route + 1L, ts = id / 4 + 1, accountId = "fixture-$route"))
        }
        var requests = 0
        fun cached(before: TimelineEntry?): List<TimelineEntry> {
            requests++
            val available = if (before == null) all else all.takeWhile { personTimelineKey(it) != personTimelineKey(before) }
            return available.takeLast(MergedHistoryPage + 1)
        }

        var loaded = cached(null).historyPage(MergedHistoryPage)
        val firstAnchor = personTimelineKey(loaded.first())
        assertEquals(1, requests)
        assertEquals(60, loaded.size)
        val demand = ChatHistoryDemand()
        assertFalse(demand.scroll(90f, atOldest = true))
        assertFalse(demand.finish(atOldest = true))
        while (loaded.size < all.size) {
            demand.begin()
            assertFalse(demand.scroll(12f, atOldest = false))
            assertTrue(demand.scroll(12f, atOldest = true))
            val prior = loaded
            val page = cached(loaded.first())
            loaded = checkNotNull(prependOlder(loaded, page.historyPage(MergedHistoryPage), sources, sources))
            assertEquals(prior, loaded.takeLast(prior.size))
            assertFalse(demand.scroll(100f, atOldest = false))
            assertFalse(demand.scroll(100f, atOldest = true))
            assertFalse(demand.finish(atOldest = true))
            assertEquals((loaded.size < all.size), (page.size > MergedHistoryPage))
        }
        assertEquals(all, loaded)
        assertEquals(firstAnchor, personTimelineKey(loaded[540]))
        assertEquals(10, requests)
        assertNull(prependOlder(loaded, all.take(60), sources, listOf("gmail")))
    }

    @Test
    fun onlyAnOlderGestureCanFinishAtTheEdge() {
        val demand = ChatHistoryDemand()
        demand.begin()
        assertFalse(demand.scroll(-10f, atOldest = true))
        assertFalse(demand.finish(atOldest = true))
        demand.begin()
        assertFalse(demand.scroll(15f, atOldest = false))
        assertTrue(demand.finish(atOldest = true))
        assertFalse(demand.finish(atOldest = true))
    }

    @Test
    fun providerCallsCarryExactContactProfileAndTimelineFrontier() = runTest {
        val requests = mutableListOf<Pair<String, JsonObject>>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                requests += method to params
                return Json.parseToJsonElement("""{"supported":true,"more":true}""")
            }
        })
        val first = TimelineEntry("item", 14, "gmail", Item(32, conversationId = 8, ts = 14))
        assertTrue(api.pullPersonHistory(17, "fixture-profile", PersonHistoryMode.Initial).more)
        api.pullPersonHistory(17, "fixture-profile", PersonHistoryMode.Earlier, first)
        api.pullPersonHistory(17, "fixture-profile", PersonHistoryMode.Retry)
        assertEquals(List(3) { "person.history.pull" }, requests.map { it.first })
        assertEquals(listOf(
            """{"person_id":17,"profile_id":"fixture-profile","mode":"initial"}""",
            """{"person_id":17,"profile_id":"fixture-profile","mode":"earlier","before_ts":14,"before_id":32}""",
            """{"person_id":17,"profile_id":"fixture-profile","mode":"retry","empty":true}""",
        ), requests.map { it.second.toString() })
    }
}
