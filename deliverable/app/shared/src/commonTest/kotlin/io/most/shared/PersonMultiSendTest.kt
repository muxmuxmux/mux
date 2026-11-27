package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNull
import kotlin.test.assertTrue

class PersonMultiSendTest {
    private val signal = PersonMultiSendOption(4, "signal", "signal:fixture", "Alice")
    private val matrix = PersonMultiSendOption(5, "matrix", "matrix:fixture", "Alice")

    @Test
    fun previewPassesExactScopedRoutesAndUsesItsTokenForExplicitConfirm() = runTest {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        val api = Api(object : CoreClient {
            override val events: SharedFlow<JsonObject> = MutableSharedFlow()
            override suspend fun call(method: String, params: JsonObject): JsonElement {
                calls += method to params
                return when (method) {
                    "person.multi_send_preview" -> MostJson.parseToJsonElement("""
                        {"review_id":"fixture-review","text":"Hello","routes":[
                            {"conversation_id":4,"network":"signal","account_id":"signal:fixture","label":"Alice"},
                            {"conversation_id":5,"network":"matrix","account_id":"matrix:fixture","label":"Alice"}
                        ]}
                    """.trimIndent())
                    "person.multi_send_confirm", "person.multi_send_retry" -> MostJson.parseToJsonElement("""
                        {"id":8,"text":"Hello","ts":9,"routes":[
                            {"id":9,"conversation_id":4,"network":"signal","account_id":"signal:fixture","label":"Alice",
                             "status":"failed","can_retry":true,"source_item_ids":[21]}
                        ]}
                    """.trimIndent())
                    "person.multi_send_locate" -> JsonNull
                    else -> error(method)
                }
            }
        })
        val preview = api.previewPersonMultiSend(3, "fixture-profile", "Hello", listOf(signal, matrix))
        assertEquals(listOf("person.multi_send_preview"), calls.map { it.first })
        assertEquals(JsonArray(listOf(JsonPrimitive(4), JsonPrimitive(5))), calls.single().second["conversation_ids"])
        assertEquals(JsonPrimitive("fixture-profile"), calls.single().second["profile_id"])
        val dispatch = api.confirmPersonMultiSend(3, "fixture-profile", preview.reviewId)
        assertEquals(JsonPrimitive("fixture-review"), calls.last().second["review_id"])
        assertTrue(dispatch.routes.single().canRetry)
        assertTrue(dispatch.containsSource(21))
        api.retryPersonMultiSend(3, "fixture-profile", dispatch.id, dispatch.routes.single().id)
        assertEquals(JsonPrimitive(9), calls.last().second["recipient_id"])
        assertNull(api.locatePersonMultiSend(3, "fixture-profile", 21, listOf("signal"), listOf(signal.accountId)))
        assertEquals(JsonArray(listOf(JsonPrimitive(signal.accountId))), calls.last().second["account_ids"])
    }

    @Test
    fun eligibleRoutesFollowTheCurrentNetworkAndAccountFilters() {
        assertEquals(listOf(signal), visiblePersonMultiRoutes(listOf(signal, matrix, signal), listOf("signal"), emptyList()))
        assertEquals(listOf(matrix), visiblePersonMultiRoutes(listOf(signal, matrix), emptyList(), listOf(matrix.accountId)))
    }

    @Test
    fun outcomesRequireProviderReceiptsAndAggregateRetriesRemainDistinct() {
        val accepted = PersonMultiSendRoute(1, 4, "signal", signal.accountId, status = "accepted")
        val delivered = PersonMultiSendRoute(2, 5, "matrix", matrix.accountId, status = "sent", itemStatus = "delivered")
        val failed = accepted.copy(id = 3, status = "failed", error = "Not connected")
        assertEquals(DeliveryLabel.Sending, personMultiRouteLabel(accepted))
        assertEquals(DeliveryLabel.Sending, personMultiRouteLabel(accepted.copy(status = "sent")))
        assertEquals(DeliveryLabel.Delivered, personMultiRouteLabel(delivered))
        assertEquals(DeliveryLabel.Seen, personMultiRouteLabel(delivered.copy(itemStatus = "read")))
        assertFalse(failed.canRetry)
        assertEquals("Sending · 1 of 3 sent · 1 failed", personMultiSendSummary(listOf(accepted, delivered, failed)))
        assertEquals(listOf(delivered), PersonMultiSend(8, "Hello", 9, listOf(accepted, delivered)).filtered(listOf("matrix"), emptyList()).routes)
    }

    @Test
    fun pairedCursorPreservesAnExplicitZeroAfterTheLastNegativeId() = runTest {
        val requests = mutableListOf<TimelineQuery>()
        val ts = 10L
        val native = TimelineEntry("item", ts = ts, cursorId = 12, item = Item(id = 12, ts = ts))
        val page = personPageAround(ts, -200, emptyList(), emptyList()) { q ->
            requests += q
            when {
                q.beforeTs > 0 -> emptyList()
                q.afterId == -200L -> (200L downTo 1L).map { id ->
                    TimelineEntry("multi_send", ts = ts, cursorId = -id,
                        multiSend = PersonMultiSend(id, "Hello", ts))
                }
                else -> listOf(native)
            }
        }
        assertEquals(201, page.size)
        assertEquals(-200L, requests.first().beforeId)
        assertEquals("multi-send:1", personTimelineKey(page[199]))
        assertEquals(native, page.last())
        assertEquals(JsonPrimitive(0), buildJsonObject { putQuery(requests.last()) }["after_id"])
        assertTrue(requests.last().includeAfterId)
    }

    @Test
    fun retainedDispatchIsDroppedWhenTheScopedTimelineOmitsIt() = runTest {
        val old = TimelineEntry("multi_send", ts = 9, cursorId = -8, multiSend = PersonMultiSend(8, "Hello", 9))
        val replacement = TimelineEntry("item", ts = 9, cursorId = 12, item = Item(id = 12, ts = 9))
        val scope = TimelineQuery(networks = listOf("signal"), accountIds = listOf(signal.accountId))
        assertNull(refreshPersonDispatchRow(old, scope) { q ->
            assertEquals(-8L, q.afterId)
            assertEquals(9L, q.afterTs)
            assertEquals(scope.accountIds, q.accountIds)
            listOf(replacement)
        })
        assertEquals(old, refreshPersonDispatchRow(old, scope) { listOf(replacement.copy(ts = 8)) })
    }
}
