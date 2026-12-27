package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertTrue

class SearchIndexSettingsTest {
    @Test
    fun statusCheckAndExplicitRepairAreSeparateCalls() = runTest {
        val calls = mutableListOf<String>()
        val api = Api(object : CoreClient {
            override val events = MutableSharedFlow<JsonObject>()
            override suspend fun call(method: String, params: JsonObject): JsonObject {
                calls += method
                assertTrue(params.isEmpty())
                return when (method) {
                    "search.index.status" -> buildJsonObject {
                        put("state", "ready")
                        put("scanned", 0L)
                        put("remaining", false)
                    }
                    "search.index.repair" -> buildJsonObject {
                        put("state", "checking")
                        put("scanned", 2_147_483_648L)
                        put("remaining", true)
                    }
                    else -> error("Unexpected method $method")
                }
            }
        })

        assertTrue(api.searchIndexStatus().ready)
        assertEquals(listOf("search.index.status"), calls)
        val repair = api.repairSearchIndex()
        assertFalse(repair.ready)
        assertEquals("Checking index · 2147483648 entries checked", repair.summary)
        assertEquals(listOf("search.index.status", "search.index.repair"), calls)
    }
}
