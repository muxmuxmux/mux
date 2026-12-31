package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonArray
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** The Merge contacts screen's errors (people.md). */
class MergeScreenOffscreenTest {
    @Test
    fun aSearchThatWorksClearsOnlyTheSearchError() = runTest {
        var searches = 0
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonElement = when (method) {
                "person.get" -> throw CoreError("No such person")
                "people.search" -> if (++searches == 1) throw CoreError("The search failed") else buildJsonArray {}
                else -> error("Unexpected call: $method")
            }
        })
        frameScene(content = { MergeScreen(api, listOf(7), onBack = {}, onDone = {}) }) {
            assertTrue(shows("The search failed"))
            assertTrue(shows("No such person"))
            type("Bob")
            frame()
            pass(300)
            assertFalse(shows("The search failed"))
            assertTrue(shows("No such person"), "the preselected person is still missing")
        }
    }
}
