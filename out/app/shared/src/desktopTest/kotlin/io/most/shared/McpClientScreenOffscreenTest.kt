package io.most.shared

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertTrue

// A client's chat (mcp-server.md "Clients"). Fictional clients and documentation addresses only.
class McpClientScreenOffscreenTest {
    private class Core(private val client: String = """{"id":"c1","name":"Example client"}""") : CoreClient {
        val calls = mutableListOf<Pair<String, JsonObject>>()
        override val events = MutableSharedFlow<JsonObject>()
        override suspend fun call(method: String, params: JsonObject): JsonElement {
            calls += method to params
            return MostJson.parseToJsonElement(when (method) {
                "mcp.clients" -> "[$client]"
                "mcp.client.update" -> client
                "mcp.client.rotate" -> """{"credential":"example-credential"}"""
                "mcp.status" -> """{"url":"https://127.0.0.1:47630/mcp","lan_url":"https://192.0.2.10:47630/mcp"}"""
                "mcp.activity", "mcp.proposals" -> "[]"
                else -> error("Unexpected call: $method")
            })
        }
    }

    @Test
    fun editingAccessKeepsTheExpiryUnlessTheUserPicksOne() {
        val core = Core()
        val api = Api(core)
        fun updates() = core.calls.filter { it.first == "mcp.client.update" }.map { it.second["expires_days"] }
        MuxOffscreenPanel.test({ McpClientScreen(api, "c1") {} }) { panel ->
            panel.click("More")
            panel.click("Edit access")
            panel.click("Save")
            assertEquals(listOf<JsonElement?>(null), updates())
            panel.click("More")
            panel.click("Edit access")
            panel.click("90 days")
            panel.click("Save")
            assertEquals(listOf(null, JsonPrimitive(90)), updates())
        }
    }

    @Test
    fun aRotatedCredentialComesWithTheServersAddress() {
        val core = Core()
        val api = Api(core)
        MuxOffscreenPanel.test({ McpClientScreen(api, "c1") {} }) { panel ->
            panel.click("More")
            panel.click("Rotate credential")
            assertTrue(panel.shows("example-credential"))
            assertTrue(panel.mentions("\"url\": \"https://192.0.2.10:47630/mcp\""))
        }
    }
}
